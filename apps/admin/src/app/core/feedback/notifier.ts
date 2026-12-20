import { DOCUMENT, inject, Injectable, Provider } from '@angular/core';
import { toast } from '@spartan-ng/brain/sonner';

/** Lo que tarda un aviso en cerrarse solo; se pausa con el puntero o el foco encima. */
export const TOAST_DURATION_MS = 4000;

export type ToastId = string | number;

/**
 * Avisos efímeros del admin (BLOG-229): el resultado de guardar un post,
 * aplicar una sugerencia, aceptar una portada o subir una imagen. Los pinta el
 * `<hlm-toaster>` del shell, dentro de una región `aria-live="polite"`: el
 * lector de pantalla los anuncia sin mover el foco.
 *
 * Es una clase inyectable, y no la función `toast` suelta, para que los tests
 * usen `FakeNotifier` (ADR-015) y comprueben qué se avisó.
 */
@Injectable({ providedIn: 'root', useFactory: () => new SonnerNotifier() })
export abstract class Notifier {
  abstract success(message: string): ToastId;
  abstract error(message: string): ToastId;
  /** Aviso sin cierre automático; se reemplaza con `success`/`error` del mismo id o con `dismiss`. */
  abstract loading(message: string): ToastId;
  abstract dismiss(id: ToastId): void;
}

export class SonnerNotifier extends Notifier {
  private readonly document = inject(DOCUMENT);
  /** Lo último que tuvo el foco fuera de los avisos, para devolvérselo al cerrar uno. */
  private lastFocused: HTMLElement | null = null;

  /**
   * Sin la X de Sonner (su aria-label va en inglés): un botón «Cerrar» con
   * texto. Al cerrarlo con el teclado, el aviso desaparecería con el foco
   * dentro y el foco caería en <body>: antes de que se vaya, vuelve a donde
   * estaba antes de entrar en los avisos.
   */
  private readonly close = {
    label: 'Cerrar',
    onClick: () => {
      const active = this.document.activeElement;
      if (active?.closest('[data-sonner-toaster]') && this.lastFocused?.isConnected) {
        this.lastFocused.focus();
      }
    },
  };

  constructor() {
    super();
    this.document.addEventListener('focusin', (event) => {
      const target = event.target;
      if (target instanceof HTMLElement && !target.closest('[data-sonner-toaster]')) {
        this.lastFocused = target;
      }
    });
  }

  success(message: string): ToastId {
    return toast.success(message, { duration: TOAST_DURATION_MS, cancel: this.close });
  }

  error(message: string): ToastId {
    return toast.error(message, { duration: TOAST_DURATION_MS, cancel: this.close });
  }

  loading(message: string): ToastId {
    return toast.loading(message);
  }

  dismiss(id: ToastId): void {
    toast.dismiss(id);
  }
}

export interface Notice {
  readonly kind: 'success' | 'error' | 'loading';
  readonly message: string;
  readonly id: ToastId;
}

/** Doble para los tests (ADR-015): guarda los avisos en vez de pintarlos. */
export class FakeNotifier extends Notifier {
  readonly notices: Notice[] = [];
  readonly dismissed: ToastId[] = [];
  private next = 0;

  success(message: string): ToastId {
    return this.push('success', message);
  }

  error(message: string): ToastId {
    return this.push('error', message);
  }

  loading(message: string): ToastId {
    return this.push('loading', message);
  }

  dismiss(id: ToastId): void {
    this.dismissed.push(id);
  }

  messages(kind: Notice['kind']): string[] {
    return this.notices.filter((notice) => notice.kind === kind).map((notice) => notice.message);
  }

  private push(kind: Notice['kind'], message: string): ToastId {
    const id = ++this.next;
    this.notices.push({ kind, message, id });
    return id;
  }
}

export function provideFakeNotifier(fake = new FakeNotifier()): Provider {
  return { provide: Notifier, useValue: fake };
}
