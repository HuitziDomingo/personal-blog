import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  effect,
  ElementRef,
  inject,
  Injector,
  viewChild,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { NavigationStart, Router, RouterLink, RouterOutlet } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideMenu, lucideX } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmSheet, HlmSheetImports } from '@spartan-ng/helm/sheet';
import { filter } from 'rxjs';

import { injectMediaQuery } from '../browser/match-media';
import { BackgroundService } from '../theme/background.service';
import { AdminNav } from './admin-nav';
import { AppToaster } from '../feedback/app-toaster';
import { AppBackdrop } from './app-backdrop';

/** Ancho desde el que el menú es una barra lateral fija: `lg` de Tailwind (64rem). */
export const DESKTOP_QUERY = '(min-width: 64rem)';

/**
 * Layout de las pantallas con sesión: barra superior, menú y contenido. En
 * escritorio el menú es una barra lateral fija; en móvil y tablet, un
 * offcanvas (Sheet de Spartan) que se abre con el botón de la barra.
 *
 * El Sheet trae el overlay del CDK, así que el shell se carga por ruta y el
 * login no lo descarga.
 */
@Component({
  selector: 'app-admin-shell',
  imports: [RouterLink, RouterOutlet, NgIcon, HlmButtonImports, HlmSheetImports, AdminNav, AppBackdrop, AppToaster],
  providers: [provideIcons({ lucideMenu, lucideX })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'flex min-h-dvh flex-col' },
  template: `
    <app-backdrop [background]="backgrounds.selected()" [variant]="backgrounds.variant()" />

    <a
      href="#contenido"
      class="bg-background focus-visible:ring-ring/50 sr-only z-50 rounded-md px-3 py-2 text-sm font-medium focus:not-sr-only focus:fixed focus:start-2 focus:top-2 focus-visible:ring-3"
      (click)="skipToContent($event)"
      >Saltar al contenido</a
    >

    <header
      class="bg-background/80 supports-backdrop-filter:backdrop-blur-md sticky top-0 z-30 flex h-14 shrink-0 items-center gap-2 border-b px-4"
    >
      @if (!isDesktop()) {
        <hlm-sheet side="left">
          <button hlmSheetTrigger hlmBtn variant="ghost" size="icon" type="button" aria-label="Abrir menú">
            <ng-icon name="lucideMenu" aria-hidden="true" />
          </button>
          <hlm-sheet-content
            *hlmSheetPortal="let ctx"
            class="bg-background/80 supports-backdrop-filter:backdrop-blur-md overflow-y-auto p-4"
            [showCloseButton]="false"
          >
            <div class="flex items-center justify-between">
              <h2 hlmSheetTitle class="text-base font-semibold">Menú</h2>
              <button hlmSheetClose hlmBtn variant="ghost" size="icon-sm" type="button" aria-label="Cerrar menú">
                <ng-icon name="lucideX" aria-hidden="true" />
              </button>
            </div>
            <app-admin-nav />
          </hlm-sheet-content>
        </hlm-sheet>
      }
      <!-- Escudo de la marca (BLOG-164), decorativo: el link se nombra con su texto. Igual a apps/web/assets/img/escudo.svg (scripts/brand-shield.test.mjs). -->
      <a
        routerLink="/posts"
        class="focus-visible:ring-ring/50 flex items-center gap-2 rounded-md font-semibold whitespace-nowrap outline-none focus-visible:ring-3"
      >
        <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" aria-hidden="true" focusable="false" class="size-6 shrink-0">
          <path d="M8 4 H56 V30 C56 46 45 55 32 61 C19 55 8 46 8 30 Z" fill="#14233f" stroke="#e9b24c" stroke-width="2.5"/>
          <polygon fill="#e9b24c" points="32.0,12.0 35.9,18.6 42.8,15.2 42.6,22.8 50.2,23.7 45.9,30.0 51.8,34.8 44.7,37.8 47.1,45.1 39.6,43.8 37.6,51.2 32.0,46.0 26.4,51.2 24.4,43.8 16.9,45.1 19.3,37.8 12.2,34.8 18.1,30.0 13.8,23.7 21.4,22.8 21.2,15.2 28.1,18.6"/>
          <polygon fill="#f3d6a2" points="23,22 41,22 44,31 39,41 32,45 25,41 20,31"/>
          <polygon fill="#14233f" points="24,29.5 30,30.5 29.3,32.5 24.8,31.5"/>
          <polygon fill="#14233f" points="40,29.5 34,30.5 34.7,32.5 39.2,31.5"/>
          <polygon fill="#14233f" points="29,35 35,35 32,38.5" stroke="#14233f" stroke-width="1" stroke-linejoin="round"/>
          <path d="M32 38.5 V40.5 M32 40.5 L29.5 42.3 M32 40.5 L34.5 42.3" stroke="#14233f" stroke-width="1.3" stroke-linecap="round" fill="none"/>
          <polygon fill="#e9b24c" points="48.0,6.5 49.0,10.0 52.5,11.0 49.0,12.0 48.0,15.5 47.0,12.0 43.5,11.0 47.0,10.0"/>
        </svg>
        <span>huitzi.xyz <span class="font-normal">· Admin</span></span>
      </a>
    </header>

    <div class="flex min-h-0 flex-1">
      @if (isDesktop()) {
        <aside
          aria-label="Menú"
          class="bg-sidebar text-sidebar-foreground sticky top-14 h-[calc(100dvh-3.5rem)] w-64 shrink-0 overflow-y-auto border-e p-4"
        >
          <app-admin-nav />
        </aside>
      }
      <!-- El padding deja ver el fondo alrededor de la card de vidrio de cada pantalla. -->
      <main #main id="contenido" tabindex="-1" class="flex min-w-0 flex-1 flex-col p-3 outline-none sm:p-6">
        <router-outlet />
      </main>
      <!-- Avisos efímeros (BLOG-229): fuera de main, fijos abajo a la derecha. -->
      <app-toaster />
    </div>
  `,
})
export class AdminShell {
  protected readonly backgrounds = inject(BackgroundService);
  protected readonly isDesktop = injectMediaQuery(DESKTOP_QUERY);
  private readonly sheet = viewChild(HlmSheet);
  private readonly main = viewChild.required<ElementRef<HTMLElement>>('main');
  private readonly injector = inject(Injector);

  constructor() {
    // El offcanvas se cierra al empezar una navegación (un link del menú,
    // cerrar sesión): si el editor pregunta por cambios sin guardar, su
    // diálogo no queda debajo del menú.
    inject(Router)
      .events.pipe(
        filter((event) => event instanceof NavigationStart),
        takeUntilDestroyed(),
      )
      .subscribe(() => this.sheet()?.close());

    // Al pasar a escritorio el offcanvas desaparece con su botón, y el CDK no
    // tiene dónde devolver el foco: si se pierde, va al contenido.
    let wasDesktop = this.isDesktop();
    effect(() => {
      const desktop = this.isDesktop();
      if (desktop && !wasDesktop) {
        this.sheet()?.close();
        afterNextRender(() => this.rescueFocus(), { injector: this.injector });
      }
      wasDesktop = desktop;
    });
  }

  /** El salto mueve el foco al contenido sin cambiar la URL (el router usaría el fragmento). */
  protected skipToContent(event: Event): void {
    event.preventDefault();
    this.main().nativeElement.focus();
  }

  private rescueFocus(): void {
    const active = this.main().nativeElement.ownerDocument.activeElement;
    if (!active || active === active.ownerDocument.body) {
      this.main().nativeElement.focus();
    }
  }
}
