import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  ElementRef,
  inject,
  Injector,
  input,
  output,
  signal,
  viewChild,
  viewChildren,
} from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideCircleAlert, lucideExternalLink } from '@ng-icons/lucide';
import { renderMarkdown } from '@personal-blog/markdown';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { map, Observable, Subscription } from 'rxjs';

import {
  AssistantError,
  ContextSuggestion,
  CoverIdea,
  MetadataSuggestion,
  WritingAssistant,
} from '../../core/assistant/writing-assistant';
import { Notifier } from '../../core/feedback/notifier';
import { diffText, TextDiff } from './text-diff';
import { TextDiffView } from './text-diff-view';

export type AssistantAction = 'improve' | 'metadata' | 'cover' | 'context';

type Suggestion =
  | { action: 'improve'; content: string }
  | { action: 'metadata'; metadata: MetadataSuggestion }
  | { action: 'cover'; cover: CoverIdea }
  | { action: 'context'; context: ContextSuggestion };

type PanelState =
  | { kind: 'idle' }
  | { kind: 'loading'; action: AssistantAction }
  | { kind: 'error'; action: AssistantAction; message: string }
  | { kind: 'ready'; suggestion: Suggestion };

const ACTIONS: AssistantAction[] = ['improve', 'metadata', 'cover', 'context'];

type ImproveView = 'diff' | 'preview' | 'markdown';

const IMPROVE_VIEWS: { id: ImproveView; label: string }[] = [
  { id: 'diff', label: 'Cambios' },
  { id: 'preview', label: 'Vista previa' },
  { id: 'markdown', label: 'Markdown' },
];

const ACTION_LABELS: Record<AssistantAction, string> = {
  improve: 'Mejorar redacción',
  metadata: 'Sugerir título, extracto y tags',
  cover: 'Idea de imagen de portada',
  context: 'Mejorar con mi contexto',
};

/**
 * Panel «Asistente» del editor: pide sugerencias a WritingAssistant y deja
 * aplicarlas o descartarlas. Nunca cambia el formulario por su cuenta: solo
 * emite lo que el autor aplica, y la redacción aplicada se puede deshacer.
 */
@Component({
  selector: 'app-assistant-panel',
  imports: [HlmButtonImports, NgIcon, RouterLink, TextDiffView],
  providers: [provideIcons({ lucideCircleAlert, lucideExternalLink })],
  styleUrl: './assistant-panel.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section aria-labelledby="assistant-title" class="assistant-panel flex flex-col gap-3 rounded-xl border p-4">
      <div class="flex flex-col gap-1">
        <h2 id="assistant-title" class="text-base font-semibold">Asistente</h2>
        <p class="assistant-muted text-sm" data-testid="assistant-notice">{{ notice }}</p>
      </div>

      <div class="flex flex-wrap gap-2">
        @for (action of actions(); track action) {
          <button
            #actionButton
            hlmBtn
            variant="outline"
            size="sm"
            type="button"
            [attr.data-action]="action"
            [disabled]="disabled() || state().kind === 'loading'"
            (click)="request(action)"
          >
            {{ labels[action] }}
          </button>
        }
      </div>

      <!-- Una sola región viva, con textos cortos; los errores van en role=alert.
           Sin role=status: el editor ya tiene el suyo para los avisos de guardado.
           Vacía queda sr-only (fuera del flujo, sin hueco) y nunca con display:none. -->
      <p aria-live="polite" aria-atomic="true" data-testid="assistant-announcement" class="assistant-muted text-sm empty:sr-only">{{ announcement() }}</p>

      @if (canUndo()) {
        <div class="flex flex-wrap items-center gap-2 text-sm">
          <span>Se reemplazó el contenido con la redacción sugerida.</span>
          <button hlmBtn variant="outline" size="sm" type="button" [disabled]="disabled()" (click)="undo()">Deshacer</button>
        </div>
      }

      @switch (state().kind) {
        @case ('error') {
          <div role="alert" class="border-destructive/40 bg-destructive/5 flex flex-wrap items-center gap-3 rounded-lg border p-3">
            <ng-icon name="lucideCircleAlert" class="text-destructive" aria-hidden="true" />
            <p class="min-w-0 flex-1 text-sm">{{ errorMessage() }}</p>
            <button #retryButton hlmBtn variant="outline" size="sm" type="button" [disabled]="disabled()" (click)="retry()">
              Reintentar
            </button>
          </div>
        }
        @case ('ready') {
          @let suggestion = currentSuggestion()!;
          <article
            #suggestionCard
            tabindex="-1"
            aria-labelledby="suggestion-title"
            class="assistant-inset flex flex-col gap-3 rounded-lg border p-3 text-sm outline-none"
          >
            @switch (suggestion.action) {
              @case ('improve') {
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <h3 id="suggestion-title" class="font-medium">Redacción sugerida</h3>
                  <div role="group" aria-label="Cómo ver la sugerencia" class="flex flex-wrap gap-1">
                    @for (view of improveViews; track view.id) {
                      <button
                        hlmBtn
                        [variant]="improveView() === view.id ? 'outline' : 'ghost'"
                        size="sm"
                        type="button"
                        aria-controls="suggestion-body"
                        [attr.aria-pressed]="improveView() === view.id"
                        (click)="improveView.set(view.id)"
                      >
                        {{ view.label }}
                      </button>
                    }
                  </div>
                </div>
                @switch (improveView()) {
                  @case ('diff') {
                    <app-text-diff-view
                      id="suggestion-body"
                      summaryId="suggestion-diff-summary"
                      testId="suggestion-diff"
                      equalLabel="Sin cambios: la sugerencia es igual al contenido actual."
                      [diff]="improveDiff()!"
                    />
                  }
                  @case ('markdown') {
                    <pre id="suggestion-body" class="font-mono text-xs whitespace-pre-wrap">{{ suggestion.content }}</pre>
                  }
                  @default {
                    <!-- Sanitizado con la allowlist de @personal-blog/markdown, como la vista previa del editor. -->
                    <div id="suggestion-body" class="markdown-body" data-testid="suggestion-preview" [innerHTML]="suggestionHtml()"></div>
                  }
                }
                <p class="assistant-muted">Aplicar reemplaza el contenido completo; podrás deshacerlo.</p>
              }
              @case ('metadata') {
                <h3 id="suggestion-title" class="font-medium">Título, extracto y tags</h3>
                <dl class="grid gap-1">
                  <dt class="assistant-muted">Título</dt>
                  <dd>{{ suggestion.metadata.title }}</dd>
                  <dt class="assistant-muted">Extracto</dt>
                  <dd>{{ suggestion.metadata.excerpt }}</dd>
                  <dt class="assistant-muted">Tags</dt>
                  <dd>{{ suggestion.metadata.tags.join(', ') }}</dd>
                </dl>
              }
              @case ('cover') {
                <h3 id="suggestion-title" class="font-medium">Idea de portada</h3>
                <p class="select-all">{{ suggestion.cover.description }}</p>
                <p><span class="assistant-muted">Texto alternativo:</span> {{ suggestion.cover.altText }}</p>
                <p class="assistant-muted">Es solo la idea en texto. La imagen se genera en la sección «Portada», con su propia idea, si la API tiene las portadas encendidas.</p>
              }
              @case ('context') {
                @let context = suggestion.context;
                <h3 id="suggestion-title" class="font-medium">Sugerencias con tu contexto</h3>
                <!-- Sanitizado con la allowlist de @personal-blog/markdown, como la vista previa del editor. -->
                <div class="markdown-body" data-testid="context-suggestion" [innerHTML]="contextHtml()"></div>

                @if (context.internalLinks.length > 0) {
                  <section aria-labelledby="context-links-title" class="flex flex-col gap-1">
                    <h4 id="context-links-title" class="font-medium">Links internos sugeridos</h4>
                    <ul class="flex list-disc flex-col gap-1 ps-5" data-testid="context-links">
                      @for (link of context.internalLinks; track link.postId) {
                        <li><span class="font-medium">«{{ link.title }}»</span>: {{ link.reason }}</li>
                      }
                    </ul>
                  </section>
                }

                @if (context.contradictions.length > 0) {
                  <section aria-labelledby="context-contradictions-title" class="flex flex-col gap-1">
                    <h4 id="context-contradictions-title" class="font-medium">Posibles contradicciones</h4>
                    <ul class="flex list-disc flex-col gap-1 ps-5" data-testid="context-contradictions">
                      @for (contradiction of context.contradictions; track $index) {
                        <li><span class="font-medium">«{{ contradiction.title }}»</span>: {{ contradiction.note }}</li>
                      }
                    </ul>
                  </section>
                }

                <section aria-labelledby="context-posts-title" class="flex flex-col gap-1">
                  <h4 id="context-posts-title" class="font-medium">Posts usados como contexto</h4>
                  @if (context.posts.length === 0) {
                    <p class="assistant-muted" data-testid="context-empty">
                      Ningún post publicado se parece lo suficiente al borrador: la sugerencia no usa contexto.
                    </p>
                  } @else {
                    <ul class="flex flex-col gap-1" data-testid="context-posts">
                      @for (post of context.posts; track post.postId) {
                        <li>
                          <!-- En otra pestaña: el borrador abierto no se pierde. -->
                          <a
                            [routerLink]="['/posts', post.postId]"
                            target="_blank"
                            rel="noopener"
                            class="focus-visible:ring-ring/50 inline-flex items-center gap-1 rounded-sm underline underline-offset-2 outline-none focus-visible:ring-3"
                            >{{ post.title }}<ng-icon name="lucideExternalLink" size="0.875rem" aria-hidden="true" /><span
                              class="sr-only"
                            >
                              (se abre en otra pestaña)</span
                            ></a
                          >
                          @if (post.sections.length > 0) {
                            <span class="assistant-muted"> · {{ post.sections.join(', ') }}</span>
                          }
                        </li>
                      }
                    </ul>
                  }
                </section>
                <p class="assistant-muted">Son sugerencias: nada cambia en el borrador.</p>
              }
            }
            <div class="flex gap-2">
              @if (suggestion.action !== 'context') {
                <button hlmBtn size="sm" type="button" [disabled]="disabled()" (click)="apply(suggestion)">
                  {{ suggestion.action === 'cover' ? 'Copiar' : 'Aplicar' }}
                </button>
              }
              <button hlmBtn variant="ghost" size="sm" type="button" [disabled]="disabled()" (click)="discard()">Descartar</button>
            </div>
          </article>
        }
      }
    </section>
  `,
})
export class AssistantPanel {
  private readonly assistant = inject(WritingAssistant);
  private readonly notifier = inject(Notifier);
  private readonly destroyRef = inject(DestroyRef);
  private readonly injector = inject(Injector);

  readonly title = input('');
  readonly content = input('');
  /** El post que se edita, o null si es nuevo: sus fragmentos no son contexto. */
  readonly postId = input<string | null>(null);
  /** Mientras el editor guarda, nada del panel cambia el formulario. */
  readonly disabled = input(false);

  /** El autor aplicó una redacción (o la deshizo): reemplaza el contenido. */
  readonly applyContent = output<string>();
  /** El autor aplicó título, extracto y tags. */
  readonly applyMetadata = output<MetadataSuggestion>();

  /** Si la API tiene el RAG encendido (ADR-027). Apagado hasta saberlo. */
  private readonly contextAvailable = toSignal(this.assistant.contextAvailable(), { initialValue: false });
  /**
   * Sin idea de portada si la implementación no la ofrece (ADR-021, punto 1),
   * y sin «mejorar con mi contexto» si el RAG está apagado.
   */
  protected readonly actions = computed(() =>
    ACTIONS.filter(
      (action) =>
        (action !== 'cover' || this.assistant.suggestsCover) && (action !== 'context' || this.contextAvailable()),
    ),
  );
  protected readonly notice = this.assistant.notice;
  protected readonly labels = ACTION_LABELS;
  protected readonly state = signal<PanelState>({ kind: 'idle' });
  protected readonly announcement = signal('');
  protected readonly improveViews = IMPROVE_VIEWS;
  /**
   * La redacción sugerida se abre en «Cambios»: lo que Aplicar quitaría y
   * agregaría al contenido actual. También se ve renderizada o en Markdown.
   */
  protected readonly improveView = signal<ImproveView>('diff');
  /**
   * Contra el contenido de ahora, no el que se envió: si el autor lo edita
   * con la sugerencia abierta, el diff sigue diciendo lo que Aplicar cambia.
   * Solo se calcula en la vista «Cambios».
   */
  protected readonly improveDiff = computed<TextDiff | null>(() => {
    const suggestion = this.currentSuggestion();
    return suggestion?.action === 'improve' && this.improveView() === 'diff'
      ? diffText(this.content(), suggestion.content)
      : null;
  });
  protected readonly suggestionHtml = computed(() => {
    const suggestion = this.currentSuggestion();
    return suggestion?.action === 'improve' ? renderMarkdown(suggestion.content) : '';
  });
  protected readonly contextHtml = computed(() => {
    const suggestion = this.currentSuggestion();
    return suggestion?.action === 'context' ? renderMarkdown(suggestion.context.suggestion) : '';
  });
  /** Contenido anterior a la última redacción aplicada, para deshacerla. */
  private readonly undoContent = signal<string | null>(null);
  private readonly appliedContent = signal<string | null>(null);
  /** Deshacer solo mientras el contenido siga siendo el aplicado: si el autor
   * lo editó después, deshacer pisaría sus cambios. */
  protected readonly canUndo = computed(() => this.undoContent() !== null && this.content() === this.appliedContent());

  private readonly actionButtons = viewChildren<ElementRef<HTMLButtonElement>>('actionButton');
  private readonly suggestionCard = viewChild<ElementRef<HTMLElement>>('suggestionCard');
  private readonly retryButton = viewChild<ElementRef<HTMLButtonElement>>('retryButton');
  private pending?: Subscription;

  protected errorMessage(): string {
    const state = this.state();
    return state.kind === 'error' ? state.message : '';
  }

  protected currentSuggestion(): Suggestion | null {
    const state = this.state();
    return state.kind === 'ready' ? state.suggestion : null;
  }

  protected request(action: AssistantAction): void {
    this.pending?.unsubscribe();
    this.state.set({ kind: 'loading', action });
    this.announcement.set(`Pensando: ${ACTION_LABELS[action]}…`);

    const draft = { title: this.title(), content: this.content() };
    const suggestion$: Observable<Suggestion> =
      action === 'improve'
        ? this.assistant.improveWriting(draft).pipe(map((content) => ({ action: 'improve' as const, content })))
        : action === 'metadata'
          ? this.assistant.suggestMetadata(draft).pipe(map((metadata) => ({ action: 'metadata' as const, metadata })))
          : action === 'cover'
            ? this.assistant.suggestCover(draft).pipe(map((cover) => ({ action: 'cover' as const, cover })))
            : this.assistant
                .improveWithContext({ ...draft, postId: this.postId() })
                .pipe(map((context) => ({ action: 'context' as const, context })));

    this.pending = suggestion$.pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (suggestion) => {
        this.improveView.set('diff');
        this.state.set({ kind: 'ready', suggestion });
        this.announcement.set('Sugerencia lista.');
        // El foco pasa a la sugerencia, que acaba de aparecer.
        afterNextRender(() => this.suggestionCard()?.nativeElement.focus(), { injector: this.injector });
      },
      error: (error: unknown) => {
        this.announcement.set('');
        this.state.set({
          kind: 'error',
          action,
          message: error instanceof AssistantError ? error.message : 'El asistente no respondió. Inténtalo de nuevo.',
        });
        // El botón pulsado quedó deshabilitado: el foco pasa a «Reintentar».
        afterNextRender(() => this.retryButton()?.nativeElement.focus(), { injector: this.injector });
      },
    });
  }

  protected retry(): void {
    const state = this.state();
    if (state.kind === 'error') {
      this.request(state.action);
    }
  }

  protected async apply(suggestion: Suggestion): Promise<void> {
    switch (suggestion.action) {
      case 'improve':
        this.undoContent.set(this.content());
        this.appliedContent.set(suggestion.content);
        this.applyContent.emit(suggestion.content);
        this.finish(suggestion.action, 'Redacción aplicada.', 'toast');
        return;
      case 'metadata':
        this.applyMetadata.emit(suggestion.metadata);
        this.finish(suggestion.action, 'Título, extracto y tags aplicados.', 'toast');
        return;
      case 'cover':
        try {
          await navigator.clipboard.writeText(`${suggestion.cover.description}\n\nAlt: ${suggestion.cover.altText}`);
          this.finish(suggestion.action, 'Idea copiada al portapapeles.', 'toast');
        } catch {
          // Sin portapapeles (contexto no seguro o permiso denegado), la idea
          // sigue en pantalla y se puede seleccionar.
          this.notifier.error('No se pudo copiar: selecciona el texto y cópialo a mano.');
        }
        return;
      case 'context':
        // Solo se lee: no hay nada que aplicar.
        return;
    }
  }

  protected discard(): void {
    const suggestion = this.currentSuggestion();
    if (suggestion) {
      this.finish(suggestion.action, 'Sugerencia descartada.');
    }
  }

  protected undo(): void {
    const previous = this.undoContent();
    if (previous !== null) {
      this.applyContent.emit(previous);
      this.undoContent.set(null);
      this.focusAction('improve');
      this.announcement.set('Se restauró el contenido anterior.');
    }
  }

  /** Cierra la sugerencia y devuelve el foco al botón de su acción. */
  /**
   * Con 'toast', el resultado lo avisa el toast (BLOG-229), que ya es una
   * región viva: la del panel queda vacía para no anunciarlo dos veces.
   */
  private finish(action: AssistantAction, message: string, via: 'panel' | 'toast' = 'panel'): void {
    this.state.set({ kind: 'idle' });
    if (via === 'toast') {
      this.announcement.set('');
      this.notifier.success(message);
    } else {
      this.announcement.set(message);
    }
    this.focusAction(action);
  }

  /** Lleva el foco al botón de una acción cuando el botón que lo tenía desaparece. */
  private focusAction(action: AssistantAction): void {
    afterNextRender(
      () => this.actionButtons().find((button) => button.nativeElement.dataset['action'] === action)?.nativeElement.focus(),
      { injector: this.injector },
    );
  }
}
