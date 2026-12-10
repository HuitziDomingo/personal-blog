import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';

import { AgentRun, AgentStep } from '../../../core/api/api-types';
import {
  AGENT_STATUS_LABELS,
  formatCount,
  formatDuration,
  formatRunDate,
  runOutcome,
  stepFlags,
  stepTitle,
  summarizeArgs,
  usageRows,
} from './agent-display';
import { AgentCoverIdea, AgentEdit, AgentFields } from './agent-apply';
import { AgentSuggestions } from './agent-suggestions';

/**
 * Una ejecución del agente: por qué terminó, el resumen del modelo, el
 * consumo frente al presupuesto, la traza como línea de tiempo y las
 * sugerencias (ADR-035, punto 8). El resumen, las decisiones, los argumentos
 * y los resultados son texto no confiable: van interpolados, nunca como HTML.
 */
@Component({
  selector: 'app-agent-run-view',
  imports: [AgentSuggestions],
  styleUrl: './agent.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @let current = run();
    <article
      tabindex="-1"
      aria-labelledby="agent-run-title"
      class="agent-inset flex flex-col gap-4 rounded-lg border p-3 text-sm outline-none"
      data-testid="agent-run"
      [attr.data-status]="current.status"
    >
      <header class="flex flex-col gap-1">
        <h3 id="agent-run-title" class="font-medium">Ejecución del {{ startedAt() }}</h3>
        <p class="agent-muted">Modelo {{ current.model }} · {{ statusLabels[current.status] }}</p>
      </header>

      @let result = outcome();
      <div class="agent-tone flex flex-col gap-1 rounded-lg border p-3" [attr.data-tone]="result.tone" data-testid="agent-outcome">
        <p class="font-medium">{{ result.title }}</p>
        <p>{{ result.detail }}</p>
      </div>

      @if (current.summary) {
        <section aria-labelledby="agent-summary-title" class="flex flex-col gap-1">
          <h4 id="agent-summary-title" class="font-medium">Resumen del agente</h4>
          <p class="whitespace-pre-wrap" data-testid="agent-summary">{{ current.summary }}</p>
        </section>
      }

      <section aria-labelledby="agent-usage-title" class="flex flex-col gap-2">
        <h4 id="agent-usage-title" class="font-medium">Consumo frente al presupuesto</h4>
        <dl class="grid gap-2 sm:grid-cols-2" data-testid="agent-usage">
          @for (row of usage(); track row.label) {
            <div class="flex flex-col gap-1">
              <dt class="agent-muted">{{ row.label }}</dt>
              <dd class="flex flex-col gap-1">
                <span>{{ row.text }}</span>
                <span class="agent-bar block h-1.5 overflow-hidden rounded-full" aria-hidden="true">
                  <span class="agent-bar-fill block h-full rounded-full" [style.width.%]="row.percent"></span>
                </span>
              </dd>
            </div>
          }
        </dl>
      </section>

      <section aria-labelledby="agent-trace-title" class="flex flex-col gap-2">
        <h4 id="agent-trace-title" class="font-medium">Traza ({{ stepsLabel() }})</h4>
        @if (current.steps.length === 0) {
          <p class="agent-muted">La ejecución no llegó a dar ningún paso.</p>
        } @else {
          <ol class="agent-timeline ms-2 flex flex-col gap-3 ps-4" data-testid="agent-trace">
            @for (step of current.steps; track step.number) {
              <li class="relative flex flex-col gap-1" data-testid="agent-step" [attr.data-kind]="step.kind">
                <span
                  class="agent-timeline-dot absolute top-1 -left-[1.4rem] size-3 rounded-full"
                  [attr.data-kind]="step.kind"
                  aria-hidden="true"
                ></span>
                <p class="flex flex-wrap items-baseline gap-x-2">
                  <span class="font-medium">{{ step.number }}. {{ title(step) }}</span>
                  <span class="agent-muted">{{ duration(step.durationMs) }}</span>
                </p>
                @if (step.kind === 'model') {
                  @if (step.decision) {
                    <p><span class="agent-muted">Justificación: </span><span class="whitespace-pre-wrap">{{ step.decision }}</span></p>
                  }
                  <p class="agent-muted">{{ modelDetail(step) }}</p>
                } @else {
                  <p>
                    <span class="agent-muted">Argumentos: </span><code class="agent-code rounded px-1 text-xs break-all">{{ args(step.args) }}</code>
                  </p>
                  @if (step.result) {
                    <p><span class="agent-muted">Resultado: </span>{{ step.result }}</p>
                  }
                  @if (step.resultBytes !== undefined) {
                    <p class="agent-muted">{{ count(step.resultBytes) }} bytes</p>
                  }
                  @if (step.inputTokens !== undefined || step.outputTokens !== undefined) {
                    <!-- Solo las herramientas que llaman a Gemini por dentro (la idea de portada). -->
                    <p class="agent-muted" data-testid="agent-step-tool-tokens">
                      Gemini dentro de la herramienta: {{ tokens(step) }}
                    </p>
                  }
                }
                @for (flag of flags(step); track flag.label) {
                  <p class="agent-tone rounded border px-2 py-1" [attr.data-tone]="flag.tone" data-testid="agent-step-flag">
                    <span class="font-medium">{{ flag.label }}</span>@if (flag.detail) {<span>: {{ flag.detail }}</span>}
                    @if (flag.original) {
                      <!-- El mensaje de la API, en inglés: el detalle técnico. -->
                      <span class="block text-xs" data-testid="agent-step-flag-original"
                        >Mensaje original: <span lang="en">{{ flag.original }}</span></span
                      >
                    }
                  </p>
                }
              </li>
            }
          </ol>
        }
      </section>

      <app-agent-suggestions
        [runId]="current.id"
        [suggestions]="current.suggestions"
        [discarded]="current.discarded"
        [fields]="fields()"
        [disabled]="disabled()"
        (applyEdit)="applyEdit.emit($event)"
        (coverIdea)="coverIdea.emit($event)"
      />
    </article>
  `,
})
export class AgentRunView {
  readonly run = input.required<AgentRun>();
  /** El formulario del editor tal como está ahora, para aplicar sugerencias. */
  readonly fields = input<AgentFields>({ title: '', excerpt: '', content: '' });
  readonly disabled = input(false);

  readonly applyEdit = output<AgentEdit>();
  readonly coverIdea = output<AgentCoverIdea>();

  protected readonly statusLabels = AGENT_STATUS_LABELS;
  protected readonly outcome = computed(() => runOutcome(this.run(), this.run().suggestions.length));
  protected readonly usage = computed(() => usageRows(this.run().usage, this.run().budget));
  protected readonly startedAt = computed(() => formatRunDate(this.run().startedAt));
  protected readonly stepsLabel = computed(() => {
    const steps = this.run().steps.length;
    return steps === 1 ? '1 paso' : `${steps} pasos`;
  });

  protected readonly title = stepTitle;
  protected readonly flags = stepFlags;
  protected readonly args = summarizeArgs;
  protected readonly duration = formatDuration;
  protected readonly count = formatCount;

  protected modelDetail(step: AgentStep): string {
    const parts = [step.model ?? this.run().model];
    if (step.functionCalls !== undefined) {
      parts.push(step.functionCalls === 1 ? 'pidió 1 herramienta' : `pidió ${step.functionCalls} herramientas`);
    }
    if (step.inputTokens !== undefined || step.outputTokens !== undefined) {
      parts.push(this.tokens(step));
    }
    return parts.join(' · ');
  }

  protected tokens(step: AgentStep): string {
    return `${formatCount(step.inputTokens ?? 0)} tokens de entrada, ${formatCount(step.outputTokens ?? 0)} de salida`;
  }
}
