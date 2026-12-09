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
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideBot, lucideCircleAlert, lucideLoaderCircle } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { finalize, interval, Subscription } from 'rxjs';

import { AgentApi, isAgentDisabled } from '../../../core/api/agent-api';
import { AgentDraft, AgentRun, AgentRunSummary } from '../../../core/api/api-types';
import { ApiError } from '../../../core/http/api-error';
import { AGENT_DISABLED_MESSAGE } from '../../../core/http/problem-messages';
import {
  AGENT_STATUS_LABELS,
  AGENT_STATUS_TONES,
  formatDuration,
  formatRunDate,
  suggestionCountLabel,
  usageLine,
} from './agent-display';
import { splitList } from '../post-form';
import { AgentCoverIdea, AgentEdit, AgentFields } from './agent-apply';
import { AgentRunView } from './agent-run-view';

/** Máximo de `content` en AgentDraft (openapi.yaml), en caracteres. */
export const MAX_AGENT_CONTENT = 50000;

/** Tiempo total por defecto de una ejecución (AGENT_TIMEOUT_SECONDS), hasta conocer el del presupuesto. */
const DEFAULT_MAX_DURATION_MS = 120_000;

/**
 * `loading` hasta que la API responde la lista; `disabled` con el 503 del
 * agente apagado; `error` si la lista falló por otra causa.
 */
type Availability = 'idle' | 'loading' | 'enabled' | 'disabled' | 'error';

/**
 * Panel «Agente editorial» del editor (ADR-035, fase 3, BLOG-197). Lanza el
 * agente sobre lo que hay en el formulario, aunque no esté guardado, espera a
 * que termine (hasta ~2 minutos, sin traza en vivo) y muestra la ejecución:
 * estado final, consumo y traza. Lista las últimas ejecuciones del post. No
 * cambia nada del post por su cuenta: aplicar una sugerencia solo cambia el
 * formulario (BLOG-198), y León guarda.
 */
@Component({
  selector: 'app-agent-panel',
  imports: [HlmButtonImports, NgIcon, AgentRunView],
  providers: [provideIcons({ lucideBot, lucideCircleAlert, lucideLoaderCircle })],
  styleUrl: './agent.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section
      aria-labelledby="agent-title"
      class="agent-panel flex flex-col gap-3 rounded-xl border p-4"
      data-testid="agent-panel"
      [attr.aria-busy]="launching()"
    >
      <div class="flex flex-col gap-1">
        <h2 id="agent-title" class="text-base font-semibold">Agente editorial</h2>
        <p class="agent-muted text-sm" data-testid="agent-notice">{{ notice() }}</p>
      </div>

      @if (canLaunch()) {
        <div class="flex flex-wrap items-center gap-2">
          <button #launchButton hlmBtn variant="outline" size="sm" type="button" [disabled]="disabled() || launching()" (click)="launch()">
            @if (launching()) {
              <ng-icon name="lucideLoaderCircle" class="animate-spin motion-reduce:animate-none" aria-hidden="true" />Revisando…
            } @else {
              <ng-icon name="lucideBot" aria-hidden="true" />Revisar con el agente
            }
          </button>
        </div>
      }

      <!-- Una sola región viva, con textos cortos; los errores van en role=alert.
           Sin role=status: el editor ya tiene el suyo para los avisos de guardado. -->
      <p aria-live="polite" aria-atomic="true" class="agent-muted text-sm empty:sr-only" data-testid="agent-announcement">{{ announcement() }}</p>

      @if (launching()) {
        <div class="agent-inset flex flex-col gap-1 rounded-lg border p-3 text-sm" data-testid="agent-waiting">
          <p class="flex items-center gap-2 font-medium">
            <ng-icon name="lucideLoaderCircle" class="animate-spin motion-reduce:animate-none" aria-hidden="true" />
            El agente está revisando el borrador.
          </p>
          <!-- role=timer no se anuncia solo (aria-live off): el lector lo lee si llega a él. -->
          <p role="timer" class="agent-muted" data-testid="agent-elapsed">{{ elapsedLabel() }}</p>
          <p class="agent-muted">Puedes seguir editando mientras tanto: revisa lo que había al lanzarlo.</p>
        </div>
      }

      @if (error(); as message) {
        <div role="alert" class="border-destructive/40 bg-destructive/5 flex flex-wrap items-center gap-3 rounded-lg border p-3">
          <ng-icon name="lucideCircleAlert" class="text-destructive" aria-hidden="true" />
          <p class="min-w-0 flex-1 text-sm" data-testid="agent-error">{{ message }}</p>
          @if (availability() === 'error') {
            <button hlmBtn variant="outline" size="sm" type="button" (click)="reload()">Reintentar</button>
          }
        </div>
      }

      @if (selected(); as run) {
        <app-agent-run-view
          #runView
          [run]="run"
          [fields]="fields()"
          [disabled]="disabled()"
          (applyEdit)="applyEdit.emit($event)"
          (coverIdea)="coverIdea.emit($event)"
        />
      } @else if (loadingRunId()) {
        <p class="agent-muted flex items-center gap-2 text-sm">
          <ng-icon name="lucideLoaderCircle" class="animate-spin motion-reduce:animate-none" aria-hidden="true" />Cargando la ejecución…
        </p>
      }

      @if (availability() === 'enabled') {
        <section aria-labelledby="agent-runs-title" class="flex flex-col gap-2 text-sm">
          <h3 id="agent-runs-title" class="font-medium">Últimas ejecuciones de este post</h3>
          @if (runs().length === 0) {
            <p class="agent-muted" data-testid="agent-runs-empty">Todavía no hay ejecuciones (se guardan 30 días).</p>
          } @else {
            <ul class="flex flex-col gap-2" data-testid="agent-runs">
              @for (item of runs(); track item.id) {
                <li>
                  <button
                    type="button"
                    class="agent-run-item agent-inset focus-visible:ring-ring/50 flex w-full flex-col items-start gap-1 rounded-lg border p-2 text-start outline-none focus-visible:ring-3"
                    [attr.aria-current]="selected()?.id === item.id ? 'true' : null"
                    [disabled]="loadingRunId() !== null"
                    (click)="select(item)"
                  >
                    <span class="flex flex-wrap items-center gap-2">
                      <span class="font-medium">{{ date(item.startedAt) }}</span>
                      <span class="agent-tone rounded border px-1.5 text-xs" [attr.data-tone]="tones[item.status]">{{ statusLabels[item.status] }}</span>
                    </span>
                    <span class="agent-muted">{{ suggestions(item.suggestionCount) }} · {{ usage(item) }}</span>
                  </button>
                </li>
              }
            </ul>
          }
        </section>
      }
    </section>
  `,
})
export class AgentPanel {
  private readonly api = inject(AgentApi);
  private readonly destroyRef = inject(DestroyRef);
  private readonly injector = inject(Injector);

  /** El post guardado; null si todavía no existe (el agente necesita su id). */
  readonly postId = input<string | null>(null);
  readonly title = input('');
  readonly excerpt = input('');
  /** Las etiquetas como las escribe el formulario: separadas por comas. */
  readonly tags = input('');
  readonly content = input('');
  /** Mientras el editor guarda. */
  readonly disabled = input(false);

  /**
   * Aplicar una sugerencia: el editor cambia ese campo del formulario y nada
   * más (BLOG-198). El panel nunca guarda ni publica.
   */
  readonly applyEdit = output<AgentEdit>();
  /** Llevar una idea de portada al panel de portadas, sin generar la imagen. */
  readonly coverIdea = output<AgentCoverIdea>();

  protected readonly fields = computed<AgentFields>(() => ({
    title: this.title(),
    excerpt: this.excerpt(),
    content: this.content(),
  }));

  protected readonly availability = signal<Availability>('idle');
  protected readonly runs = signal<AgentRunSummary[]>([]);
  protected readonly selected = signal<AgentRun | null>(null);
  protected readonly loadingRunId = signal<string | null>(null);
  protected readonly launching = signal(false);
  protected readonly elapsedMs = signal(0);
  protected readonly error = signal<string | null>(null);
  protected readonly announcement = signal('');

  protected readonly statusLabels = AGENT_STATUS_LABELS;
  protected readonly tones = AGENT_STATUS_TONES;
  protected readonly date = formatRunDate;
  protected readonly suggestions = suggestionCountLabel;

  protected readonly canLaunch = computed(() => this.postId() !== null && this.availability() === 'enabled');
  /** El tiempo total del presupuesto, según la última ejecución conocida. */
  private readonly maxDurationMs = computed(
    () => this.selected()?.budget.maxDurationMs ?? this.runs()[0]?.budget.maxDurationMs ?? DEFAULT_MAX_DURATION_MS,
  );
  protected readonly elapsedLabel = computed(
    () => `Lleva ${elapsed(this.elapsedMs())} de un máximo de ${formatDuration(this.maxDurationMs())}.`,
  );
  protected readonly notice = computed(() => {
    if (this.postId() === null) {
      return 'Guarda el post para poder revisarlo con el agente: cada ejecución queda asociada al post guardado.';
    }
    switch (this.availability()) {
      case 'idle':
      case 'loading':
        return 'Comprobando si el agente está encendido…';
      case 'disabled':
        return AGENT_DISABLED_MESSAGE;
      case 'error':
        return 'No se pudo saber si el agente está encendido.';
      case 'enabled':
        return 'Revisa lo que hay en el editor, aunque no esté guardado, y propone links internos, mejoras de estilo y SEO e ideas de portada. Aplicar una sugerencia solo cambia el formulario: nada se guarda hasta que guardes. Usa Gemini en su plan gratuito: Google puede usar el borrador para mejorar sus modelos.';
    }
  });

  private readonly launchButton = viewChild<ElementRef<HTMLButtonElement>>('launchButton');
  private readonly runView = viewChild('runView', { read: ElementRef<HTMLElement> });
  private launchSubscription?: Subscription;
  private listSubscription?: Subscription;
  private runSubscription?: Subscription;
  private timer?: Subscription;

  constructor() {
    // Otro post (por ejemplo, al guardar uno nuevo): todo lo del anterior sobra.
    effect(() => {
      const postId = this.postId();
      untracked(() => {
        this.stopLaunch();
        this.runSubscription?.unsubscribe();
        this.loadingRunId.set(null);
        this.selected.set(null);
        this.runs.set([]);
        this.error.set(null);
        this.announcement.set('');
        if (postId === null) {
          this.listSubscription?.unsubscribe();
          this.availability.set('idle');
        } else {
          this.availability.set('loading');
          this.loadRuns(postId);
        }
      });
    });
    this.destroyRef.onDestroy(() => this.timer?.unsubscribe());
  }

  protected reload(): void {
    const postId = this.postId();
    if (postId !== null) {
      this.error.set(null);
      this.availability.set('loading');
      this.loadRuns(postId);
    }
  }

  protected launch(): void {
    const postId = this.postId();
    if (postId === null || this.launching() || this.disabled()) {
      return;
    }

    const draft = this.draft();
    const problem = draftProblem(draft);
    if (problem !== null) {
      this.error.set(problem);
      return;
    }

    this.error.set(null);
    this.launching.set(true);
    this.announcement.set('El agente está revisando el borrador. Puede tardar hasta un par de minutos.');
    this.startTimer();

    this.launchSubscription = this.api
      .launch(postId, draft)
      .pipe(
        finalize(() => this.stopLaunch()),
        takeUntilDestroyed(this.destroyRef),
      )
      .subscribe({
        next: (run) => {
          this.stopLaunch();
          this.show(run);
          this.announcement.set(`Revisión lista. Estado: ${AGENT_STATUS_LABELS[run.status]}, ${suggestionCountLabel(run.suggestions.length)}.`);
          this.loadRuns(postId);
        },
        error: (error: unknown) => {
          this.stopLaunch();
          this.announcement.set('');
          if (isAgentDisabled(error)) {
            this.availability.set('disabled');
            return;
          }
          this.error.set(messageOf(error));
          // El límite de la API no crea ejecución; un corte de la conexión
          // pudo dejarla guardada: la lista lo dice.
          this.loadRuns(postId);
          afterNextRender(() => this.launchButton()?.nativeElement.focus(), { injector: this.injector });
        },
      });
  }

  protected select(item: AgentRunSummary): void {
    const postId = this.postId();
    if (postId === null || this.selected()?.id === item.id) {
      return;
    }

    this.runSubscription?.unsubscribe();
    this.selected.set(null);
    this.error.set(null);
    this.loadingRunId.set(item.id);
    this.announcement.set('Cargando la ejecución…');

    this.runSubscription = this.api
      .get(postId, item.id)
      .pipe(
        finalize(() => this.loadingRunId.set(null)),
        takeUntilDestroyed(this.destroyRef),
      )
      .subscribe({
        next: (run) => {
          this.loadingRunId.set(null);
          this.show(run);
          this.announcement.set(`Ejecución del ${formatRunDate(run.startedAt)} cargada.`);
        },
        error: (error: unknown) => {
          this.announcement.set('');
          if (isAgentDisabled(error)) {
            this.availability.set('disabled');
            return;
          }
          this.error.set(messageOf(error));
        },
      });
  }

  protected usage(item: AgentRunSummary): string {
    return usageLine(item.usage);
  }

  private show(run: AgentRun): void {
    this.selected.set(run);
    // La ejecución acaba de aparecer: el foco pasa a ella.
    afterNextRender(() => (this.runView()?.nativeElement.firstElementChild as HTMLElement | null)?.focus(), {
      injector: this.injector,
    });
  }

  private loadRuns(postId: string): void {
    this.listSubscription?.unsubscribe();
    this.listSubscription = this.api
      .list(postId)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (list) => {
          this.runs.set(list.items);
          this.availability.set('enabled');
        },
        error: (error: unknown) => {
          if (isAgentDisabled(error)) {
            this.availability.set('disabled');
            this.error.set(null);
            return;
          }
          // Si la lista falla después de una ejecución, el panel sigue
          // encendido: solo se queda con la lista anterior.
          if (this.availability() !== 'enabled') {
            this.availability.set('error');
            this.error.set(messageOf(error));
          }
        },
      });
  }

  private draft(): AgentDraft {
    const draft: AgentDraft = { title: this.title(), content: this.content() };
    if (this.excerpt().trim() !== '') {
      draft.excerpt = this.excerpt();
    }
    const tags = splitList(this.tags());
    if (tags.length > 0) {
      draft.tags = tags;
    }
    return draft;
  }

  private startTimer(): void {
    this.timer?.unsubscribe();
    const started = Date.now();
    this.elapsedMs.set(0);
    this.timer = interval(1000).subscribe(() => this.elapsedMs.set(Date.now() - started));
  }

  private stopLaunch(): void {
    this.launchSubscription?.unsubscribe();
    this.launchSubscription = undefined;
    this.timer?.unsubscribe();
    this.timer = undefined;
    this.launching.set(false);
  }
}

// Lo que el contrato rechazaría con 400, dicho antes de enviar.
function draftProblem(draft: AgentDraft): string | null {
  if (draft.content.trim() === '') {
    return 'Escribe algo de contenido antes de revisarlo con el agente.';
  }
  // maxLength de JSON Schema cuenta caracteres (code points), no unidades UTF-16.
  if (Array.from(draft.content).length > MAX_AGENT_CONTENT) {
    return 'El contenido es demasiado largo para el agente: el máximo es de 50 000 caracteres.';
  }
  return null;
}

/** Segundos enteros: 0 s, 42 s, 1 min 5 s. */
function elapsed(ms: number): string {
  const seconds = Math.floor(ms / 1000);
  return seconds < 60 ? `${seconds} s` : formatDuration(seconds * 1000);
}

function messageOf(error: unknown): string {
  return error instanceof ApiError ? error.message : ApiError.from(error, 'agent').message;
}
