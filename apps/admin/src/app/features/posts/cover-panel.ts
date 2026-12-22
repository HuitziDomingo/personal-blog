import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  Injector,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { AbstractControl, FormControl, ReactiveFormsModule, ValidationErrors, Validators } from '@angular/forms';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideCircleAlert, lucideImage, lucideImageUp, lucideLoaderCircle } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { buttonVariants, HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmFieldImports } from '@spartan-ng/helm/field';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { catchError, finalize, map, Observable, of, Subscription } from 'rxjs';

import { Cover, CoverPreview, InlineImage } from '../../core/api/api-types';
import { ImagesApi, INLINE_IMAGE_TYPES, MAX_INLINE_IMAGE_BYTES } from '../../core/api/images-api';
import { PostsApi } from '../../core/api/posts-api';
import { Notifier } from '../../core/feedback/notifier';
import { ApiError } from '../../core/http/api-error';
import { AgentCoverIdea } from './agent/agent-apply';

/** Límites del texto alternativo en `CoverAcceptance` (openapi.yaml). */
export const COVER_ALT_MAX_LENGTH = 250;
const COVER_ALT_PATTERN = new RegExp("^[\\p{L}\\p{M}\\p{N} .,;:'\"()¿?¡!«»’“”–—/%&-]+$", 'u');

/** Lado más corto mínimo de una portada (ADR-042, punto 4); la API lo vuelve a comprobar. */
export const MIN_COVER_SHORT_SIDE = 512;

/**
 * Ancho y alto de la imagen, leídos en el navegador antes de subirla. Null si
 * el navegador no puede decodificarla aquí (createImageBitmap no existe o
 * falla): entonces decide la API.
 */
export async function imageSize(file: Blob): Promise<{ width: number; height: number } | null> {
  if (typeof createImageBitmap !== 'function') {
    return null;
  }
  try {
    const bitmap = await createImageBitmap(file);
    const size = { width: bitmap.width, height: bitmap.height };
    bitmap.close();
    return size;
  } catch {
    return null;
  }
}

/** `loading` hasta que la API responde; `unknown` si no se pudo saber. */
type Availability = 'loading' | 'enabled' | 'disabled' | 'unknown';

type Busy = 'generating' | 'accepting' | 'removing' | 'uploading' | 'assigning' | null;

/** La API recorta los espacios: un alt solo de espacios es un alt vacío. */
function notBlank(control: AbstractControl<string>): ValidationErrors | null {
  return control.value.trim() === '' ? { required: true } : null;
}

/**
 * Sección «Portada» del editor (ADR-026, BLOG-113). Genera la portada del post
 * guardado, la muestra como vista previa sin guardarla, y al aceptarla la API
 * la guarda y la asigna al post; descartarla no deja nada guardado. El texto
 * alternativo se edita antes de aceptar. Con IMAGES_ENABLED=false en la API no
 * ofrece generar. También deja subir una portada propia (ADR-042, BLOG-248):
 * se sube con el endpoint de ADR-040 y se asigna con su texto alternativo y la
 * casilla «Generada con IA», que no depende de IMAGES_ENABLED.
 */
@Component({
  selector: 'app-cover-panel',
  imports: [ReactiveFormsModule, NgIcon, HlmBadgeImports, HlmButtonImports, HlmFieldImports, HlmInputImports],
  providers: [provideIcons({ lucideCircleAlert, lucideImage, lucideImageUp, lucideLoaderCircle })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section aria-labelledby="cover-title" class="flex flex-col gap-3 rounded-xl border p-4" data-testid="cover-panel">
      <div class="flex flex-col gap-1">
        <h2 id="cover-title" class="text-base font-semibold">Portada</h2>
        <p class="text-muted-foreground text-sm" data-testid="cover-notice">{{ notice() }}</p>
      </div>

      @if (idea(); as agentIdea) {
        <!-- Texto del agente, no confiable: interpolado. Nunca genera la imagen solo (ADR-035, punto 3). -->
        <article
          #ideaCard
          tabindex="-1"
          aria-labelledby="cover-idea-title"
          class="flex flex-col gap-2 rounded-lg border p-3 text-sm outline-none"
          data-testid="cover-idea"
        >
          <h3 id="cover-idea-title" class="font-medium">Idea del agente editorial</h3>
          <dl class="grid gap-x-3 gap-y-1 sm:grid-cols-[auto_1fr]">
            <dt class="text-muted-foreground">Tema</dt>
            <dd data-testid="cover-idea-subject">{{ agentIdea.subject }}</dd>
            <dt class="text-muted-foreground">Texto alternativo</dt>
            <dd data-testid="cover-idea-alt">{{ agentIdea.alt }}</dd>
          </dl>
          <p class="text-muted-foreground">{{ ideaHint() }}</p>
          @if (preview()) {
            <div>
              <button hlmBtn variant="outline" size="sm" type="button" [disabled]="locked()" (click)="useIdeaAlt()">
                Usar el texto alternativo del agente
              </button>
            </div>
          }
        </article>
      }

      @if (cover(); as current) {
        <figure class="flex flex-col gap-2">
          <img
            [src]="current.url"
            [alt]="current.alt"
            class="aspect-video w-full max-w-xl rounded-lg border object-cover"
            data-testid="cover-current"
          />
          <figcaption class="flex flex-wrap items-center gap-2 text-sm">
            @if (current.aiGenerated) {
              <span hlmBadge variant="secondary">Imagen generada con IA</span>
            }
            <span><span class="text-muted-foreground">Texto alternativo:</span> {{ current.alt }}</span>
          </figcaption>
        </figure>
        <div class="flex flex-wrap items-center gap-2 text-sm">
          @if (confirmingRemove()) {
            <span>¿Quitar la portada? El post se publica igual, sin imagen.</span>
            <button hlmBtn variant="destructive" size="sm" type="button" [disabled]="locked()" (click)="remove()">
              Quitar
            </button>
            <button hlmBtn variant="ghost" size="sm" type="button" [disabled]="locked()" (click)="confirmingRemove.set(false)">
              Cancelar
            </button>
          } @else {
            <button hlmBtn variant="outline" size="sm" type="button" [disabled]="locked()" (click)="confirmingRemove.set(true)">
              Quitar portada
            </button>
          }
        </div>
      }

      @if (canGenerate()) {
        @if (dirty()) {
          <p class="text-sm" data-testid="cover-dirty">
            Tienes cambios sin guardar: la portada se genera a partir del post guardado. Guarda primero si quieres que los tenga en cuenta.
          </p>
        }
        <div>
          <button #generateButton hlmBtn variant="outline" size="sm" type="button" [disabled]="locked()" (click)="generate()">
            <ng-icon name="lucideImage" aria-hidden="true" />{{ generateLabel() }}
          </button>
        </div>
      }

      @if (postId() !== null) {
        <div class="flex flex-col gap-1" data-testid="cover-upload">
          <!-- Un <label> con el aspecto del botón: abre el selector de archivos
               del <input> oculto, que sigue en el orden de tabulación. -->
          <label
            class="self-start focus-within:ring-ring/50 focus-within:ring-3"
            [class]="uploadButtonClass"
            [class.opacity-50]="locked()"
          >
            @if (busy() === 'uploading') {
              <ng-icon name="lucideLoaderCircle" class="animate-spin motion-reduce:animate-none" aria-hidden="true" />Subiendo…
            } @else {
              <ng-icon name="lucideImageUp" aria-hidden="true" />Subir portada
            }
            <input
              type="file"
              class="sr-only"
              #uploadInput
              data-testid="cover-file"
              [accept]="imageTypes"
              [disabled]="locked()"
              (change)="upload($event)"
            />
          </label>
          <p class="text-muted-foreground text-sm">
            Una imagen tuya: JPEG o PNG de hasta 2 MB, con al menos {{ minShortSide }} px en su lado más corto. Se guarda sin
            metadatos (ubicación, cámara). Si la hiciste con IA en otro sitio, marca «Generada con IA».
          </p>
        </div>
      }

      <!-- Región viva con textos cortos; los errores van en role=alert. -->
      <p aria-live="polite" aria-atomic="true" class="text-muted-foreground text-sm empty:sr-only" data-testid="cover-announcement">{{ announcement() }}</p>

      @if (busy() === 'generating') {
        <p class="text-muted-foreground flex items-center gap-2 text-sm">
          <ng-icon name="lucideLoaderCircle" class="animate-spin motion-reduce:animate-none" aria-hidden="true" />
          Generando la portada: primero la idea y después la imagen. Puede tardar hasta un minuto.
        </p>
      }

      @if (error(); as message) {
        <div
          [attr.role]="errorAnnounced() ? 'alert' : null"
          class="border-destructive/40 bg-destructive/5 flex flex-wrap items-center gap-3 rounded-lg border p-3"
          data-testid="cover-error"
        >
          <ng-icon name="lucideCircleAlert" class="text-destructive" aria-hidden="true" />
          <p class="min-w-0 flex-1 text-sm">{{ message }}</p>
        </div>
      }

      @if (preview(); as current) {
        <article
          #previewCard
          tabindex="-1"
          aria-labelledby="cover-preview-title"
          class="flex flex-col gap-3 rounded-lg border p-3 text-sm outline-none"
          data-testid="cover-preview"
        >
          <h3 id="cover-preview-title" class="font-medium">Vista previa (todavía no se guardó)</h3>
          <img
            [src]="previewSrc()"
            [alt]="alt.value"
            class="w-full max-w-xl rounded-lg border"
            [class.aspect-video]="!showFullImage()"
            [class.object-cover]="!showFullImage()"
            data-testid="cover-preview-image"
          />
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-muted-foreground">
              {{ showFullImage() ? 'Imagen completa' : 'Recortada a 16:9, como en la web' }} · original de
              {{ current.width }} × {{ current.height }} px
            </span>
            <button hlmBtn variant="ghost" size="sm" type="button" (click)="showFullImage.set(!showFullImage())">
              {{ showFullImage() ? 'Ver recortada' : 'Ver completa' }}
            </button>
          </div>
          <p><span class="text-muted-foreground">Tema:</span> {{ current.subject }}</p>

          <div hlmField>
            <label hlmFieldLabel for="cover-alt">Texto alternativo</label>
            <input hlmInput id="cover-alt" [formControl]="alt" [attr.maxlength]="altMaxLength" autocomplete="off" />
            <p hlmFieldDescription>Lo leen los lectores de pantalla. Puedes corregir el que sugirió la IA.</p>
            <hlm-field-error validator="required">Escribe el texto alternativo.</hlm-field-error>
            <hlm-field-error validator="maxlength">Usa como máximo {{ altMaxLength }} caracteres.</hlm-field-error>
            <hlm-field-error validator="pattern">
              Usa solo letras, números, espacios y puntuación básica (. , ; : ' " ( ) - ¿ ? ¡ ! « » / % &).
            </hlm-field-error>
          </div>

          <p class="text-muted-foreground">{{ acceptHint() }}</p>
          <div class="flex flex-wrap gap-2">
            <button hlmBtn size="sm" type="button" [disabled]="locked()" (click)="accept()">
              @if (busy() === 'accepting') {
                <ng-icon name="lucideLoaderCircle" class="animate-spin motion-reduce:animate-none" aria-hidden="true" />
              }
              Aceptar portada
            </button>
            <button hlmBtn variant="ghost" size="sm" type="button" [disabled]="locked()" (click)="discard()">Descartar</button>
          </div>
        </article>
      }
      @if (uploaded(); as current) {
        <article
          #uploadedCard
          tabindex="-1"
          aria-labelledby="cover-uploaded-title"
          class="flex flex-col gap-3 rounded-lg border p-3 text-sm outline-none"
          data-testid="cover-uploaded"
        >
          <h3 id="cover-uploaded-title" class="font-medium">Portada subida (todavía no se asignó)</h3>
          <img
            [src]="current.url"
            [alt]="uploadedAlt.value"
            class="aspect-video w-full max-w-xl rounded-lg border object-cover"
            data-testid="cover-uploaded-image"
          />
          <span class="text-muted-foreground">
            Recortada a 16:9, como en la web · {{ current.width }} × {{ current.height }} px
          </span>

          <div hlmField>
            <label hlmFieldLabel for="cover-uploaded-alt">Texto alternativo</label>
            <input
              hlmInput
              id="cover-uploaded-alt"
              [formControl]="uploadedAlt"
              [attr.maxlength]="altMaxLength"
              autocomplete="off"
            />
            <p hlmFieldDescription>Lo leen los lectores de pantalla: describe la imagen.</p>
            <hlm-field-error validator="required">Escribe el texto alternativo.</hlm-field-error>
            <hlm-field-error validator="maxlength">Usa como máximo {{ altMaxLength }} caracteres.</hlm-field-error>
            <hlm-field-error validator="pattern">
              Usa solo letras, números, espacios y puntuación básica (. , ; : ' " ( ) - ¿ ? ¡ ! « » / % &).
            </hlm-field-error>
          </div>

          <label class="flex items-center gap-2">
            <input type="checkbox" class="size-4" [formControl]="uploadedAIGenerated" data-testid="cover-uploaded-ai" />
            Generada con IA
          </label>
          <p class="text-muted-foreground">{{ assignHint() }}</p>

          <div class="flex flex-wrap gap-2">
            <button hlmBtn size="sm" type="button" [disabled]="locked()" (click)="assign()">
              @if (busy() === 'assigning') {
                <ng-icon name="lucideLoaderCircle" class="animate-spin motion-reduce:animate-none" aria-hidden="true" />
              }
              Usar como portada
            </button>
            <button hlmBtn variant="ghost" size="sm" type="button" [disabled]="locked()" (click)="cancelUpload()">
              Cancelar
            </button>
          </div>
        </article>
      }
    </section>
  `,
})
export class CoverPanel {
  private readonly api = inject(PostsApi);
  private readonly images = inject(ImagesApi);
  private readonly notifier = inject(Notifier);
  private readonly destroyRef = inject(DestroyRef);
  private readonly injector = inject(Injector);

  /** El post guardado; null si todavía no existe. */
  readonly postId = input<string | null>(null);
  /** La portada guardada del post, si tiene. */
  readonly cover = input<Cover | undefined>(undefined);
  /** Si el formulario tiene cambios sin guardar. */
  readonly dirty = input(false);
  /** Mientras el editor guarda. */
  readonly disabled = input(false);

  /**
   * Una idea de portada del agente editorial (BLOG-198): se muestra como
   * referencia y su texto alternativo se puede usar en la vista previa. No
   * lanza la generación: León pulsa «Generar».
   */
  readonly idea = input<AgentCoverIdea | null>(null);

  /** La portada del post cambió: la aceptada, o null si se quitó. */
  readonly coverChange = output<Cover | null>();

  protected readonly altMaxLength = COVER_ALT_MAX_LENGTH;
  protected readonly minShortSide = MIN_COVER_SHORT_SIDE;
  protected readonly imageTypes = INLINE_IMAGE_TYPES.join(',');
  protected readonly uploadButtonClass = buttonVariants({ variant: 'outline', size: 'sm' });
  /** Texto alternativo y casilla «Generada con IA» de la portada subida (ADR-042, punto 6). */
  protected readonly uploadedAlt = new FormControl('', {
    nonNullable: true,
    validators: [notBlank, Validators.maxLength(COVER_ALT_MAX_LENGTH), Validators.pattern(COVER_ALT_PATTERN)],
  });
  protected readonly uploadedAIGenerated = new FormControl(false, { nonNullable: true });
  /** La imagen subida que todavía no se asignó al post. */
  protected readonly uploaded = signal<InlineImage | null>(null);
  protected readonly alt = new FormControl('', {
    nonNullable: true,
    validators: [notBlank, Validators.maxLength(COVER_ALT_MAX_LENGTH), Validators.pattern(COVER_ALT_PATTERN)],
  });

  /** Si la API tiene las portadas encendidas. Se pregunta una vez. */
  protected readonly availability = toSignal(this.availability$(), { initialValue: 'loading' as Availability });
  protected readonly preview = signal<CoverPreview | null>(null);
  protected readonly busy = signal<Busy>(null);
  protected readonly error = signal<string | null>(null);
  /** Si el recuadro de error lleva role=alert: no cuando el error ya salió en un aviso. */
  protected readonly errorAnnounced = signal(true);
  protected readonly announcement = signal('');
  protected readonly confirmingRemove = signal(false);
  protected readonly showFullImage = signal(false);

  protected readonly locked = computed(() => this.disabled() || this.busy() !== null);
  protected readonly canGenerate = computed(() => this.availability() === 'enabled' && this.postId() !== null);
  protected readonly generateLabel = computed(() =>
    this.preview() ? 'Generar otra' : this.cover() ? 'Generar una nueva portada' : 'Generar portada',
  );
  protected readonly previewSrc = computed(() => {
    const current = this.preview();
    return current ? `data:${current.contentType};base64,${current.image}` : '';
  });
  protected readonly expiresAt = computed(() => {
    const current = this.preview();
    return current
      ? new Date(current.expiresAt).toLocaleTimeString('es-MX', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
      : '';
  });
  protected readonly acceptHint = computed(
    () =>
      `Puedes aceptarla hasta las ${this.expiresAt()}. Aceptar la guarda y la asigna al post` +
      (this.cover() ? ' en lugar de la portada actual' : '') +
      '; en la web se verá con la leyenda «Imagen generada con IA».',
  );
  protected readonly assignHint = computed(() =>
    (this.cover() ? 'Usarla reemplaza la portada actual. ' : '') +
    'En la web se verá con la leyenda «Imagen generada con IA» solo si marcas la casilla.',
  );
  protected readonly notice = computed(() => {
    // La portada subida no depende de IMAGES_ENABLED (ADR-042, punto 7).
    if (this.postId() === null) {
      return 'Guarda el post para poder subir o generar su portada.';
    }
    switch (this.availability()) {
      case 'loading':
        return 'Comprobando si la API puede generar portadas…';
      case 'disabled':
        return 'La generación de portadas con IA está apagada en la API (IMAGES_ENABLED=false). Puedes subir una portada propia.';
      case 'unknown':
        return 'No se pudo saber si la API puede generar portadas. Puedes subir una portada propia, o recargar la página para intentarlo de nuevo.';
      case 'enabled':
        return 'Sube una imagen tuya o genérala con IA a partir del post guardado. Nada se asigna hasta que lo confirmes.';
    }
  });

  protected readonly ideaHint = computed(() => {
    if (this.availability() !== 'enabled' || this.postId() === null) {
      return 'Por ahora no se puede generar la portada: la idea queda como referencia.';
    }
    return this.preview()
      ? 'La vista previa tiene su propio tema. Si el texto alternativo del agente la describe mejor, úsalo y revísalo antes de aceptar.'
      : 'Nada se genera hasta que pulses el botón. La generación propone su propio tema a partir del post guardado; el texto alternativo del agente lo puedes usar en la vista previa.';
  });

  private readonly ideaCard = viewChild<ElementRef<HTMLElement>>('ideaCard');
  private readonly previewCard = viewChild<ElementRef<HTMLElement>>('previewCard');
  private readonly uploadedCard = viewChild<ElementRef<HTMLElement>>('uploadedCard');
  private readonly uploadInput = viewChild<ElementRef<HTMLInputElement>>('uploadInput');
  private readonly generateButton = viewChild<ElementRef<HTMLButtonElement>>('generateButton');
  private pending?: Subscription;

  constructor() {
    // Otro post (por ejemplo, al guardar uno nuevo): la vista previa era del
    // anterior y su firma no serviría para este.
    effect(() => {
      this.postId();
      untracked(() => {
        this.pending?.unsubscribe();
        this.busy.set(null);
        this.preview.set(null);
        this.uploaded.set(null);
        this.error.set(null);
        this.confirmingRemove.set(false);
      });
    });

    // Una idea nueva del agente: el foco pasa a ella, que queda a la vista.
    effect(() => {
      if (this.idea() !== null) {
        untracked(() => {
          this.announcement.set('Idea de portada del agente lista. La imagen no se genera hasta que pulses el botón.');
          afterNextRender(() => this.ideaCard()?.nativeElement.focus(), { injector: this.injector });
        });
      }
    });
  }

  /** El texto alternativo de la idea del agente, en la vista previa. Se revisa antes de aceptar. */
  protected useIdeaAlt(): void {
    const idea = this.idea();
    if (idea === null || this.preview() === null || this.locked()) {
      return;
    }
    this.alt.setValue(idea.alt);
    this.alt.markAsTouched();
    this.announcement.set('Texto alternativo del agente puesto en la vista previa. Revísalo antes de aceptar.');
    afterNextRender(() => document.getElementById('cover-alt')?.focus(), { injector: this.injector });
  }

  protected generate(): void {
    const postId = this.postId();
    if (postId === null || this.locked()) {
      return;
    }

    this.run('generating', this.api.previewCover(postId), 'Generando portada…', (preview) => {
      // Una sola propuesta a la vez: la subida sin asignar se descarta.
      this.uploaded.set(null);
      this.preview.set(preview);
      this.showFullImage.set(false);
      this.alt.reset(preview.alt);
      this.announcement.set('Vista previa lista. Revísala antes de aceptarla.');
      afterNextRender(() => this.previewCard()?.nativeElement.focus(), { injector: this.injector });
    });
  }

  protected accept(): void {
    const postId = this.postId();
    const current = this.preview();
    if (postId === null || current === null || this.locked()) {
      return;
    }

    this.alt.markAsTouched();
    if (this.alt.invalid) {
      document.getElementById('cover-alt')?.focus();
      return;
    }

    const acceptance = { image: current.image, token: current.token, alt: this.alt.value.trim() };
    this.run('accepting', this.api.acceptCover(postId, acceptance), 'Guardando portada…', (post) => {
      this.preview.set(null);
      this.coverChange.emit(post.cover ?? null);
      // El toast (BLOG-229) lo anuncia: la región del panel no lo repite.
      this.announcement.set('');
      this.notifier.success('Portada guardada y asignada al post.');
      this.focusGenerate();
    });
  }

  /**
   * Primer paso (ADR-042, punto 1): sube la imagen con el endpoint de ADR-040.
   * Antes comprueba tipo, peso y lado más corto para avisar pronto; la
   * validación que cuenta es la de la API.
   */
  protected async upload(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    // Se vacía para poder elegir el mismo archivo otra vez.
    input.value = '';
    if (!file || this.postId() === null || this.locked()) {
      return;
    }

    const problem = await this.checkFile(file);
    if (problem !== null) {
      this.reportUploadError(problem);
      return;
    }

    this.run('uploading', this.images.upload(file), 'Subiendo la imagen…', (image) => {
      if (Math.min(image.width, image.height) < MIN_COVER_SHORT_SIDE) {
        this.reportUploadError(this.tooSmall(image.width, image.height));
        return;
      }
      this.preview.set(null);
      this.uploaded.set(image);
      this.uploadedAlt.reset('');
      this.uploadedAIGenerated.reset(false);
      this.announcement.set('Imagen subida. Escribe su texto alternativo y úsala como portada.');
      afterNextRender(() => this.uploadedCard()?.nativeElement.focus(), { injector: this.injector });
    });
  }

  /** Segundo paso (ADR-042, punto 2): asigna la imagen subida al post. */
  protected assign(): void {
    const postId = this.postId();
    const current = this.uploaded();
    if (postId === null || current === null || this.locked()) {
      return;
    }

    this.uploadedAlt.markAsTouched();
    if (this.uploadedAlt.invalid) {
      document.getElementById('cover-uploaded-alt')?.focus();
      return;
    }

    const assignment = {
      url: current.url,
      alt: this.uploadedAlt.value.trim(),
      aiGenerated: this.uploadedAIGenerated.value,
    };
    this.run('assigning', this.api.setUploadedCover(postId, assignment), 'Asignando la portada…', (post) => {
      this.uploaded.set(null);
      this.coverChange.emit(post.cover ?? null);
      this.announcement.set('');
      this.notifier.success('Portada subida y asignada al post.');
      this.focusGenerate();
    });
  }

  /** Cancelar no asigna nada; la imagen subida se queda en el almacén (ADR-040, punto 9). */
  protected cancelUpload(): void {
    this.uploaded.set(null);
    this.error.set(null);
    this.announcement.set('Portada subida descartada: el post no cambió.');
    this.focusGenerate();
  }

  private async checkFile(file: File): Promise<string | null> {
    if (!(INLINE_IMAGE_TYPES as readonly string[]).includes(file.type)) {
      return 'La portada debe ser un JPEG o un PNG. No se aceptan GIF, WebP ni videos.';
    }
    if (file.size > MAX_INLINE_IMAGE_BYTES) {
      return 'La imagen pesa más de 2 MB.';
    }
    const size = await imageSize(file);
    if (size !== null && Math.min(size.width, size.height) < MIN_COVER_SHORT_SIDE) {
      return this.tooSmall(size.width, size.height);
    }
    return null;
  }

  private tooSmall(width: number, height: number): string {
    return `La imagen mide ${width} × ${height} px: una portada necesita al menos ${MIN_COVER_SHORT_SIDE} px en su lado más corto.`;
  }

  private reportUploadError(message: string): void {
    this.announcement.set('');
    this.error.set(message);
    this.errorAnnounced.set(false);
    this.notifier.error(message);
  }

  protected discard(): void {
    this.preview.set(null);
    this.error.set(null);
    this.announcement.set('Vista previa descartada: no se guardó nada.');
    this.focusGenerate();
  }

  protected remove(): void {
    const postId = this.postId();
    if (postId === null || this.locked()) {
      return;
    }

    this.run('removing', this.api.removeCover(postId), 'Quitando portada…', () => {
      this.confirmingRemove.set(false);
      this.coverChange.emit(null);
      this.announcement.set('Portada quitada.');
      this.focusGenerate();
    });
  }

  private run<T>(kind: Exclude<Busy, null>, request: Observable<T>, working: string, done: (value: T) => void): void {
    this.pending?.unsubscribe();
    this.busy.set(kind);
    this.error.set(null);
    this.announcement.set(working);

    this.pending = request
      .pipe(
        finalize(() => this.busy.set(null)),
        takeUntilDestroyed(this.destroyRef),
      )
      .subscribe({
        // Cada petición da una sola respuesta: se libera al llegar, sin
        // esperar al complete.
        next: (value) => {
          this.busy.set(null);
          done(value);
        },
        error: (error: unknown) => {
          this.announcement.set('');
          const message =
            error instanceof ApiError ? error.message : ApiError.from(error, kind === 'uploading' ? 'image' : 'cover').message;
          this.error.set(message);
          // Aceptar, subir y asignar son acciones con aviso (BLOG-229). El
          // recuadro sigue escrito pero sin role=alert para no anunciarlo dos veces.
          if (kind === 'accepting' || kind === 'uploading' || kind === 'assigning') {
            this.errorAnnounced.set(false);
            this.notifier.error(message);
          } else {
            this.errorAnnounced.set(true);
          }
        },
      });
  }

  private focusGenerate(): void {
    // Sin portadas con IA no hay botón de generar: el foco va a «Subir portada».
    afterNextRender(() => (this.generateButton() ?? this.uploadInput())?.nativeElement.focus(), {
      injector: this.injector,
    });
  }

  private availability$(): Observable<Availability> {
    return this.api.coverStatus().pipe(
      map((status): Availability => (status.enabled ? 'enabled' : 'disabled')),
      catchError(() => of<Availability>('unknown')),
    );
  }
}
