import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
  ViewEncapsulation,
} from '@angular/core';

import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideBold,
  lucideCode,
  lucideEye,
  lucideHeading2,
  lucideHeading3,
  lucideHeading4,
  lucideImagePlus,
  lucideItalic,
  lucideLink,
  lucideList,
  lucideListOrdered,
  lucideQuote,
  lucideSquareCode,
  lucideSquarePlay,
} from '@ng-icons/lucide';
import { renderMarkdown } from '@personal-blog/markdown';
import { HlmAlertDialogImports } from '@spartan-ng/helm/alert-dialog';
import { buttonVariants, HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmFieldImports } from '@spartan-ng/helm/field';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { finalize } from 'rxjs';

import type { InlineImage } from '../../core/api/api-types';
import { ImagesApi } from '../../core/api/images-api';
import { Notifier, ToastId } from '../../core/feedback/notifier';
import { ApiError } from '../../core/http/api-error';
import { NO_FORMAT, type FormatAction, type FormatState } from './editor-format';
import { INLINE_IMAGE_ACCEPT, INLINE_IMAGE_ALT_MAX_LENGTH, inlineImageFileProblem } from './inline-image-file';
import { canonicalYouTubeUrl, YOUTUBE_TITLE_MAX_LENGTH } from './youtube-url';
import type { MilkdownHandle } from './milkdown';
import { MILKDOWN_THEME_LOADER } from './milkdown-theme';

/**
 * Espera de la vista previa tras la última tecla. Convertir y sanitizar el
 * Markdown entero en cada tecla es caro en posts largos; el valor del
 * formulario no espera nunca.
 */
export const PREVIEW_DEBOUNCE_MS = 150;

type EditorState = 'loading' | 'ready' | 'error';

/** Un botón de la barra: una acción de formato, el de insertar imagen o el de video. */
type ToolbarAction = FormatAction | 'image' | 'video';

/** Estado de la subida de una imagen en línea (ADR-040). */
type ImageUpload =
  | { readonly kind: 'idle' }
  | { readonly kind: 'uploading' }
  /** Subida: espera el texto alternativo para insertarse. */
  | { readonly kind: 'alt'; readonly image: InlineImage };

interface ToolbarButton {
  readonly action: FormatAction;
  readonly label: string;
  readonly icon: string;
}

/**
 * Botones de la barra de herramientas, por grupos (BLOG-108). Los títulos van
 * del 2 al 4 porque el título del post ya es el H1 de la página.
 */
const TOOLBAR_GROUPS: readonly (readonly ToolbarButton[])[] = [
  [
    { action: 'heading2', label: 'Título 2', icon: 'lucideHeading2' },
    { action: 'heading3', label: 'Título 3', icon: 'lucideHeading3' },
    { action: 'heading4', label: 'Título 4', icon: 'lucideHeading4' },
  ],
  [
    { action: 'bold', label: 'Negritas', icon: 'lucideBold' },
    { action: 'italic', label: 'Cursivas', icon: 'lucideItalic' },
    { action: 'inlineCode', label: 'Código', icon: 'lucideCode' },
  ],
  [
    { action: 'bulletList', label: 'Lista con viñetas', icon: 'lucideList' },
    { action: 'orderedList', label: 'Lista numerada', icon: 'lucideListOrdered' },
  ],
  [
    { action: 'blockquote', label: 'Cita', icon: 'lucideQuote' },
    { action: 'codeBlock', label: 'Bloque de código', icon: 'lucideSquareCode' },
    { action: 'link', label: 'Link', icon: 'lucideLink' },
  ],
];

/**
 * Editor de Markdown de ADR-018: Milkdown Crepe y la vista previa lado a lado
 * (una debajo de otra en pantallas angostas). La interfaz sigue siendo `value`
 * y `valueChange` (ADR-012), así que el formulario no cambia.
 *
 * - Entra y sale Markdown; el editor nunca entrega HTML (ADR-018, punto 2).
 * - Milkdown se carga con `import()` al montar el editor, en su propio chunk
 *   (ADR-018, punto 4), y su tema con un <link> a una hoja aparte
 *   (milkdown-theme.css). Mientras cargan se muestra un aviso.
 * - `valueChange` llega con el debounce de Milkdown (200 ms), no en cada
 *   tecla. Quien guarda llama antes a `flush()`, que emite ya lo pendiente.
 * - La vista previa pasa por `renderMarkdown` (marked + DOMPurify con
 *   allowlist), igual que la web, y se enlaza con [innerHTML], que vuelve a
 *   sanitizar Angular. Es la verdad de cómo se publicará el post (ADR-018,
 *   punto 3). Se recalcula PREVIEW_DEBOUNCE_MS después de la última tecla; el
 *   primer valor se muestra de inmediato.
 *
 * - La barra de herramientas fija (BLOG-108) sigue el patrón toolbar de
 *   WAI-ARIA: un solo botón en el orden de tabulación, las flechas, Inicio y
 *   Fin se mueven entre ellos, y Escape vuelve al texto. Los botones con
 *   aria-pressed dicen si el formato está aplicado donde está el cursor. Con el
 *   mouse no le quitan el foco al editor, así que la selección sigue visible.
 * - El último botón inserta una imagen (ADR-040): la sube con la API, que la
 *   guarda sin metadatos, pide el texto alternativo en un diálogo e inserta
 *   `![alt](url)` donde estaba el cursor. Pegar o soltar una imagen en el
 *   editor sigue el mismo camino. Cancelar el diálogo no inserta nada.
 * - El de video (ADR-042, punto 14) pide la URL de YouTube y el título, acepta
 *   solo URLs de YouTube válidas e inserta `[título](https://www.youtube.com/watch?v=ID)`
 *   en su propio párrafo. La web lo muestra como video; aquí y en la vista
 *   previa se ve como link.
 *
 * Sin encapsulación: la vista previa se llena con [innerHTML] y los estilos
 * encapsulados no le llegarían. Todas las reglas van bajo `app-markdown-editor`.
 */
@Component({
  selector: 'app-markdown-editor',
  imports: [NgIcon, HlmAlertDialogImports, HlmButtonImports, HlmFieldImports, HlmInputImports],
  providers: [
    provideIcons({
      lucideBold,
      lucideCode,
      lucideEye,
      lucideHeading2,
      lucideHeading3,
      lucideHeading4,
      lucideImagePlus,
      lucideItalic,
      lucideLink,
      lucideList,
      lucideListOrdered,
      lucideQuote,
      lucideSquareCode,
      lucideSquarePlay,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  styleUrl: './markdown-editor.css',
  template: `
    <div class="grid gap-4 md:grid-cols-2">
      <div class="flex min-w-0 flex-col gap-2">
        <!-- Un contenteditable no es «labelable»: el nombre le llega por
             aria-labelledby. -->
        <span class="text-sm font-medium" [id]="labelId()">{{ label() }}</span>
        <!-- Sin role="status" en el aviso de carga: la página ya tiene uno
             para «Borrador guardado.», y serían dos. -->
        <div
          class="editor-frame border-input min-h-96 rounded-md border"
          [class.editor-invalid]="invalid()"
          [class.editor-disabled]="disabled()"
          [attr.aria-busy]="state() === 'loading' || null"
          (focusout)="onFocusOut($event)"
        >
          <div
            #toolbar
            class="editor-toolbar"
            role="toolbar"
            aria-label="Formato"
            [attr.aria-controls]="inputId()"
          >
            @for (group of groups; track $index; let last = $last) {
              @for (button of group; track button.action) {
                <!-- Sin hlmBtn: BrnButton fija su propio tabindex, y la barra
                     necesita el suyo. Mismas clases y data-slot (44 px con
                     el dedo, styles.css). -->
                <button
                  type="button"
                  data-slot="button"
                  [class]="buttonClass"
                  [attr.aria-label]="button.label"
                  [attr.title]="button.label"
                  [attr.aria-pressed]="format()[button.action]"
                  [attr.tabindex]="button.action === focusable() ? 0 : -1"
                  [disabled]="toolbarDisabled()"
                  [attr.data-disabled]="toolbarDisabled() || null"
                  (click)="apply(button.action)"
                  (mousedown)="$event.preventDefault()"
                  (focus)="focusable.set(button.action)"
                  (keydown)="onToolbarKeydown($event)"
                >
                  <ng-icon [name]="button.icon" aria-hidden="true" />
                </button>
              }
              @if (!last) {
                <div class="editor-toolbar-separator" role="separator" aria-orientation="vertical"></div>
              }
            }
            <div class="editor-toolbar-separator" role="separator" aria-orientation="vertical"></div>
            <!-- Sin aria-pressed: no es un formato, abre el selector de
                 archivos (ADR-040, punto 8). -->
            <button
              type="button"
              data-slot="button"
              [class]="buttonClass"
              aria-label="Insertar imagen"
              title="Insertar imagen"
              [attr.tabindex]="focusable() === 'image' ? 0 : -1"
              [disabled]="imageDisabled()"
              [attr.data-disabled]="imageDisabled() || null"
              (click)="imageInput.click()"
              (mousedown)="$event.preventDefault()"
              (focus)="focusable.set('image')"
              (keydown)="onToolbarKeydown($event)"
            >
              <ng-icon name="lucideImagePlus" aria-hidden="true" />
            </button>
            <button
              type="button"
              data-slot="button"
              [class]="buttonClass"
              aria-label="Insertar video de YouTube"
              title="Insertar video de YouTube"
              [attr.tabindex]="focusable() === 'video' ? 0 : -1"
              [disabled]="toolbarDisabled()"
              [attr.data-disabled]="toolbarDisabled() || null"
              (click)="openVideo()"
              (mousedown)="$event.preventDefault()"
              (focus)="focusable.set('video')"
              (keydown)="onToolbarKeydown($event)"
            >
              <ng-icon name="lucideSquarePlay" aria-hidden="true" />
            </button>
          </div>
          <input
            #imageInput
            type="file"
            class="hidden"
            tabindex="-1"
            aria-hidden="true"
            [accept]="imageAccept"
            (change)="onImageInput(imageInput)"
          />
          <div #root></div>
          @switch (state()) {
            @case ('loading') {
              <p class="text-muted-foreground px-3 py-2 text-sm">Cargando el editor…</p>
            }
            @case ('error') {
              <p class="text-destructive px-3 py-2 text-sm" role="alert">No se pudo cargar el editor. Recarga la página.</p>
            }
          }
        </div>
      </div>

      <!-- hidden: el diálogo se pinta en un portal de CDK; su host no debe
           ocupar una celda de la cuadrícula. -->
      <hlm-alert-dialog class="hidden" [state]="altImage() ? 'open' : 'closed'" (closed)="cancelImage()">
        <hlm-alert-dialog-content *hlmAlertDialogPortal>
          <form class="contents" (submit)="insertImage($event)">
            <hlm-alert-dialog-header>
              <h2 hlmAlertDialogTitle>Texto alternativo de la imagen</h2>
              <p hlmAlertDialogDescription>
                Describe lo que muestra la imagen: lo leen los lectores de pantalla y aparece si no carga.
              </p>
            </hlm-alert-dialog-header>
            @if (altImage(); as image) {
              <img
                class="max-h-48 w-auto self-center rounded-md border object-contain"
                [src]="image.url"
                alt=""
                [attr.width]="image.width"
                [attr.height]="image.height"
              />
            }
            <div hlmField>
              <label hlmFieldLabel [for]="inputId() + '-image-alt'">Texto alternativo</label>
              <input
                hlmInput
                [id]="inputId() + '-image-alt'"
                autocomplete="off"
                [attr.maxlength]="altMaxLength"
                [value]="alt()"
                [disabled]="decorative()"
                [attr.aria-invalid]="altProblem() ? 'true' : null"
                [attr.aria-describedby]="altProblem() ? inputId() + '-image-alt-error' : null"
                (input)="alt.set($any($event.target).value)"
              />
              @if (altProblem(); as problem) {
                <p class="text-destructive text-sm" [id]="inputId() + '-image-alt-error'">{{ problem }}</p>
              }
            </div>
            <label class="flex items-center gap-2 text-sm">
              <input type="checkbox" class="size-4" [checked]="decorative()" (change)="decorative.set($any($event.target).checked)" />
              Es decorativa: no aporta información (se inserta sin texto alternativo)
            </label>
            <hlm-alert-dialog-footer>
              <button hlmAlertDialogCancel type="button">Cancelar</button>
              <button hlmBtn type="submit">Insertar imagen</button>
            </hlm-alert-dialog-footer>
          </form>
        </hlm-alert-dialog-content>
      </hlm-alert-dialog>

      <hlm-alert-dialog class="hidden" [state]="videoOpen() ? 'open' : 'closed'" (closed)="cancelVideo()">
        <hlm-alert-dialog-content *hlmAlertDialogPortal>
          <form class="contents" (submit)="insertVideo($event)">
            <hlm-alert-dialog-header>
              <h2 hlmAlertDialogTitle>Insertar video de YouTube</h2>
              <p hlmAlertDialogDescription>
                En la web se ve una miniatura, y el video carga desde youtube-nocookie.com solo al hacer clic. Aquí se ve como
                link.
              </p>
            </hlm-alert-dialog-header>
            <div hlmField>
              <label hlmFieldLabel [for]="inputId() + '-video-url'">URL del video</label>
              <input
                hlmInput
                type="url"
                inputmode="url"
                placeholder="https://www.youtube.com/watch?v=…"
                [id]="inputId() + '-video-url'"
                autocomplete="off"
                [value]="videoUrl()"
                [attr.aria-invalid]="videoUrlProblem() ? 'true' : null"
                [attr.aria-describedby]="videoUrlProblem() ? inputId() + '-video-url-error' : null"
                (input)="videoUrl.set($any($event.target).value)"
              />
              @if (videoUrlProblem(); as problem) {
                <p class="text-destructive text-sm" [id]="inputId() + '-video-url-error'">{{ problem }}</p>
              }
            </div>
            <div hlmField>
              <label hlmFieldLabel [for]="inputId() + '-video-title'">Título</label>
              <input
                hlmInput
                [id]="inputId() + '-video-title'"
                autocomplete="off"
                [attr.maxlength]="videoTitleMaxLength"
                [value]="videoTitle()"
                [attr.aria-invalid]="videoTitleProblem() ? 'true' : null"
                [attr.aria-describedby]="videoTitleProblem() ? inputId() + '-video-title-error' : null"
                (input)="videoTitle.set($any($event.target).value)"
              />
              <p hlmFieldDescription>Se ve sobre la miniatura y lo leen los lectores de pantalla.</p>
              @if (videoTitleProblem(); as problem) {
                <p class="text-destructive text-sm" [id]="inputId() + '-video-title-error'">{{ problem }}</p>
              }
            </div>
            <hlm-alert-dialog-footer>
              <button hlmAlertDialogCancel type="button">Cancelar</button>
              <button hlmBtn type="submit">Insertar video</button>
            </hlm-alert-dialog-footer>
          </form>
        </hlm-alert-dialog-content>
      </hlm-alert-dialog>

      <section class="flex min-w-0 flex-col gap-2" [attr.aria-labelledby]="inputId() + '-preview'">
        <h2 class="flex items-center gap-2 text-sm font-medium" [id]="inputId() + '-preview'">
          <ng-icon name="lucideEye" size="1rem" aria-hidden="true" />Vista previa
        </h2>
        <div
          class="preview markdown-body min-h-96 overflow-auto rounded-lg border p-4 text-sm"
          [innerHTML]="html()"
        ></div>
      </section>
    </div>
  `,
})
export class MarkdownEditor {
  readonly value = input('');
  readonly valueChange = output<string>();
  /** Se emite al salir del editor, para marcar el campo como tocado. */
  readonly touched = output<void>();

  readonly inputId = input('markdown-editor');
  readonly label = input('Contenido');
  readonly invalid = input(false);
  readonly disabled = input(false);
  readonly describedBy = input<string>();

  protected readonly labelId = computed(() => `${this.inputId()}-label`);
  protected readonly state = signal<EditorState>('loading');

  protected readonly groups = TOOLBAR_GROUPS;
  protected readonly buttonClass = `${buttonVariants({ variant: 'ghost', size: 'icon-sm' })} editor-toolbar-button`;
  /** Formato donde está el cursor, para el aria-pressed de los botones. */
  protected readonly format = signal<FormatState>(NO_FORMAT);
  /** El botón de la barra que entra en el orden de tabulación. */
  protected readonly focusable = signal<ToolbarAction>('heading2');
  protected readonly toolbarDisabled = computed(() => this.state() !== 'ready' || this.disabled());

  private readonly images = inject(ImagesApi);
  private readonly notifier = inject(Notifier);
  protected readonly imageAccept = INLINE_IMAGE_ACCEPT;
  protected readonly altMaxLength = INLINE_IMAGE_ALT_MAX_LENGTH;
  protected readonly imageUpload = signal<ImageUpload>({ kind: 'idle' });
  protected readonly imageDisabled = computed(() => this.toolbarDisabled() || this.imageUpload().kind === 'uploading');
  /** La imagen ya subida que espera su texto alternativo. */
  protected readonly altImage = computed(() => {
    const upload = this.imageUpload();
    return upload.kind === 'alt' ? upload.image : undefined;
  });
  protected readonly alt = signal('');
  protected readonly decorative = signal(false);
  /** Se muestra solo después de intentar insertar. */
  private readonly altSubmitted = signal(false);
  protected readonly altProblem = computed(() => {
    if (!this.altSubmitted() || this.decorative()) {
      return null;
    }
    const alt = this.alt().trim();
    if (alt === '') {
      return 'Escribe el texto alternativo, o marca la imagen como decorativa.';
    }
    return alt.length > INLINE_IMAGE_ALT_MAX_LENGTH ? `Usa como máximo ${INLINE_IMAGE_ALT_MAX_LENGTH} caracteres.` : null;
  });

  /** Diálogo del video de YouTube (ADR-042, punto 14). */
  protected readonly videoTitleMaxLength = YOUTUBE_TITLE_MAX_LENGTH;
  protected readonly videoOpen = signal(false);
  protected readonly videoUrl = signal('');
  protected readonly videoTitle = signal('');
  /** Los errores se muestran solo después de intentar insertar. */
  private readonly videoSubmitted = signal(false);
  protected readonly videoUrlProblem = computed(() => {
    if (!this.videoSubmitted()) {
      return null;
    }
    if (this.videoUrl().trim() === '') {
      return 'Pega la URL del video.';
    }
    return canonicalYouTubeUrl(this.videoUrl()) === null
      ? 'No es una URL de un video de YouTube. Usa la de la barra del navegador o la de «Compartir» (https://youtu.be/…).'
      : null;
  });
  protected readonly videoTitleProblem = computed(() => {
    if (!this.videoSubmitted()) {
      return null;
    }
    const title = this.videoTitle().trim();
    if (title === '') {
      return 'Escribe el título del video.';
    }
    return title.length > YOUTUBE_TITLE_MAX_LENGTH ? `Usa como máximo ${YOUTUBE_TITLE_MAX_LENGTH} caracteres.` : null;
  });

  private readonly root = viewChild.required<ElementRef<HTMLElement>>('root');
  private readonly toolbar = viewChild.required<ElementRef<HTMLElement>>('toolbar');
  private readonly theme = inject(MILKDOWN_THEME_LOADER);
  private readonly editor = signal<MilkdownHandle | undefined>(undefined);
  /**
   * Último Markdown que el editor tiene: el que emitió o el que se le aplicó.
   * Cuando `value` vuelve con ese mismo texto (el formulario devuelve lo que el
   * editor emitió) no se reaplica, para no mover el cursor.
   */
  private current = '';
  private readonly destroyRef = inject(DestroyRef);

  /** Texto que muestra la vista previa: `value` con el debounce aplicado. */
  private readonly previewSource = signal<string | undefined>(undefined);
  protected readonly html = computed(() => renderMarkdown(this.previewSource() ?? ''));

  constructor() {
    effect((onCleanup) => {
      const value = this.value();

      // El primer valor (el contenido inicial) no espera.
      if (untracked(this.previewSource) === undefined) {
        this.previewSource.set(value);
        return;
      }

      // Cada tecla reprograma el timer: solo se renderiza el último valor.
      const timer = setTimeout(() => this.previewSource.set(value), PREVIEW_DEBOUNCE_MS);
      onCleanup(() => clearTimeout(timer));
    });

    // Un valor que llega de fuera (por ejemplo, el post cargado de la API).
    effect(() => {
      const editor = this.editor();
      const value = this.value();
      if (editor && value !== this.current) {
        this.current = value;
        editor.setMarkdown(value);
      }
    });

    effect(() => this.editor()?.setReadonly(this.disabled()));

    // Atributos de accesibilidad del área editable. ProseMirror solo maneja los
    // suyos (class, contenteditable, translate), así que estos se conservan.
    effect(() => {
      const dom = this.editor()?.dom;
      if (!dom) {
        return;
      }
      setAttributes(dom, {
        id: this.inputId(),
        role: 'textbox',
        'aria-multiline': 'true',
        'aria-labelledby': this.labelId(),
        'aria-describedby': this.describedBy() || null,
        'aria-invalid': this.invalid() ? 'true' : null,
        'aria-disabled': this.disabled() ? 'true' : null,
      });
    });

    afterNextRender(() => void this.load(this.destroyRef));
  }

  /**
   * Emite ya, por `valueChange`, el cambio que el debounce de Milkdown todavía
   * no avisó. Es síncrono: al volver, el formulario tiene el último contenido.
   */
  flush(): void {
    this.editor()?.flush();
  }

  protected apply(action: FormatAction): void {
    this.editor()?.format(action);
  }

  protected onImageInput(input: HTMLInputElement): void {
    const file = input.files?.[0];
    // Sin esto, elegir otra vez el mismo archivo no dispararía `change`.
    input.value = '';
    if (file) {
      this.uploadImage([file]);
    }
  }

  /**
   * Sube la imagen elegida, pegada o soltada (ADR-040, punto 8) y, al
   * terminar, pide su texto alternativo. Una a la vez: con varias, solo la
   * primera.
   */
  private uploadImage(files: readonly File[]): void {
    const [file] = files;
    if (!file || this.imageUpload().kind === 'uploading' || this.altImage()) {
      return;
    }
    // El progreso y los errores van en avisos (BLOG-229), no sobre la barra:
    // en un post largo, ese texto quedaba fuera de la pantalla y la subida
    // fallida parecía no hacer nada.
    const problem = inlineImageFileProblem(file);
    if (problem) {
      this.notifier.error(problem);
      return;
    }

    this.imageUpload.set({ kind: 'uploading' });
    const uploading: ToastId = this.notifier.loading('Subiendo la imagen…');
    this.images
      .upload(file)
      // finalize también corre si el editor se destruye a media subida: el
      // aviso de carga no tiene cierre automático.
      .pipe(
        finalize(() => this.notifier.dismiss(uploading)),
        takeUntilDestroyed(this.destroyRef),
      )
      .subscribe({
        next: (image) => {
          // El diálogo del texto alternativo toma el relevo; el aviso de
          // éxito llega al insertar.
          this.alt.set('');
          this.decorative.set(false);
          this.altSubmitted.set(false);
          this.imageUpload.set({ kind: 'alt', image });
        },
        error: (error: unknown) => {
          const message = error instanceof ApiError ? error.message : 'No se pudo subir la imagen. Inténtalo de nuevo.';
          this.imageUpload.set({ kind: 'idle' });
          this.notifier.error(message);
        },
      });
  }

  protected insertImage(event: Event): void {
    event.preventDefault();
    const image = this.altImage();
    if (!image) {
      return;
    }
    this.altSubmitted.set(true);
    if (this.altProblem()) {
      return;
    }
    const alt = this.decorative() ? '' : this.alt().trim();
    this.imageUpload.set({ kind: 'idle' });
    this.editor()?.insertImage(image.url, alt);
    this.notifier.success('Imagen subida e insertada.');
  }

  /** Cancelar no inserta nada; la imagen ya subida queda en el almacén (ADR-040, punto 9). */
  protected cancelImage(): void {
    if (this.altImage()) {
      this.imageUpload.set({ kind: 'idle' });
    }
  }

  protected openVideo(): void {
    this.videoUrl.set('');
    this.videoTitle.set('');
    this.videoSubmitted.set(false);
    this.videoOpen.set(true);
  }

  protected insertVideo(event: Event): void {
    event.preventDefault();
    this.videoSubmitted.set(true);
    const href = canonicalYouTubeUrl(this.videoUrl());
    if (href === null || this.videoUrlProblem() || this.videoTitleProblem()) {
      return;
    }
    this.videoOpen.set(false);
    this.editor()?.insertVideo(href, this.videoTitle().trim());
    this.notifier.success('Video insertado.');
  }

  /** Cancelar no inserta nada. */
  protected cancelVideo(): void {
    this.videoOpen.set(false);
  }

  protected onToolbarKeydown(event: KeyboardEvent): void {
    if (event.key === 'Escape') {
      event.preventDefault();
      this.editor()?.dom.focus();
      return;
    }
    const buttons = [...this.toolbar().nativeElement.querySelectorAll<HTMLButtonElement>('button')];
    const current = buttons.indexOf(event.target as HTMLButtonElement);
    const last = buttons.length - 1;
    const next: Partial<Record<string, number>> = {
      ArrowRight: current === last ? 0 : current + 1,
      ArrowLeft: current === 0 ? last : current - 1,
      Home: 0,
      End: last,
    };
    const index = next[event.key];
    if (current < 0 || index === undefined) {
      return;
    }
    event.preventDefault();
    buttons[index]?.focus();
  }

  protected onFocusOut(event: FocusEvent): void {
    const frame = event.currentTarget as HTMLElement;
    if (!(event.relatedTarget instanceof Node && frame.contains(event.relatedTarget))) {
      this.touched.emit();
    }
  }

  private async load(destroyRef: DestroyRef): Promise<void> {
    let destroyed = false;
    destroyRef.onDestroy(() => {
      destroyed = true;
      void this.editor()?.destroy();
    });

    try {
      const [{ createMilkdown }] = await Promise.all([import('./milkdown'), this.theme.load()]);
      if (destroyed) {
        return;
      }
      this.current = untracked(this.value);
      const editor = await createMilkdown({
        root: this.root().nativeElement,
        markdown: this.current,
        readonly: untracked(this.disabled),
        onChange: (markdown) => {
          this.current = markdown;
          this.valueChange.emit(markdown);
        },
        onFormatChange: (format) => this.format.set(format),
        onImageFiles: (files) => this.uploadImage(files),
      });
      // Si el componente se destruyó mientras se creaba, el editor no llegó a
      // la señal y nadie más lo destruiría.
      if (destroyed) {
        await editor.destroy();
        return;
      }
      this.editor.set(editor);
      this.state.set('ready');
    } catch (error) {
      console.error('No se pudo cargar el editor', error);
      this.state.set('error');
    }
  }
}

function setAttributes(element: HTMLElement, attributes: Record<string, string | null>): void {
  for (const [name, value] of Object.entries(attributes)) {
    if (value === null) {
      element.removeAttribute(name);
    } else {
      element.setAttribute(name, value);
    }
  }
}
