import { ChangeDetectionStrategy, Component, computed, inject, InjectionToken } from '@angular/core';

import { ARCHITECTURE } from './architecture.generated';
import {
  ArchitectureComponent,
  ArchitectureConnection,
  ArchitectureDiagram,
  ComponentType,
  ConnectionLabel,
  ConnectionVariant,
} from './architecture.model';

/** Los datos del diagrama; los tests lo sustituyen por un diagrama chico. */
export const ARCHITECTURE_DIAGRAM = new InjectionToken<ArchitectureDiagram>('ARCHITECTURE_DIAGRAM', {
  providedIn: 'root',
  factory: () => ARCHITECTURE,
});

/** Nombres de los tipos, los mismos de la leyenda de archify en español. */
export const COMPONENT_TYPE_LABELS: Readonly<Record<ComponentType, string>> = {
  frontend: 'Frontend',
  backend: 'Backend',
  database: 'Base de datos',
  cloud: 'Nube',
  security: 'Seguridad',
  messagebus: 'Bus de mensajes',
  external: 'Externo',
};

export const CONNECTION_VARIANT_LABELS: Readonly<Record<ConnectionVariant, string>> = {
  default: 'Conexión',
  emphasis: 'Flujo principal',
  dashed: 'Secundaria',
  security: 'Con credenciales',
};

/** Escala mínima del diagrama respecto de su viewBox. */
export const MIN_SCALE = 0.85;

const VARIANTS: readonly ConnectionVariant[] = ['emphasis', 'default', 'dashed', 'security'];

/**
 * Diagrama de arquitectura (BLOG-233, #244). Los datos salen de
 * docs/architecture.architecture.json en el build (scripts/build-architecture.mjs).
 * El SVG se dibuja con plantillas: sin innerHTML ni scripts, así cumple la
 * CSP del admin (ADR-012). Debajo va la misma información en texto.
 */
@Component({
  selector: 'app-architecture-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrl: './architecture.page.css',
  host: { class: 'glass-card mx-auto flex w-full max-w-screen-2xl min-w-0 flex-col gap-6 p-4 sm:p-6' },
  template: `
    <header class="flex flex-col gap-1">
      <h1 class="text-2xl font-semibold">Arquitectura</h1>
      <p class="text-muted-foreground text-sm">
        Se genera en cada build del admin desde <code>docs/architecture.architecture.json</code>, la misma fuente que
        <code>make docs-architecture</code>. Debajo del diagrama están los mismos datos en texto.
      </p>
    </header>

    <section aria-labelledby="arq-diagrama-titulo" class="flex flex-col gap-3">
      <div class="flex flex-col gap-1">
        <h2 id="arq-diagrama-titulo" class="text-lg font-semibold">Diagrama</h2>
        <p class="text-muted-foreground text-sm">Si no cabe en la pantalla, se desplaza en horizontal.</p>
      </div>
      <!-- En pantallas angostas el diagrama se desplaza en horizontal; con
           tabindex se desplaza también con el teclado. -->
      <div
        class="arq-scroll focus-visible:ring-ring/50 overflow-x-auto rounded-lg outline-none focus-visible:ring-3"
        tabindex="0"
        role="region"
        aria-label="Diagrama, se desplaza en horizontal"
      >
        <svg
          xmlns="http://www.w3.org/2000/svg"
          class="arq-svg"
          role="img"
          aria-labelledby="arq-svg-title arq-svg-desc"
          [attr.viewBox]="viewBox()"
          [attr.width]="diagram.viewBox.width"
          [attr.height]="diagram.viewBox.height"
          [style.min-width.px]="minWidth()"
        >
          <title id="arq-svg-title">{{ diagram.title }}</title>
          <desc id="arq-svg-desc">
            {{ diagram.components.length }} componentes y {{ diagram.connections.length }} conexiones. La lista de
            componentes y de conexiones de abajo tiene la misma información.
          </desc>
          <defs>
            @for (variant of variants; track variant) {
              <marker
                [attr.id]="'arq-flecha-' + variant"
                viewBox="0 0 10 10"
                refX="9"
                refY="5"
                markerUnits="userSpaceOnUse"
                markerWidth="10"
                markerHeight="10"
                orient="auto-start-reverse"
              >
                <path d="M 0 0 L 10 5 L 0 10 z" class="arq-arrowhead" />
              </marker>
            }
          </defs>

          @for (boundary of diagram.boundaries; track boundary.label) {
            <g class="arq-boundary">
              <rect [attr.x]="boundary.x" [attr.y]="boundary.y" [attr.width]="boundary.width" [attr.height]="boundary.height" rx="14" />
              <text [attr.x]="boundary.x + 14" [attr.y]="boundary.y + 22">{{ boundary.label }}</text>
            </g>
          }

          @for (connection of diagram.connections; track connection.id) {
            <polyline
              [attr.class]="'arq-edge arq-edge-' + connection.variant"
              [attr.points]="polyline(connection)"
              [attr.marker-end]="'url(#arq-flecha-' + connection.variant + ')'"
            />
          }

          @for (component of diagram.components; track component.id) {
            <g [attr.class]="'arq-node arq-node-' + component.type">
              <rect class="arq-node-box" [attr.x]="component.x" [attr.y]="component.y" [attr.width]="component.width" [attr.height]="component.height" rx="10" />
              <rect class="arq-node-stripe" [attr.x]="component.x" [attr.y]="component.y + 10" width="4" [attr.height]="component.height - 20" rx="2" />
              @for (line of component.labelLines; track $index) {
                <text class="arq-node-label" [attr.x]="component.x + component.width / 2" [attr.y]="line.y">{{ line.text }}</text>
              }
              @for (line of component.sublabelLines; track $index) {
                <text class="arq-node-sublabel" [attr.x]="component.x + component.width / 2" [attr.y]="line.y">{{ line.text }}</text>
              }
            </g>
          }

          <!-- Las etiquetas van encima de cajas y flechas, sobre su propio fondo. -->
          @for (label of labels(); track $index) {
            <g class="arq-edge-label">
              <rect [attr.x]="label.x" [attr.y]="label.y" [attr.width]="label.width" [attr.height]="label.height" rx="4" />
              @for (line of label.lines; track $index) {
                <text [attr.x]="label.x + label.width / 2" [attr.y]="line.y">{{ line.text }}</text>
              }
            </g>
          }
        </svg>
      </div>

      <div class="flex flex-col gap-2 text-sm sm:flex-row sm:flex-wrap sm:gap-x-6" role="group" aria-label="Leyenda">
        <ul class="flex flex-wrap gap-x-4 gap-y-1" aria-label="Tipos de componente">
          @for (type of usedTypes(); track type) {
            <li class="flex items-center gap-2">
              <svg aria-hidden="true" focusable="false" width="12" height="12" viewBox="0 0 12 12" [attr.class]="'arq-node-' + type">
                <rect class="arq-node-stripe" width="12" height="12" rx="3" />
              </svg>
              {{ typeLabels[type] }}
            </li>
          }
        </ul>
        <ul class="flex flex-wrap gap-x-4 gap-y-1" aria-label="Tipos de conexión">
          @for (variant of usedVariants(); track variant) {
            <li class="flex items-center gap-2">
              <svg aria-hidden="true" focusable="false" width="28" height="10" viewBox="0 0 28 10">
                <line x1="0" y1="5" x2="28" y2="5" [attr.class]="'arq-edge arq-edge-' + variant" />
              </svg>
              {{ variantLabels[variant] }}
            </li>
          }
        </ul>
      </div>
    </section>

    <section aria-labelledby="arq-componentes-titulo" class="flex flex-col gap-3">
      <h2 id="arq-componentes-titulo" class="text-lg font-semibold">Componentes</h2>
      @for (group of groups(); track group.title) {
        <div class="flex flex-col gap-2">
          <h3 class="font-semibold">{{ group.title }}</h3>
          <ul class="grid gap-x-6 gap-y-1 text-sm sm:grid-cols-2" data-testid="arq-componentes">
            @for (component of group.components; track component.id) {
              <li>
                <span class="font-medium">{{ component.label }}</span
                >@if (component.sublabel) {<span>: {{ component.sublabel }}</span>}
                <span class="text-muted-foreground"> ({{ typeLabels[component.type] }})</span>
              </li>
            }
          </ul>
        </div>
      }
    </section>

    <section aria-labelledby="arq-conexiones-titulo" class="flex flex-col gap-3">
      <h2 id="arq-conexiones-titulo" class="text-lg font-semibold">Conexiones</h2>
      <ul class="flex flex-col gap-1 text-sm" data-testid="arq-conexiones">
        @for (connection of diagram.connections; track connection.id) {
          <li>
            <span class="font-medium">{{ connection.fromLabel }}</span>
            <span aria-hidden="true"> → </span><span class="sr-only"> hacia </span>
            <span class="font-medium">{{ connection.toLabel }}</span
            >@if (connection.label) {<span>: {{ connection.label }}</span>}
            @if (connection.variant !== 'default') {
              <span class="text-muted-foreground"> ({{ variantLabels[connection.variant] }})</span>
            }
          </li>
        }
      </ul>
    </section>

    @if (diagram.cards.length) {
      <section aria-labelledby="arq-notas-titulo" class="flex flex-col gap-3">
        <h2 id="arq-notas-titulo" class="text-lg font-semibold">Notas</h2>
        <div class="grid gap-4 md:grid-cols-3">
          @for (card of diagram.cards; track card.title) {
            <div class="flex flex-col gap-1">
              <h3 class="font-semibold">{{ card.title }}</h3>
              <ul class="list-disc ps-5 text-sm">
                @for (item of card.items; track $index) {
                  <li>{{ item }}</li>
                }
              </ul>
            </div>
          }
        </div>
      </section>
    }
  `,
})
export class ArchitecturePage {
  protected readonly diagram = inject(ARCHITECTURE_DIAGRAM);
  protected readonly variants = VARIANTS;
  protected readonly typeLabels = COMPONENT_TYPE_LABELS;
  protected readonly variantLabels = CONNECTION_VARIANT_LABELS;

  protected readonly viewBox = computed(() => {
    const { x, y, width, height } = this.diagram.viewBox;
    return `${x} ${y} ${width} ${height}`;
  });

  /**
   * Por debajo de este ancho el texto quedaría de menos de ~10 px: el
   * diagrama deja de encogerse y se desplaza en horizontal.
   */
  protected readonly minWidth = computed(() => Math.round(this.diagram.viewBox.width * MIN_SCALE));

  protected readonly usedTypes = computed(() => [...new Set(this.diagram.components.map((c) => c.type))]);
  protected readonly usedVariants = computed(() => {
    const used = new Set(this.diagram.connections.map((c) => c.variant));
    return VARIANTS.filter((variant) => used.has(variant));
  });

  /** Componentes por límite y, al final, los que no están en ninguno. */
  protected readonly groups = computed(() => {
    const placed = new Set<string>();
    const byId = new Map(this.diagram.components.map((c) => [c.id, c]));
    const groups: { title: string; components: ArchitectureComponent[] }[] = this.diagram.boundaries.map((boundary) => {
      boundary.wraps.forEach((id) => placed.add(id));
      return {
        title: boundary.label,
        components: boundary.wraps.map((id) => byId.get(id)).filter((c): c is ArchitectureComponent => !!c),
      };
    });
    const rest = this.diagram.components.filter((c) => !placed.has(c.id));
    if (rest.length) {
      groups.push({ title: groups.length ? 'Fuera de esos límites' : 'Todos', components: rest });
    }
    return groups;
  });

  protected readonly labels = computed(() =>
    this.diagram.connections.map((c) => c.labelBox).filter((label): label is ConnectionLabel => label !== null),
  );

  protected polyline(connection: ArchitectureConnection): string {
    return connection.points.map(([x, y]) => `${x},${y}`).join(' ');
  }
}
