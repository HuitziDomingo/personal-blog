import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

import { diffSummary, TextDiff } from './text-diff';

/**
 * Muestra un diff por palabras (BLOG-185): el resumen («N cambios»), la
 * leyenda y el texto con lo quitado tachado (<del>) y lo agregado subrayado
 * (<ins>), con etiquetas para el lector de pantalla. Lo usan «Mejorar
 * redacción» del asistente y las sugerencias del agente (BLOG-198). Todo el
 * texto va interpolado, nunca como HTML.
 */
@Component({
  selector: 'app-text-diff-view',
  styleUrl: './text-diff-view.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'flex flex-col gap-2' },
  template: `
    @let current = diff();
    <p [id]="summaryId()" class="font-medium" [attr.data-testid]="testId() + '-summary'">{{ summary() }}</p>
    @if (current.changes > 0) {
      <!-- Leyenda para quien ve la pantalla; el lector de pantalla oye las etiquetas de cada cambio. -->
      <p class="diff-muted flex flex-wrap gap-3 text-xs" aria-hidden="true">
        <span><ins class="diff-added">agregado</ins> subrayado</span>
        <span><del class="diff-removed">quitado</del> tachado</span>
      </p>
      <div class="text-sm break-words whitespace-pre-wrap" [attr.data-testid]="testId()" [attr.aria-describedby]="summaryId()">
        @for (segment of current.segments; track $index) {
          @if (segment.code) {
            @switch (segment.op) {
              @case ('insert') {
                <ins class="diff-code diff-code-added"><span class="diff-code-label">+ Bloque de código agregado</span><pre>{{ segment.text }}</pre></ins>
              }
              @case ('delete') {
                <del class="diff-code diff-code-removed"><span class="diff-code-label">− Bloque de código quitado</span><pre>{{ segment.text }}</pre></del>
              }
              @default {
                <pre class="diff-code">{{ segment.text }}</pre>
              }
            }
          } @else {
            @switch (segment.op) {
              @case ('insert') {
                <ins class="diff-added"><span class="sr-only">[agregado: </span>{{ segment.text }}@if (isBlank(segment.text)) {<span class="diff-blank" aria-hidden="true">{{ blankGlyph(segment.text) }}</span><span class="sr-only">{{ blankLabel(segment.text) }}</span>}<span class="sr-only">]</span></ins>
              }
              @case ('delete') {
                <del class="diff-removed"><span class="sr-only">[quitado: </span>{{ segment.text }}@if (isBlank(segment.text)) {<span class="diff-blank" aria-hidden="true">{{ blankGlyph(segment.text) }}</span><span class="sr-only">{{ blankLabel(segment.text) }}</span>}<span class="sr-only">]</span></del>
              }
              @default {
                <span>{{ segment.text }}</span>
              }
            }
          }
        }
      </div>
    }
  `,
})
export class TextDiffView {
  readonly diff = input.required<TextDiff>();
  /** Id del resumen: el texto del diff lo referencia con aria-describedby. */
  readonly summaryId = input.required<string>();
  /** data-testid del texto; el del resumen lleva `-summary`. */
  readonly testId = input('diff');
  /** Lo que dice el resumen si no hay cambios. */
  readonly equalLabel = input('Sin cambios.');

  protected readonly summary = computed(() => diffSummary(this.diff(), this.equalLabel()));

  protected isBlank(text: string): boolean {
    return text.trim() === '';
  }

  /** Un cambio que solo es espacio no se vería: lleva una marca visible. */
  protected blankGlyph(text: string): string {
    return text.includes('\n') ? '↵' : '·';
  }

  protected blankLabel(text: string): string {
    return text.includes('\n') ? 'salto de línea' : 'espacio';
  }
}
