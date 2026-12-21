import { afterNextRender, ChangeDetectionStrategy, Component, DestroyRef, inject, Injector, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideArrowDown,
  lucideArrowUp,
  lucideBriefcase,
  lucideCircleAlert,
  lucideLoaderCircle,
  lucidePlus,
  lucideRotateCw,
} from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmEmptyImports } from '@spartan-ng/helm/empty';
import { HlmTableImports } from '@spartan-ng/helm/table';

import { Work } from '../../core/api/api-types';
import { WorksApi } from '../../core/api/works-api';
import { Notifier } from '../../core/feedback/notifier';
import { ApiError } from '../../core/http/api-error';
import { formatDateTime } from '../posts/post-display';
import { WORK_STATUS_LABELS } from './work-display';

type ListState = { kind: 'loading' } | { kind: 'ready' } | { kind: 'error'; message: string };

/** Mueve el elemento `from` a la posición `to`, sin tocar el arreglo original. */
export function moved<T>(items: readonly T[], from: number, to: number): T[] {
  const copy = [...items];
  const [item] = copy.splice(from, 1);
  copy.splice(to, 0, item);
  return copy;
}

/**
 * Lista de trabajos del admin (ADR-041, punto 9), en el orden de la web. Se
 * ordena con los botones subir y bajar de cada fila, accesibles con teclado:
 * cada movimiento guarda el orden completo en la API y se anuncia en una región
 * viva. Si la API falla, la lista vuelve al orden anterior.
 */
@Component({
  selector: 'app-works-list-page',
  imports: [RouterLink, NgIcon, HlmBadgeImports, HlmButtonImports, HlmEmptyImports, HlmTableImports],
  providers: [
    provideIcons({
      lucideArrowDown,
      lucideArrowUp,
      lucideBriefcase,
      lucideCircleAlert,
      lucideLoaderCircle,
      lucidePlus,
      lucideRotateCw,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'glass-card mx-auto flex w-full max-w-5xl flex-1 flex-col gap-6 p-4 sm:p-6' },
  template: `
    <header class="flex flex-wrap items-center justify-between gap-4">
      <h1 class="text-2xl font-semibold">Trabajos</h1>
      <a hlmBtn routerLink="/works/new"><ng-icon name="lucidePlus" aria-hidden="true" />Nuevo trabajo</a>
    </header>

    <!-- Siempre en el DOM: una región que aparece con su texto no se anuncia de forma fiable. -->
    <p role="status" class="text-sm" data-testid="order-status">{{ notice() }}</p>

    @switch (state().kind) {
      @case ('loading') {
        <p class="text-muted-foreground flex items-center gap-2 text-sm"><ng-icon name="lucideLoaderCircle" class="animate-spin motion-reduce:animate-none" aria-hidden="true" />Cargando trabajos…</p>
      }
      @case ('error') {
        <div role="alert" class="border-destructive/40 bg-destructive/5 flex flex-wrap items-center gap-3 rounded-lg border p-3">
          <ng-icon name="lucideCircleAlert" class="text-destructive" aria-hidden="true" />
          <p class="min-w-0 flex-1 text-sm">{{ errorMessage() }}</p>
          <button hlmBtn variant="outline" size="sm" type="button" (click)="load()">
            <ng-icon name="lucideRotateCw" aria-hidden="true" />Reintentar
          </button>
        </div>
      }
      @case ('ready') {
        @if (works().length > 0) {
          <p class="text-muted-foreground text-sm">La web los muestra en este orden. Muévelos con las flechas de cada fila.</p>
          <div hlmTableContainer>
            <table hlmTable>
              <caption class="sr-only">Trabajos, en el orden de la web</caption>
              <thead hlmTHead>
                <tr hlmTr>
                  <th hlmTh scope="col" class="w-12">#</th>
                  <th hlmTh scope="col">Título</th>
                  <th hlmTh scope="col">Estado</th>
                  <th hlmTh scope="col" class="max-md:hidden">Última edición</th>
                  <th hlmTh scope="col"><span class="sr-only">Orden</span></th>
                </tr>
              </thead>
              <tbody hlmTBody>
                @for (work of works(); track work.id; let i = $index, first = $first, last = $last) {
                  <tr hlmTr>
                    <td hlmTd class="text-muted-foreground tabular-nums">{{ i + 1 }}</td>
                    <td hlmTd class="max-w-36 truncate font-medium sm:max-w-xs" [attr.title]="work.es.title">
                      <a
                        class="focus-visible:ring-ring/50 rounded-sm outline-none hover:underline focus-visible:ring-3"
                        [routerLink]="['/works', work.id]"
                        >{{ work.es.title }}</a
                      >
                    </td>
                    <td hlmTd>
                      <span hlmBadge [variant]="work.status === 'published' ? 'default' : 'secondary'">{{ statusLabels[work.status] }}</span>
                    </td>
                    <td hlmTd class="text-muted-foreground max-md:hidden">{{ formatDateTime(work.updatedAt) }}</td>
                    <td hlmTd>
                      <div class="flex justify-end gap-1">
                        <button
                          hlmBtn
                          variant="ghost"
                          size="icon-sm"
                          type="button"
                          [id]="'up-' + work.id"
                          [disabled]="first || saving()"
                          (click)="move(i, i - 1)"
                        >
                          <ng-icon name="lucideArrowUp" aria-hidden="true" /><span class="sr-only">Subir «{{ work.es.title }}»</span>
                        </button>
                        <button
                          hlmBtn
                          variant="ghost"
                          size="icon-sm"
                          type="button"
                          [id]="'down-' + work.id"
                          [disabled]="last || saving()"
                          (click)="move(i, i + 1)"
                        >
                          <ng-icon name="lucideArrowDown" aria-hidden="true" /><span class="sr-only">Bajar «{{ work.es.title }}»</span>
                        </button>
                      </div>
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
        } @else {
          <div hlmEmpty>
            <div hlmEmptyHeader>
              <div hlmEmptyMedia variant="icon"><ng-icon name="lucideBriefcase" aria-hidden="true" /></div>
              <h2 hlmEmptyTitle>Todavía no hay trabajos</h2>
              <p hlmEmptyDescription>Crea el primero; la web lo mostrará cuando lo publiques.</p>
            </div>
          </div>
        }
      }
    }
  `,
})
export class WorksListPage {
  private readonly api = inject(WorksApi);
  private readonly notifier = inject(Notifier);
  private readonly destroyRef = inject(DestroyRef);
  private readonly injector = inject(Injector);

  protected readonly statusLabels = WORK_STATUS_LABELS;
  protected readonly formatDateTime = formatDateTime;
  protected readonly state = signal<ListState>({ kind: 'loading' });
  protected readonly works = signal<Work[]>([]);
  protected readonly saving = signal(false);
  protected readonly notice = signal('');
  protected readonly errorMessage = () => {
    const state = this.state();
    return state.kind === 'error' ? state.message : '';
  };

  constructor() {
    this.load();
  }

  protected load(): void {
    this.state.set({ kind: 'loading' });
    this.api
      .list()
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (list) => {
          this.works.set(list.items);
          this.state.set({ kind: 'ready' });
        },
        error: (error: unknown) => this.state.set({ kind: 'error', message: messageOf(error) }),
      });
  }

  protected move(from: number, to: number): void {
    const before = this.works();
    if (this.saving() || to < 0 || to >= before.length) {
      return;
    }
    const work = before[from];
    const after = moved(before, from, to);
    // Se mueve en pantalla al instante; si la API falla, vuelve atrás.
    this.works.set(after);
    this.saving.set(true);
    this.notice.set('');

    this.api
      .reorder(after.map((item) => item.id))
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (list) => {
          this.saving.set(false);
          this.works.set(list.items);
          this.notice.set(`«${work.es.title}» quedó en la posición ${String(to + 1)} de ${String(list.items.length)}.`);
          this.keepFocus(work.id, to > from ? 'down' : 'up', to, list.items.length);
        },
        error: (error: unknown) => {
          this.saving.set(false);
          this.works.set(before);
          const message = messageOf(error);
          this.notice.set(`No se guardó el orden: ${message}`);
          this.notifier.error(message);
          this.keepFocus(work.id, to > from ? 'down' : 'up', from, before.length);
        },
      });
  }

  /**
   * El foco sigue al trabajo movido, en el botón que se pulsó. Mientras se
   * guarda los botones se deshabilitan y el foco se pierde, así que se pone
   * después del render. Si el trabajo llegó a un extremo, ese botón queda
   * deshabilitado: el foco va al otro botón de la fila.
   */
  private keepFocus(id: string, direction: 'up' | 'down', index: number, total: number): void {
    const atEdge = direction === 'up' ? index === 0 : index === total - 1;
    const target = atEdge ? (direction === 'up' ? 'down' : 'up') : direction;
    afterNextRender(() => document.getElementById(`${target}-${id}`)?.focus(), { injector: this.injector });
  }
}

function messageOf(error: unknown): string {
  return error instanceof ApiError ? error.message : ApiError.from(error, 'work').message;
}
