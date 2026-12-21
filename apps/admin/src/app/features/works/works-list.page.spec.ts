import { HttpErrorResponse } from '@angular/common/http';
import { provideRouter } from '@angular/router';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/angular';

import { WorksApi } from '../../core/api/works-api';
import { FakeNotifier, provideFakeNotifier } from '../../core/feedback/notifier';
import { ApiError } from '../../core/http/api-error';
import { FakeWorksApi, storedWork } from './fake-works-api';
import { moved, WorksListPage } from './works-list.page';

async function renderList(api: FakeWorksApi, notifier = new FakeNotifier()) {
  const result = await render(WorksListPage, {
    providers: [provideRouter([]), { provide: WorksApi, useValue: api }, provideFakeNotifier(notifier)],
  });
  await result.fixture.whenStable();
  return result;
}

function titles(): string[] {
  return screen.getAllByRole('row').slice(1).map((row) => within(row).getByRole('link').textContent?.trim() ?? '');
}

function threeWorks(): FakeWorksApi {
  const api = new FakeWorksApi();
  api.works = [
    storedWork({ id: 'a', es: { title: 'Alfa', heading: '', summary: '', content: '' }, order: 0 }),
    storedWork({ id: 'b', es: { title: 'Beta', heading: '', summary: '', content: '' }, order: 1, status: 'published' }),
    storedWork({ id: 'c', es: { title: 'Gamma', heading: '', summary: '', content: '' }, order: 2 }),
  ];
  return api;
}

describe('moved', () => {
  it('mueve un elemento sin tocar el original', () => {
    const items = ['a', 'b', 'c'];
    expect(moved(items, 2, 0)).toEqual(['c', 'a', 'b']);
    expect(items).toEqual(['a', 'b', 'c']);
  });
});

describe('WorksListPage (ADR-041, punto 9)', () => {
  it('lista los trabajos en orden, con su estado y enlace al editor', async () => {
    await renderList(threeWorks());

    expect(titles()).toEqual(['Alfa', 'Beta', 'Gamma']);
    expect(screen.getByRole('link', { name: 'Beta' }).getAttribute('href')).toBe('/works/b');
    expect(screen.getAllByText('Publicado')).toHaveLength(1);
    expect(screen.getByRole('link', { name: 'Nuevo trabajo' }).getAttribute('href')).toBe('/works/new');
  });

  it('el primero no sube y el último no baja', async () => {
    await renderList(threeWorks());

    expect((screen.getByRole('button', { name: 'Subir «Alfa»' }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: 'Bajar «Gamma»' }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: 'Bajar «Alfa»' }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('bajar guarda el orden completo, lo anuncia y deja el foco en el trabajo movido', async () => {
    const api = threeWorks();
    const { fixture } = await renderList(api);

    screen.getByRole('button', { name: 'Bajar «Alfa»' }).focus();
    await fireEvent.click(screen.getByRole('button', { name: 'Bajar «Alfa»' }));
    await fixture.whenStable();

    expect(api.reorders).toEqual([['b', 'a', 'c']]);
    expect(titles()).toEqual(['Beta', 'Alfa', 'Gamma']);
    expect(screen.getByRole('status').textContent).toBe('«Alfa» quedó en la posición 2 de 3.');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Bajar «Alfa»' })));
  });

  it('al llegar arriba, el foco pasa al botón de bajar', async () => {
    const api = threeWorks();
    const { fixture } = await renderList(api);

    await fireEvent.click(screen.getByRole('button', { name: 'Subir «Beta»' }));
    await fixture.whenStable();

    expect(titles()).toEqual(['Beta', 'Alfa', 'Gamma']);
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Bajar «Beta»' })));
  });

  it('si la API falla, vuelve al orden anterior y avisa', async () => {
    const api = threeWorks();
    const notifier = new FakeNotifier();
    const { fixture } = await renderList(api, notifier);
    api.nextError = ApiError.from(
      new HttpErrorResponse({
        status: 400,
        error: { type: 'about:blank', title: 'Bad Request', status: 400, detail: 'order must list every work exactly once' },
      }),
      'work',
    );

    await fireEvent.click(screen.getByRole('button', { name: 'Bajar «Alfa»' }));
    await fixture.whenStable();

    const message = 'La lista de trabajos cambió mientras la ordenabas. Recárgala e inténtalo de nuevo.';
    expect(titles()).toEqual(['Alfa', 'Beta', 'Gamma']);
    expect(notifier.messages('error')).toEqual([message]);
    expect(screen.getByRole('status').textContent).toBe(`No se guardó el orden: ${message}`);
  });

  it('sin trabajos muestra el estado vacío', async () => {
    await renderList(new FakeWorksApi());

    expect(screen.getByRole('heading', { name: 'Todavía no hay trabajos' })).toBeTruthy();
  });

  it('si la lista no carga, permite reintentar', async () => {
    const api = threeWorks();
    api.nextError = ApiError.from(new HttpErrorResponse({ status: 0 }), 'work');
    const { fixture } = await renderList(api);

    expect(screen.getByRole('alert').textContent).toContain('No se pudo conectar con el servidor.');
    await fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }));
    await fixture.whenStable();
    expect(titles()).toEqual(['Alfa', 'Beta', 'Gamma']);
  });
});
