import { ChangeDetectionStrategy, Component, input } from '@angular/core';

import { AgentDiscarded, AgentSuggestion } from '../../../core/api/api-types';

export const AGENT_SUGGESTION_LABELS: Record<AgentSuggestion['kind'], string> = {
  internal_link: 'Link interno',
  style_seo: 'Estilo y SEO',
  cover_idea: 'Idea de portada',
};

/**
 * Las sugerencias de una ejecución del agente, de solo lectura (BLOG-197).
 * Aplicarlas o descartarlas, cada una por separado, es BLOG-198. Todo su
 * texto viene del modelo y no es confiable: va siempre interpolado, nunca
 * como HTML.
 */
@Component({
  selector: 'app-agent-suggestions',
  styleUrl: './agent.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section aria-labelledby="agent-suggestions-title" class="flex flex-col gap-2" data-testid="agent-suggestions">
      <h4 id="agent-suggestions-title" class="font-medium">Sugerencias ({{ suggestions().length }})</h4>
      @if (suggestions().length === 0) {
        <p class="agent-muted">Esta ejecución no dejó sugerencias validadas.</p>
      } @else {
        <p class="agent-muted">Por ahora solo se leen: nada se aplica al borrador.</p>
        <ul class="flex flex-col gap-2">
          @for (suggestion of suggestions(); track $index) {
            <li class="agent-inset flex flex-col gap-1 rounded-lg border p-3" data-testid="agent-suggestion" [attr.data-kind]="suggestion.kind">
              <p class="font-medium">{{ labels[suggestion.kind] }}</p>
              <p>{{ suggestion.reason }}</p>
              <dl class="grid gap-x-3 gap-y-1 sm:grid-cols-[auto_1fr]">
                @switch (suggestion.kind) {
                  @case ('internal_link') {
                    <dt class="agent-muted">Post enlazado</dt>
                    <dd class="font-mono text-xs break-all">{{ suggestion.slug }}</dd>
                    <dt class="agent-muted">Texto del link</dt>
                    <dd>{{ suggestion.anchorText }}</dd>
                  }
                  @case ('style_seo') {
                    <dt class="agent-muted">Antes</dt>
                    <dd class="agent-code rounded px-2 py-1 whitespace-pre-wrap">{{ suggestion.before }}</dd>
                    <dt class="agent-muted">Después</dt>
                    <dd class="agent-code rounded px-2 py-1 whitespace-pre-wrap">{{ suggestion.after }}</dd>
                  }
                  @case ('cover_idea') {
                    <dt class="agent-muted">Tema</dt>
                    <dd>{{ suggestion.subject }}</dd>
                    <dt class="agent-muted">Texto alternativo</dt>
                    <dd>{{ suggestion.alt }}</dd>
                  }
                }
              </dl>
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
                <span class="agent-muted">· Motivo: {{ item.reason }}</span>
              </li>
            }
          </ul>
        </details>
      }
    </section>
  `,
})
export class AgentSuggestions {
  /** Las sugerencias que pasaron la validación (ADR-035, punto 3.5). */
  readonly suggestions = input.required<AgentSuggestion[]>();
  /** Las que el orquestador descartó, con el motivo. */
  readonly discarded = input<AgentDiscarded[]>([]);

  protected readonly labels = AGENT_SUGGESTION_LABELS;
}
