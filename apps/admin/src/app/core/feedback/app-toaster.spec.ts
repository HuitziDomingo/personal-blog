import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { toast } from '@spartan-ng/brain/sonner';
import { render, screen, waitFor } from '@testing-library/angular';

import { AppToaster } from './app-toaster';
import { Notifier, SonnerNotifier, TOAST_DURATION_MS } from './notifier';

@Component({
  imports: [AppToaster],
  template: `<button type="button">Guardar</button><app-toaster />`,
})
class Host {}

async function renderToaster() {
  const result = await render(Host);
  return { ...result, notifier: TestBed.inject(Notifier) };
}

describe('AppToaster y Notifier (BLOG-229)', () => {
  afterEach(() => {
    toast.dismiss();
    vi.useRealTimers();
  });

  it('Notifier usa Sonner en la app', () => {
    expect(TestBed.inject(Notifier)).toBeInstanceOf(SonnerNotifier);
  });

  it('la región viva existe antes del primer aviso y es polite', async () => {
    const { container } = await renderToaster();

    const region = container.querySelector('section[aria-live]');
    expect(region?.getAttribute('aria-live')).toBe('polite');
    expect(region?.textContent?.trim()).toBe('');
  });

  it('anuncia el aviso sin mover el foco y se puede cerrar a mano', async () => {
    const { container, notifier, fixture } = await renderToaster();
    const save = screen.getByRole('button', { name: 'Guardar' });
    save.focus();

    notifier.success('Cambios guardados.');
    fixture.detectChanges();

    const region = container.querySelector('section[aria-live="polite"]')!;
    await waitFor(() => expect(region.textContent).toContain('Cambios guardados.'));
    expect(document.activeElement).toBe(save);
    expect(region.querySelector('[data-sonner-toast]')?.classList).toContain('admin-toast');

    // Clic nativo: fireEvent de Testing Library espera a whenStable, y eso
    // depende de los timers de Sonner (en CI se pasó de 5 s). Basta con ver
    // que Sonner marca el aviso como quitado; desmontarlo es su animación.
    screen.getByRole('button', { name: 'Cerrar' }).click();
    fixture.detectChanges();
    await waitFor(() => expect(region.querySelector('[data-sonner-toast]')?.getAttribute('data-removed')).toBe('true'));
  });

  it('los errores salen con su tipo', async () => {
    const { container, notifier, fixture } = await renderToaster();

    notifier.error('La imagen pesa más de 2 MB.');
    fixture.detectChanges();

    await waitFor(() => expect(container.querySelector('[data-sonner-toast]')?.getAttribute('data-type')).toBe('error'));
  });

  it(`se cierra solo a los ${TOAST_DURATION_MS / 1000} s`, async () => {
    vi.useFakeTimers();
    const { container, notifier, fixture } = await renderToaster();

    notifier.success('Portada guardada y asignada al post.');
    fixture.detectChanges();
    await vi.advanceTimersByTimeAsync(100);
    fixture.detectChanges();
    expect(container.textContent).toContain('Portada guardada');

    await vi.advanceTimersByTimeAsync(TOAST_DURATION_MS + 1000);
    fixture.detectChanges();
    expect(container.textContent).not.toContain('Portada guardada');
  });
});
