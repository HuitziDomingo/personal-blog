import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  input,
  signal,
  untracked,
  viewChild,
  viewChildren,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { AbstractControl, NonNullableFormBuilder, ReactiveFormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideArrowLeft,
  lucideCircleAlert,
  lucideEyeOff,
  lucideImagePlus,
  lucideLoaderCircle,
  lucidePlus,
  lucideSave,
  lucideSend,
  lucideShieldAlert,
  lucideTrash2,
} from '@ng-icons/lucide';
import { HlmAlertDialogImports } from '@spartan-ng/helm/alert-dialog';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { buttonVariants, HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmFieldImports } from '@spartan-ng/helm/field';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmTextareaImports } from '@spartan-ng/helm/textarea';
import { finalize, Observable, Subject, Subscription } from 'rxjs';

import { Work, WorkStatus } from '../../core/api/api-types';
import { ImagesApi, INLINE_IMAGE_TYPES, MAX_INLINE_IMAGE_BYTES } from '../../core/api/images-api';
import { WorksApi } from '../../core/api/works-api';
import { Notifier } from '../../core/feedback/notifier';
import { ApiError } from '../../core/http/api-error';
import { MarkdownEditor } from '../../shared/markdown-editor/markdown-editor';
import {
  coverAltMissing,
  createLinkGroup,
  createWorkForm,
  formValueOf,
  isSlugEditable,
  missingForPublish,
  toWorkWrite,
  WORK_LANGUAGE_LABELS,
  WORK_LANGUAGES,
  WORK_LIMITS,
  WorkLanguage,
} from './work-form';
import { WORK_STATUS_LABELS } from './work-display';

/** Valor del parámetro `:id` para crear un trabajo. */
export const NEW_WORK_ID = 'new';

/** El aviso fijo junto a la descripción (ADR-041, punto 4). */
export const PERSONAL_DATA_NOTICE = 'No pongas teléfonos ni datos personales: esta página es pública.';

type Action = { label: string; status: WorkStatus; variant: 'default' | 'outline'; icon: string };

function savedNotice(before: WorkStatus | null, after: WorkStatus): string {
  if (after === 'published') {
    return before === 'published' ? 'Cambios guardados.' : 'Trabajo publicado.';
  }
  return before === 'published' ? 'Trabajo despublicado: ahora es un borrador.' : 'Borrador guardado.';
}

const SLUG_CONFLICTS: Record<string, string> = {
  'slug already exists': 'Ese slug ya está en uso. Elige otro.',
  'slug cannot change once the work has been published':
    'El slug ya no se puede cambiar porque el trabajo ya se publicó.',
};

/**
 * Crear (`/works/new`) y editar (`/works/:id`) un trabajo del portafolio
 * (ADR-041, punto 9). Como el editor de posts: la misma ruta para las dos URLs,
 * avisos, guarda de cambios sin guardar y mensajes de error. Los textos van en
 * dos pestañas, Español e Inglés; las dos quedan montadas (la inactiva,
 * oculta) para no perder lo escrito ni el historial del editor al cambiar.
 */
@Component({
  selector: 'app-work-editor-page',
  imports: [
    ReactiveFormsModule,
    RouterLink,
    NgIcon,
    MarkdownEditor,
    HlmAlertDialogImports,
    HlmBadgeImports,
    HlmButtonImports,
    HlmFieldImports,
    HlmInputImports,
    HlmTextareaImports,
  ],
  providers: [
    provideIcons({
      lucideArrowLeft,
      lucideCircleAlert,
      lucideEyeOff,
      lucideImagePlus,
      lucideLoaderCircle,
      lucidePlus,
      lucideSave,
      lucideSend,
      lucideShieldAlert,
      lucideTrash2,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    class: 'glass-card mx-auto flex w-full max-w-6xl flex-col gap-6 p-4 sm:p-6 min-[1440px]:max-w-7xl min-[1920px]:max-w-[100rem]',
    '(window:beforeunload)': 'onBeforeUnload($event)',
  },
  template: `
    <header class="flex flex-wrap items-center gap-3">
      <a hlmBtn variant="ghost" size="sm" routerLink="/works"><ng-icon name="lucideArrowLeft" aria-hidden="true" />Trabajos</a>
      <h1 #heading tabindex="-1" class="text-2xl font-semibold outline-none">
        {{ isNew() ? 'Nuevo trabajo' : 'Editar trabajo' }}
      </h1>
      @if (work(); as current) {
        <span hlmBadge [variant]="current.status === 'published' ? 'default' : 'secondary'">
          {{ statusLabels[current.status] }}
        </span>
      }
    </header>

    @if (loading()) {
      <p class="text-muted-foreground flex items-center gap-2 text-sm"><ng-icon name="lucideLoaderCircle" class="animate-spin motion-reduce:animate-none" aria-hidden="true" />Cargando trabajo…</p>
    } @else if (loadError(); as message) {
      <div role="alert" class="border-destructive/40 bg-destructive/5 flex flex-wrap items-center gap-3 rounded-lg border p-3">
        <ng-icon name="lucideCircleAlert" class="text-destructive" aria-hidden="true" />
        <p class="min-w-0 flex-1 text-sm">{{ message }}</p>
        <a hlmBtn variant="outline" size="sm" routerLink="/works">Volver a la lista</a>
      </div>
    } @else {
      <form class="flex flex-col gap-6" [formGroup]="form" (ngSubmit)="save(primaryAction().status)" novalidate>
        @if (saveError(); as message) {
          <p class="text-destructive text-sm" data-testid="save-error">{{ message }}</p>
        }

        <div hlmFieldGroup>
          <div hlmField>
            <label hlmFieldLabel for="slug">Slug</label>
            <input
              hlmInput
              id="slug"
              formControlName="slug"
              autocomplete="off"
              spellcheck="false"
              [attr.maxlength]="limits.slug"
              [readonly]="!slugEditable()"
            />
            <p hlmFieldDescription>{{ slugHint() }}</p>
            <hlm-field-error validator="required">Escribe un slug.</hlm-field-error>
            <hlm-field-error validator="pattern">
              Usa solo minúsculas sin acentos, números y guiones entre palabras.
            </hlm-field-error>
            <hlm-field-error validator="server">{{ form.controls.slug.errors?.['server'] }}</hlm-field-error>
          </div>

          <div class="grid gap-4 sm:grid-cols-2">
            <div hlmField>
              <label hlmFieldLabel for="client">Cliente o empresa</label>
              <input hlmInput id="client" formControlName="client" [attr.maxlength]="limits.client" />
            </div>
            <div hlmField>
              <label hlmFieldLabel for="role">Rol</label>
              <input hlmInput id="role" formControlName="role" [attr.maxlength]="limits.role" />
            </div>
          </div>

          <fieldset hlmFieldSet formGroupName="dates">
            <legend hlmFieldLegend>Fechas</legend>
            <div class="grid gap-4 sm:grid-cols-2">
              <div hlmField>
                <label hlmFieldLabel for="start-date">Inicio</label>
                <input hlmInput id="start-date" type="month" formControlName="startDate" placeholder="AAAA-MM" />
                <hlm-field-error validator="pattern">Usa el formato AAAA-MM.</hlm-field-error>
              </div>
              <div hlmField>
                <label hlmFieldLabel for="end-date">Fin</label>
                <input
                  hlmInput
                  id="end-date"
                  type="month"
                  formControlName="endDate"
                  placeholder="AAAA-MM"
                  aria-describedby="end-date-hint"
                />
                <p hlmFieldDescription id="end-date-hint">Vacío si el trabajo sigue en curso.</p>
                <hlm-field-error validator="pattern">Usa el formato AAAA-MM.</hlm-field-error>
              </div>
            </div>
            @if (datesOutOfOrder()) {
              <p role="alert" class="text-destructive text-sm">La fecha de fin no puede ser anterior a la de inicio.</p>
            }
          </fieldset>

          <div hlmField>
            <label hlmFieldLabel for="stack">Stack</label>
            <input hlmInput id="stack" formControlName="stack" autocomplete="off" />
            <p hlmFieldDescription>Separado por comas. Hasta {{ limits.stack }}, de hasta {{ limits.stackItem }} caracteres.</p>
            <hlm-field-error validator="maxItems">Hay demasiadas tecnologías.</hlm-field-error>
            <hlm-field-error validator="maxItemLength">Alguna tecnología es demasiado larga.</hlm-field-error>
          </div>
        </div>

        <fieldset hlmFieldSet>
          <legend hlmFieldLegend>Enlaces</legend>
          <p hlmFieldDescription>Hasta {{ limits.links }}. Solo https://; no se aceptan mailto: ni tel:.</p>
          <div formArrayName="links" class="flex flex-col gap-3">
            @for (link of form.controls.links.controls; track link; let i = $index) {
              <div [formGroupName]="i" class="grid items-start gap-2 sm:grid-cols-[1fr_2fr_auto]" role="group" [attr.aria-label]="'Enlace ' + (i + 1)">
                <div hlmField>
                  <label hlmFieldLabel [for]="'link-label-' + i">Texto del enlace {{ i + 1 }}</label>
                  <input hlmInput [id]="'link-label-' + i" formControlName="label" [attr.maxlength]="limits.linkLabel" />
                  <hlm-field-error validator="required">Escribe el texto.</hlm-field-error>
                </div>
                <div hlmField>
                  <label hlmFieldLabel [for]="'link-href-' + i">URL del enlace {{ i + 1 }}</label>
                  <input hlmInput [id]="'link-href-' + i" type="url" formControlName="href" [attr.maxlength]="limits.url" />
                  <hlm-field-error validator="required">Escribe la URL.</hlm-field-error>
                  <hlm-field-error validator="url">Escribe una URL completa que empiece con https://.</hlm-field-error>
                </div>
                <button hlmBtn variant="ghost" size="sm" type="button" class="sm:mt-6" [disabled]="saving()" (click)="removeLink(i)">
                  <ng-icon name="lucideTrash2" aria-hidden="true" /><span class="sr-only">Quitar el enlace {{ i + 1 }}</span>
                </button>
              </div>
            }
          </div>
          @if (form.controls.links.length < limits.links) {
            <button hlmBtn variant="outline" size="sm" type="button" class="self-start" [disabled]="saving()" (click)="addLink()">
              <ng-icon name="lucidePlus" aria-hidden="true" />Añadir enlace
            </button>
          }
        </fieldset>

        <fieldset hlmFieldSet formGroupName="cover">
          <legend hlmFieldLegend>Portada</legend>
          @if (form.controls.cover.controls.url.value; as url) {
            <img [src]="url" alt="" class="max-h-48 w-auto self-start rounded-lg border" />
            <div class="grid gap-4 sm:grid-cols-2">
              <div hlmField>
                <label hlmFieldLabel for="cover-alt-es">Texto alternativo (español)</label>
                <input hlmInput id="cover-alt-es" formControlName="altEs" [attr.maxlength]="limits.coverAlt" />
                <hlm-field-error validator="required">Describe la imagen en español.</hlm-field-error>
              </div>
              <div hlmField>
                <label hlmFieldLabel for="cover-alt-en">Texto alternativo (inglés)</label>
                <input hlmInput id="cover-alt-en" formControlName="altEn" [attr.maxlength]="limits.coverAlt" />
                <p hlmFieldDescription>Obligatorio para publicar.</p>
                <hlm-field-error validator="required">Describe la imagen en inglés.</hlm-field-error>
              </div>
            </div>
            <button hlmBtn variant="outline" size="sm" type="button" class="self-start" [disabled]="saving()" (click)="removeCover()">
              <ng-icon name="lucideTrash2" aria-hidden="true" />Quitar la portada
            </button>
          } @else {
            <p hlmFieldDescription>JPEG o PNG de hasta 2 MB. Se guarda sin metadatos.</p>
          }
          <!-- Un <label> con el aspecto del botón: abre el selector de archivos
               del <input> oculto, que sigue en el orden de tabulación. -->
          <label class="self-start focus-within:ring-ring/50 focus-within:ring-3" [class]="uploadButtonClass" [class.opacity-50]="coverUploading() || saving()">
            @if (coverUploading()) {
              <ng-icon name="lucideLoaderCircle" class="animate-spin motion-reduce:animate-none" aria-hidden="true" />Subiendo…
            } @else {
              <ng-icon name="lucideImagePlus" aria-hidden="true" />{{ form.controls.cover.controls.url.value ? 'Cambiar la portada' : 'Subir portada' }}
            }
            <input
              type="file"
              class="sr-only"
              data-testid="cover-file"
              [accept]="imageTypes"
              [disabled]="coverUploading() || saving()"
              (change)="uploadCover($event)"
            />
          </label>
        </fieldset>

        <section aria-labelledby="textos-titulo" class="flex flex-col gap-4">
          <h2 id="textos-titulo" class="text-lg font-semibold">Textos</h2>
          <div role="tablist" aria-label="Idioma" class="bg-muted inline-flex self-start rounded-lg p-1">
            @for (language of languages; track language) {
              <button
                type="button"
                role="tab"
                class="focus-visible:ring-ring/50 rounded-md px-3 py-1.5 text-sm font-medium outline-none focus-visible:ring-3"
                [class.bg-background]="activeTab() === language"
                [class.shadow-sm]="activeTab() === language"
                [id]="'tab-' + language"
                [attr.aria-selected]="activeTab() === language"
                [attr.aria-controls]="'panel-' + language"
                [tabIndex]="activeTab() === language ? 0 : -1"
                (click)="activeTab.set(language)"
                (keydown)="onTabKeydown($event)"
              >
                {{ languageLabels[language] }}
                @if (tabHasErrors(language)) {
                  <span aria-hidden="true" class="text-destructive">•</span><span class="sr-only"> (con errores)</span>
                }
              </button>
            }
          </div>

          <p class="bg-muted/60 flex items-start gap-2 rounded-lg border p-3 text-sm" data-testid="personal-data-notice">
            <ng-icon name="lucideShieldAlert" class="mt-0.5 shrink-0" aria-hidden="true" />{{ personalDataNotice }}
          </p>

          @for (language of languages; track language) {
            <div
              role="tabpanel"
              [id]="'panel-' + language"
              [attr.aria-labelledby]="'tab-' + language"
              [hidden]="activeTab() !== language"
              [formGroupName]="language"
              class="flex flex-col gap-4"
            >
              <div hlmFieldGroup>
                <div hlmField>
                  <label hlmFieldLabel [for]="language + '-title'">Título ({{ languageLabels[language] }})</label>
                  <input hlmInput [id]="language + '-title'" formControlName="title" [attr.maxlength]="limits.title" />
                  <p hlmFieldDescription>El de la rejilla de trabajos.</p>
                  <hlm-field-error validator="required">Escribe el título.</hlm-field-error>
                </div>
                <div hlmField>
                  <label hlmFieldLabel [for]="language + '-heading'">Encabezado de la página ({{ languageLabels[language] }})</label>
                  <input hlmInput [id]="language + '-heading'" formControlName="heading" [attr.maxlength]="limits.heading" />
                  <p hlmFieldDescription>Opcional. Vacío, la página usa el título.</p>
                </div>
                <div hlmField>
                  <label hlmFieldLabel [for]="language + '-summary'">Resumen ({{ languageLabels[language] }})</label>
                  <textarea hlmTextarea [id]="language + '-summary'" formControlName="summary" [attr.maxlength]="limits.summary"></textarea>
                  <p hlmFieldDescription>La tarjeta y la descripción para buscadores. Hasta {{ limits.summary }} caracteres.</p>
                  <hlm-field-error validator="required">Escribe el resumen.</hlm-field-error>
                </div>
              </div>
              <div class="flex flex-col gap-2">
                <app-markdown-editor
                  [inputId]="language + '-content'"
                  [label]="'Descripción (' + languageLabels[language] + ')'"
                  [value]="form.controls[language].controls.content.value"
                  [invalid]="contentInvalid(language)"
                  [disabled]="saving()"
                  [describedBy]="contentInvalid(language) ? language + '-content-error' : undefined"
                  (valueChange)="setContent(language, $event)"
                  (touched)="form.controls[language].controls.content.markAsTouched()"
                />
                @if (contentInvalid(language)) {
                  <p [id]="language + '-content-error'" class="text-destructive text-sm">Escribe la descripción.</p>
                }
              </div>
            </div>
          }
        </section>

        <div class="flex flex-wrap gap-2">
          @for (action of actions(); track action.status) {
            <button
              hlmBtn
              [variant]="action.variant"
              [type]="action === primaryAction() ? 'submit' : 'button'"
              [disabled]="saving()"
              (click)="action === primaryAction() ? null : save(action.status)"
            >
              <ng-icon [name]="action.icon" aria-hidden="true" />{{ action.label }}
            </button>
          }
        </div>
      </form>
    }

    <hlm-alert-dialog [state]="leaveOpen() ? 'open' : 'closed'" (closed)="resolveLeave(false)">
      <hlm-alert-dialog-content *hlmAlertDialogPortal>
        <hlm-alert-dialog-header>
          <h2 hlmAlertDialogTitle>¿Salir sin guardar?</h2>
          <p hlmAlertDialogDescription>Tienes cambios sin guardar en este trabajo. Si sales, se perderán.</p>
        </hlm-alert-dialog-header>
        <hlm-alert-dialog-footer>
          <button hlmAlertDialogCancel>Seguir editando</button>
          <button hlmAlertDialogAction variant="destructive" (click)="resolveLeave(true)">Salir sin guardar</button>
        </hlm-alert-dialog-footer>
      </hlm-alert-dialog-content>
    </hlm-alert-dialog>
  `,
})
export class WorkEditorPage {
  private readonly api = inject(WorksApi);
  private readonly images = inject(ImagesApi);
  private readonly notifier = inject(Notifier);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);
  private readonly fb = inject(NonNullableFormBuilder);
  private readonly heading = viewChild<ElementRef<HTMLElement>>('heading');
  private readonly editors = viewChildren(MarkdownEditor);

  /** Parámetro `:id` de la ruta, enlazado por `withComponentInputBinding`. */
  readonly id = input.required<string>();

  protected readonly limits = WORK_LIMITS;
  protected readonly languages = WORK_LANGUAGES;
  protected readonly languageLabels = WORK_LANGUAGE_LABELS;
  protected readonly statusLabels = WORK_STATUS_LABELS;
  protected readonly personalDataNotice = PERSONAL_DATA_NOTICE;
  protected readonly imageTypes = INLINE_IMAGE_TYPES.join(',');
  protected readonly uploadButtonClass = buttonVariants({ variant: 'outline', size: 'sm' });
  protected readonly form = createWorkForm(this.fb);

  protected readonly work = signal<Work | null>(null);
  protected readonly loading = signal(false);
  protected readonly loadError = signal<string | null>(null);
  protected readonly saving = signal(false);
  protected readonly saveError = signal<string | null>(null);
  protected readonly leaveOpen = signal(false);
  protected readonly coverUploading = signal(false);
  protected readonly activeTab = signal<WorkLanguage>('es');
  /** Cambia con cada evento del formulario: las vistas que leen su validez dependen de él. */
  private readonly formVersion = signal(0);

  protected readonly isNew = computed(() => this.id() === NEW_WORK_ID);
  protected readonly slugEditable = computed(() => isSlugEditable(this.work()));
  protected readonly slugHint = computed(() =>
    this.slugEditable()
      ? 'La URL del trabajo: /works/<slug>. Se puede cambiar hasta que se publique por primera vez.'
      : 'No se puede cambiar: el trabajo ya se publicó y cambiarlo rompería su URL.',
  );
  protected readonly datesOutOfOrder = computed(() => {
    this.formVersion();
    return this.form.controls.dates.hasError('datesOrder');
  });

  protected readonly actions = computed<Action[]>(() =>
    this.work()?.status === 'published'
      ? [
          { label: 'Guardar cambios', status: 'published', variant: 'default', icon: 'lucideSave' },
          { label: 'Despublicar', status: 'draft', variant: 'outline', icon: 'lucideEyeOff' },
        ]
      : [
          { label: 'Guardar borrador', status: 'draft', variant: 'default', icon: 'lucideSave' },
          { label: 'Publicar', status: 'published', variant: 'outline', icon: 'lucideSend' },
        ],
  );
  protected readonly primaryAction = computed(() => this.actions()[0]);

  private leaveDecision: Subject<boolean> | null = null;
  private loadSubscription: Subscription | null = null;

  constructor() {
    this.form.events.pipe(takeUntilDestroyed()).subscribe(() => this.formVersion.update((n) => n + 1));

    effect(() => {
      const id = this.id();
      untracked(() => {
        if (id === NEW_WORK_ID) {
          this.loadSubscription?.unsubscribe();
          this.loading.set(false);
          this.loadError.set(null);
          this.reset(null);
        } else if (this.work()?.id !== id) {
          this.load(id);
        }
      });
    });
  }

  /** Para el guard de cambios sin guardar. */
  hasUnsavedChanges(): boolean {
    this.flushEditors();
    return this.form.dirty || this.saving() || this.coverUploading();
  }

  /** Pregunta antes de salir con cambios sin guardar. */
  confirmLeave(): Observable<boolean> {
    this.leaveDecision?.next(false);
    this.leaveDecision = new Subject<boolean>();
    this.leaveOpen.set(true);
    return this.leaveDecision.asObservable();
  }

  protected resolveLeave(leave: boolean): void {
    const decision = this.leaveDecision;
    this.leaveDecision = null;
    this.leaveOpen.set(false);
    if (decision) {
      decision.next(leave);
      decision.complete();
    }
  }

  protected onBeforeUnload(event: BeforeUnloadEvent): void {
    if (this.hasUnsavedChanges()) {
      event.preventDefault();
    }
  }

  protected contentInvalid(language: WorkLanguage): boolean {
    this.formVersion();
    const content = this.form.controls[language].controls.content;
    return content.touched && content.hasError('required');
  }

  protected tabHasErrors(language: WorkLanguage): boolean {
    this.formVersion();
    const group = this.form.controls[language];
    return Object.values(group.controls).some((control) => control.invalid && control.touched);
  }

  /** Flechas, Inicio y Fin entre las pestañas (patrón de pestañas de la APG). */
  protected onTabKeydown(event: KeyboardEvent): void {
    const index = this.languages.indexOf(this.activeTab());
    const last = this.languages.length - 1;
    const next =
      event.key === 'ArrowRight' ? (index === last ? 0 : index + 1)
      : event.key === 'ArrowLeft' ? (index === 0 ? last : index - 1)
      : event.key === 'Home' ? 0
      : event.key === 'End' ? last
      : null;
    if (next === null) {
      return;
    }
    event.preventDefault();
    const language = this.languages[next];
    this.activeTab.set(language);
    document.getElementById(`tab-${language}`)?.focus();
  }

  protected setContent(language: WorkLanguage, value: string): void {
    const content = this.form.controls[language].controls.content;
    content.setValue(value);
    content.markAsDirty();
  }

  protected addLink(): void {
    const links = this.form.controls.links;
    if (links.length >= WORK_LIMITS.links) {
      return;
    }
    links.push(createLinkGroup(this.fb));
    links.markAsDirty();
    // El foco va al campo nuevo, que aparece en el siguiente render.
    const index = links.length - 1;
    queueMicrotask(() => document.getElementById(`link-label-${String(index)}`)?.focus());
  }

  protected removeLink(index: number): void {
    const links = this.form.controls.links;
    links.removeAt(index);
    links.markAsDirty();
  }

  protected uploadCover(event: Event): void {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    // Se vacía para poder elegir el mismo archivo otra vez.
    input.value = '';
    if (!file || this.coverUploading()) {
      return;
    }
    if (!(INLINE_IMAGE_TYPES as readonly string[]).includes(file.type)) {
      this.notifier.error('La portada debe ser un JPEG o un PNG.');
      return;
    }
    if (file.size > MAX_INLINE_IMAGE_BYTES) {
      this.notifier.error('La imagen pesa más de 2 MB.');
      return;
    }

    this.coverUploading.set(true);
    this.images
      .upload(file)
      .pipe(
        finalize(() => this.coverUploading.set(false)),
        takeUntilDestroyed(this.destroyRef),
      )
      .subscribe({
        next: (image) => {
          const cover = this.form.controls.cover;
          cover.controls.url.setValue(image.url);
          cover.markAsDirty();
          this.notifier.success('Portada subida. Escribe su texto alternativo y guarda el trabajo.');
          queueMicrotask(() => document.getElementById('cover-alt-es')?.focus());
        },
        error: (error: unknown) => this.notifier.error(messageOf(error)),
      });
  }

  protected removeCover(): void {
    const cover = this.form.controls.cover;
    cover.setValue({ url: '', altEs: '', altEn: '' });
    cover.markAsDirty();
  }

  protected save(status: WorkStatus): void {
    this.flushEditors();
    this.clearPublishErrors();
    this.form.markAllAsTouched();
    if (this.saving()) {
      return;
    }

    const value = this.form.getRawValue();
    if (coverAltMissing(value)) {
      this.form.controls.cover.controls.altEs.setErrors({ required: true });
    }
    const missing = status === 'published' ? missingForPublish(value) : [];
    for (const field of missing) {
      this.form.get(field.path)?.setErrors({ ...this.form.get(field.path)?.errors, required: true });
    }

    if (this.form.invalid) {
      const message =
        missing.length > 0
          ? `Para publicar falta: ${missing.map((field) => field.label).join(', ')}.`
          : 'Revisa los campos marcados.';
      this.saveError.set(message);
      this.notifier.error(message);
      this.showFirstInvalidTab();
      return;
    }

    const current = this.work();
    const body = toWorkWrite(value, status);
    const request = current ? this.api.update(current.id, body) : this.api.create(body);

    this.saving.set(true);
    this.saveError.set(null);
    this.form.disable({ emitEvent: false });
    const done = () => {
      this.form.enable({ emitEvent: false });
      this.saving.set(false);
    };

    request.pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (saved) => {
        done();
        this.reset(saved);
        this.notifier.success(savedNotice(current?.status ?? null, saved.status));
        if (!current) {
          void this.router.navigate(['/works', saved.id], { replaceUrl: true });
        }
      },
      error: (error: unknown) => {
        done();
        this.showSaveError(error);
      },
    });
  }

  private flushEditors(): void {
    for (const editor of this.editors()) {
      editor.flush();
    }
  }

  /** Los `required` de publicar se ponen a mano; se quitan antes de volver a validar. */
  private clearPublishErrors(): void {
    for (const control of this.allControls()) {
      control.updateValueAndValidity({ emitEvent: false });
    }
    this.formVersion.update((n) => n + 1);
  }

  private allControls(): AbstractControl[] {
    const controls: AbstractControl[] = [];
    for (const language of WORK_LANGUAGES) {
      controls.push(...Object.values(this.form.controls[language].controls));
    }
    controls.push(...Object.values(this.form.controls.cover.controls));
    return controls;
  }

  private showFirstInvalidTab(): void {
    const invalid = WORK_LANGUAGES.find((language) => this.form.controls[language].invalid);
    if (invalid && this.form.controls.slug.valid) {
      this.activeTab.set(invalid);
    }
  }

  private load(id: string): void {
    this.loadSubscription?.unsubscribe();
    this.loading.set(true);
    this.loadError.set(null);

    this.loadSubscription = this.api
      .get(id)
      .pipe(
        finalize(() => this.loading.set(false)),
        takeUntilDestroyed(this.destroyRef),
      )
      .subscribe({
        next: (work) => this.reset(work),
        error: (error: unknown) => this.loadError.set(messageOf(error)),
      });
  }

  private reset(work: Work | null): void {
    this.work.set(work);
    this.saveError.set(null);
    const links = this.form.controls.links;
    links.clear({ emitEvent: false });
    for (const link of work?.links ?? []) {
      links.push(createLinkGroup(this.fb, link.label, link.href), { emitEvent: false });
    }
    if (work) {
      this.form.reset({ ...formValueOf(work), links: work.links });
    } else {
      this.form.reset();
    }
  }

  private showSaveError(error: unknown): void {
    const apiError = error instanceof ApiError ? error : ApiError.from(error, 'work');

    if (apiError.status === 409) {
      const slug = this.form.controls.slug;
      const message = SLUG_CONFLICTS[apiError.detail ?? ''] ?? apiError.message;
      slug.setErrors({ server: message });
      this.notifier.error(message);
      slug.markAsTouched();
      document.getElementById('slug')?.focus();
      return;
    }

    this.saveError.set(apiError.message);
    this.notifier.error(apiError.message);
    this.heading()?.nativeElement.focus();
  }
}

function messageOf(error: unknown): string {
  return error instanceof ApiError ? error.message : ApiError.from(error, 'work').message;
}
