import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  Injector,
  input,
  output,
  signal,
} from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';

import { AgentDiscarded, AgentSuggestion } from '../../../core/api/api-types';
import { Notifier } from '../../../core/feedback/notifier';
import { diffText, TextDiff } from '../text-diff';
import { TextDiffView } from '../text-diff-view';
import { AgentTone, agentMessage } from './agent-display';
import { AGENT_FIELD_LABELS, AgentCoverIdea, AgentEdit, AgentFields, planSuggestion, postPath } from './agent-apply';

export const AGENT_SUGGESTION_LABELS: Record<AgentSuggestion['kind'], string> = {
  internal_link: 'Link interno',
  style_seo: 'Estilo y SEO',
  cover_idea: 'Idea de portada',
};

type Status = 'applied' | 'discarded';

/** Lo que pasó con una sugerencia: aplicada o descartada, o por qué no se aplicó. */
interface Decision {
  status?: Status;
  message: string;
  /** El diff de lo que se aplicó, tal como se vio al aplicarlo. */
  diff?: TextDiff;
}

interface SuggestionView {
  key: string;
  suggestion: AgentSuggestion;
  /** Lo que Aplicar cambiaría; null si no hay diff que mostrar. */
  diff: TextDiff | null;
  /** Dónde cae el cambio, en palabras («en el título»). */
  where: string | null;
}

const EMPTY_FIELDS: AgentFields = { title: '', excerpt: '', content: '' };

/**
 * Las sugerencias de una ejecución del agente (BLOG-198). Cada una se aplica o
 * se descarta por separado, viendo antes el diff (BLOG-185). Aplicar solo
 * cambia el formulario del editor (emite `applyEdit`), nunca llama a la API:
 * nada se guarda ni se publica hasta que León guarde (ADR-035, punto 7). La
 * idea de portada no genera la imagen: la lleva al panel de portadas.
 * Todo su texto viene del modelo y no es confiable: va siempre interpolado,
 * nunca como HTML.
 */
@Component({
  selector: 'app-agent-suggestions',
  imports: [HlmButtonImports, TextDiffView],
  styleUrl: './agent.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section aria-labelledby="agent-suggestions-title" class="flex flex-col gap-2" data-testid="agent-suggestions">
      <h4 id="agent-suggestions-title" class="font-medium">Sugerencias ({{ suggestions().length }})</h4>
      @if (suggestions().length === 0) {
        <p class="agent-muted">Esta ejecución no dejó sugerencias validadas.</p>
      } @else {
        <p class="agent-muted">
          Aplicar solo cambia el formulario: nada se guarda ni se publica hasta que guardes. La idea de portada se lleva al panel de
          portadas, sin generar la imagen.
        </p>
        <!-- Región viva propia, con textos cortos. -->
        <p aria-live="polite" aria-atomic="true" class="agent-muted empty:sr-only" data-testid="agent-suggestions-announcement">{{ announcement() }}</p>
        <ul class="flex flex-col gap-2">
          @for (view of views(); track view.key; let i = $index) {
            @let suggestion = view.suggestion;
            @let decision = decisions()[view.key];
            <li
              class="agent-inset flex flex-col gap-2 rounded-lg border p-3"
              data-testid="agent-suggestion"
              [attr.data-kind]="suggestion.kind"
              [attr.data-status]="decision?.status ?? 'pending'"
            >
              <div class="flex flex-wrap items-center gap-2">
                <p [id]="key(i, 'title')" class="font-medium">{{ labels[suggestion.kind] }}</p>
                @if (decision?.status; as status) {
                  <span class="agent-tone rounded border px-1.5 text-xs" [attr.data-tone]="statusTones[status]" data-testid="agent-suggestion-status">{{
                    statusLabels[suggestion.kind][status]
                  }}</span>
                }
              </div>
              <p><span class="agent-muted">Motivo: </span>{{ suggestion.reason }}</p>

              @switch (suggestion.kind) {
                @case ('internal_link') {
                  <p>
                    <span class="agent-muted">Enlaza </span>«{{ suggestion.anchorText }}»<span class="agent-muted"> a </span
                    ><code class="agent-code rounded px-1 text-xs break-all">{{ path(suggestion.slug ?? '') }}</code>
                  </p>
                }
                @case ('style_seo') {
                  @if (view.where; as where) {
                    <p class="agent-muted">Cambia {{ where }}.</p>
                  }
                }
                @case ('cover_idea') {
                  <dl class="grid gap-x-3 gap-y-1 sm:grid-cols-[auto_1fr]">
                    <dt class="agent-muted">Tema</dt>
                    <dd>{{ suggestion.subject }}</dd>
                    <dt class="agent-muted">Texto alternativo</dt>
                    <dd>{{ suggestion.alt }}</dd>
                  </dl>
                }
              }

              @if (decision?.diff ?? (decision?.status ? null : view.diff); as diff) {
                <div class="agent-diff rounded-lg border p-2">
                  <app-text-diff-view
                    [diff]="diff"
                    [summaryId]="key(i, 'diff')"
                    testId="agent-suggestion-diff"
                    equalLabel="Sin cambios: el texto ya es el sugerido."
                  />
                </div>
              }

              @if (decision?.message; as message) {
                <p
                  [id]="key(i, 'message')"
                  tabindex="-1"
                  class="outline-none"
                  [class]="decision?.status ? '' : 'agent-tone rounded border px-2 py-1'"
                  [attr.data-tone]="decision?.status ? null : 'review'"
                  data-testid="agent-suggestion-message"
                >
                  {{ message }}
                </p>
              }

              @if (!decision?.status) {
                <div class="flex flex-wrap gap-2">
                  <button hlmBtn size="sm" type="button" [attr.aria-describedby]="key(i, 'title')" [disabled]="disabled()" (click)="apply(view, i)">
                    {{ suggestion.kind === 'cover_idea' ? 'Llevar al panel de portadas' : 'Aplicar' }}
                  </button>
                  <button
                    hlmBtn
                    variant="ghost"
                    size="sm"
                    type="button"
                    [attr.aria-describedby]="key(i, 'title')"
                    [disabled]="disabled()"
                    (click)="discard(view, i)"
                  >
                    Descartar
                  </button>
                </div>
              }
            </li>
          }
        </ul>
      }

      @if (discarded().length > 0) {
        <details class="agent-inset rounded-lg border p-3" data-testid="agent-discarded">
          <summary class="cursor-pointer font-medium">Descartadas por la validación ({{ discarded().length }})</summary>
          <ul class="mt-2 flex list-disc flex-col gap-1 ps-5">
            @for (item of discarded(); track $index) {
              <li>
                <span class="font-medium">{{ labels[item.suggestion.kind] }}:</span> {{ item.suggestion.reason }}
                @let why = message(item.reason);
                <span class="agent-muted">· Motivo: {{ why.text }}</span>
                @if (why.original) {
                  <span class="agent-muted block text-xs" data-testid="agent-discarded-original"
                    >Mensaje original: <span lang="en">{{ why.original }}</span></span
                  >
                }
              </li>
            }
          </ul>
        </details>
      }
    </section>
  `,
})
export class AgentSuggestions {
  private readonly injector = inject(Injector);
  private readonly notifier = inject(Notifier);

  /** La ejecución: las decisiones se recuerdan por ejecución mientras el panel esté abierto. */
  readonly runId = input('');
  /** Las sugerencias que pasaron la validación (ADR-035, punto 3.5). */
  readonly suggestions = input.required<AgentSuggestion[]>();
  /** Las que el orquestador descartó, con el motivo. */
  readonly discarded = input<AgentDiscarded[]>([]);
  /** El formulario del editor tal como está ahora. */
  readonly fields = input<AgentFields>(EMPTY_FIELDS);
  /** Mientras el editor guarda. */
  readonly disabled = input(false);

  /** Cambiar un campo del formulario. Nunca guarda. */
  readonly applyEdit = output<AgentEdit>();
  /** Llevar una idea al panel de portadas, sin generar la imagen. */
  readonly coverIdea = output<AgentCoverIdea>();

  protected readonly labels = AGENT_SUGGESTION_LABELS;
  protected readonly path = postPath;
  protected readonly message = agentMessage;
  protected readonly statusTones: Record<Status, AgentTone> = { applied: 'approve', discarded: 'neutral' };
  protected readonly statusLabels: Record<AgentSuggestion['kind'], Record<Status, string>> = {
    internal_link: { applied: 'Aplicada', discarded: 'Descartada' },
    style_seo: { applied: 'Aplicada', discarded: 'Descartada' },
    cover_idea: { applied: 'En el panel de portadas', discarded: 'Descartada' },
  };

  /** Por ejecución e índice: al volver a una ejecución de la lista, se ve lo que ya se decidió. */
  protected readonly decisions = signal<Record<string, Decision | undefined>>({});
  protected readonly announcement = signal('');

  /**
   * El diff del link se calcula contra el formulario de ahora: si León edita
   * después de lanzar el agente, dice lo que Aplicar cambiaría de verdad. El
   * del ajuste de estilo es el cambio que propone el agente.
   */
  protected readonly views = computed<SuggestionView[]>(() => {
    const fields = this.fields();
    const runId = this.runId();
    return this.suggestions().map((suggestion, index) => {
      const key = `${runId}:${index}`;
      const plan = planSuggestion(suggestion, fields);
      switch (suggestion.kind) {
        case 'style_seo':
          return {
            key,
            suggestion,
            diff: diffText(suggestion.before ?? '', suggestion.after ?? ''),
            where: plan?.ok ? AGENT_FIELD_LABELS[plan.edit.field] : null,
          };
        case 'internal_link':
          return { key, suggestion, diff: plan?.ok ? diffText(plan.before, plan.after) : null, where: null };
        default:
          return { key, suggestion, diff: null, where: null };
      }
    });
  });

  protected key(index: number, part: string): string {
    return `agent-suggestion-${this.runId() || 'run'}-${index}-${part}`;
  }

  protected apply(view: SuggestionView, index: number): void {
    if (this.disabled() || this.decisions()[view.key]?.status) {
      return;
    }
    const suggestion = view.suggestion;

    if (suggestion.kind === 'cover_idea') {
      this.decide(view.key, { status: 'applied', message: 'Abierta en el panel de portadas: genera la imagen desde ahí si te convence.' });
      // El toast (BLOG-229) ya es una región viva: la del panel no lo repite.
      this.announcement.set('');
      this.notifier.success('Idea de portada llevada al panel de portadas.');
      // El foco lo toma el panel de portadas.
      this.coverIdea.emit({ subject: suggestion.subject ?? '', alt: suggestion.alt ?? '' });
      return;
    }

    // Se vuelve a calcular al hacer clic, contra el formulario de este momento.
    const plan = planSuggestion(suggestion, this.fields());
    if (plan === null) {
      return;
    }
    if (!plan.ok) {
      this.decide(view.key, { message: plan.reason });
      this.announcement.set(`No se aplicó. ${plan.reason}`);
      this.focus(index);
      return;
    }

    this.applyEdit.emit(plan.edit);
    const where = AGENT_FIELD_LABELS[plan.edit.field];
    this.decide(view.key, {
      status: 'applied',
      message: `Aplicada en ${where}. Todavía no se guardó: guarda el post para conservarla.`,
      diff: diffText(plan.before, plan.after),
    });
    this.announcement.set('');
    this.notifier.success(`Sugerencia aplicada en ${where}, sin guardar.`);
    this.focus(index);
  }

  protected discard(view: SuggestionView, index: number): void {
    if (this.disabled() || this.decisions()[view.key]?.status) {
      return;
    }
    this.decide(view.key, { status: 'discarded', message: 'Descartada: no cambió nada.' });
    this.announcement.set('Sugerencia descartada.');
    this.focus(index);
  }

  private decide(key: string, decision: Decision): void {
    this.decisions.update((current) => ({ ...current, [key]: decision }));
  }

  /** Los botones desaparecen: el foco pasa al mensaje de la sugerencia. */
  private focus(index: number): void {
    const id = this.key(index, 'message');
    afterNextRender(() => document.getElementById(id)?.focus(), { injector: this.injector });
  }
}
