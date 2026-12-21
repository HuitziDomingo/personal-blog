import { HttpErrorResponse } from '@angular/common/http';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { fireEvent, render, screen } from '@testing-library/angular';
import { Observable, of } from 'rxjs';

import { InlineImage } from '../../core/api/api-types';
import { ImagesApi } from '../../core/api/images-api';
import { WorksApi } from '../../core/api/works-api';
import { FakeNotifier, provideFakeNotifier } from '../../core/feedback/notifier';
import { ApiError } from '../../core/http/api-error';
import { MarkdownEditor } from '../../shared/markdown-editor/markdown-editor';
import { FakeMarkdownEditor } from '../../shared/markdown-editor/markdown-editor-fake';
import { FakeWorksApi, storedWork } from './fake-works-api';
import { PERSONAL_DATA_NOTICE, WorkEditorPage } from './work-editor.page';

class FakeImagesApi {
  uploaded: Blob[] = [];
  upload(file: Blob): Observable<InlineImage> {
    this.uploaded.push(file);
    return of({ url: 'https://storage.test/images/abc.png', contentType: 'image/png', width: 10, height: 10, size: 100 });
  }
}

let notifier = new FakeNotifier();
beforeEach(() => {
  notifier = new FakeNotifier();
  TestBed.overrideComponent(WorkEditorPage, {
    remove: { imports: [MarkdownEditor] },
    add: { imports: [FakeMarkdownEditor] },
  });
});

async function renderEditor(api: FakeWorksApi, id: string, images = new FakeImagesApi()) {
  const result = await render(WorkEditorPage, {
    inputs: { id },
    providers: [
      provideRouter([]),
      { provide: WorksApi, useValue: api },
      { provide: ImagesApi, useValue: images },
      provideFakeNotifier(notifier),
    ],
  });
  const navigate = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
  await result.fixture.whenStable();
  return { ...result, navigate, page: result.fixture.componentInstance };
}

async function type(label: string, value: string) {
  await fireEvent.input(screen.getByLabelText(label), { target: { value } });
}

async function fillLocale(language: 'Español' | 'Inglés', title: string) {
  await fireEvent.click(screen.getByRole('tab', { name: language }));
  await type(`Título (${language})`, title);
  await type(`Resumen (${language})`, `Resumen ${title}`);
  await type(`Descripción (${language})`, `# ${title}`);
}

describe('WorkEditorPage (ADR-041, punto 9)', () => {
  it('nuevo: formulario vacío, dos pestañas y el aviso de datos personales', async () => {
    await renderEditor(new FakeWorksApi(), 'new');

    expect(screen.getByRole('heading', { name: 'Nuevo trabajo' })).toBeTruthy();
    const tabs = screen.getAllByRole('tab');
    expect(tabs.map((tab) => tab.textContent?.trim())).toEqual(['Español', 'Inglés']);
    expect(tabs[0].getAttribute('aria-selected')).toBe('true');
    expect(screen.getByTestId('personal-data-notice').textContent).toContain(PERSONAL_DATA_NOTICE);
    expect(screen.getByRole('button', { name: 'Guardar borrador' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Publicar' })).toBeTruthy();
  });

  it('las flechas cambian de pestaña y solo se ve su panel', async () => {
    await renderEditor(new FakeWorksApi(), 'new');

    const spanish = screen.getByRole('tab', { name: 'Español' });
    spanish.focus();
    await fireEvent.keyDown(spanish, { key: 'ArrowRight' });

    const english = screen.getByRole('tab', { name: 'Inglés' });
    expect(english.getAttribute('aria-selected')).toBe('true');
    expect(document.activeElement).toBe(english);
    expect((document.getElementById('panel-es') as HTMLElement).hidden).toBe(true);
    expect((document.getElementById('panel-en') as HTMLElement).hidden).toBe(false);
  });

  it('guarda un borrador con solo el slug y el título en español, y va a su URL', async () => {
    const api = new FakeWorksApi();
    const { navigate } = await renderEditor(api, 'new');

    await type('Slug', 'santo-sazon');
    await type('Título (Español)', ' Santo Sazón ');
    await type('Stack', 'Go, Angular');
    await fireEvent.click(screen.getByRole('button', { name: 'Guardar borrador' }));

    expect(api.created).toHaveLength(1);
    expect(api.created[0]).toMatchObject({
      slug: 'santo-sazon',
      status: 'draft',
      stack: ['Go', 'Angular'],
      es: { title: 'Santo Sazón' },
    });
    expect(navigate).toHaveBeenCalledWith(['/works', 'w-new'], { replaceUrl: true });
    expect(notifier.messages('success')).toEqual(['Borrador guardado.']);
  });

  it('no publica sin los dos idiomas: dice qué falta y lleva a la pestaña', async () => {
    const api = new FakeWorksApi();
    await renderEditor(api, 'new');

    await type('Slug', 'santo-sazon');
    await fillLocale('Español', 'Santo Sazón');
    await fireEvent.click(screen.getByRole('button', { name: 'Publicar' }));

    expect(api.created).toEqual([]);
    const message = 'Para publicar falta: título (inglés), resumen (inglés), descripción (inglés).';
    expect(notifier.messages('error')).toEqual([message]);
    expect(screen.getByTestId('save-error').textContent).toBe(message);
    expect(screen.getByRole('tab', { name: /Inglés/ }).getAttribute('aria-selected')).toBe('true');
    expect(screen.getByRole('tab', { name: /Inglés/ }).textContent).toContain('(con errores)');
  });

  it('publica con los dos idiomas completos', async () => {
    const api = new FakeWorksApi();
    await renderEditor(api, 'new');

    await type('Slug', 'santo-sazon');
    await fillLocale('Español', 'Santo Sazón');
    await fillLocale('Inglés', 'Santo Sazon');
    await fireEvent.click(screen.getByRole('button', { name: 'Publicar' }));

    expect(api.created[0]).toMatchObject({
      status: 'published',
      es: { title: 'Santo Sazón', summary: 'Resumen Santo Sazón', content: '# Santo Sazón' },
      en: { title: 'Santo Sazon', summary: 'Resumen Santo Sazon', content: '# Santo Sazon' },
    });
    expect(notifier.messages('success')).toEqual(['Trabajo publicado.']);
  });

  it('un enlace mailto: no se envía', async () => {
    const api = new FakeWorksApi();
    await renderEditor(api, 'new');

    await type('Slug', 'santo-sazon');
    await type('Título (Español)', 'Santo Sazón');
    await fireEvent.click(screen.getByRole('button', { name: 'Añadir enlace' }));
    await type('Texto del enlace 1', 'Correo');
    await type('URL del enlace 1', 'mailto:yo@example.com');
    await fireEvent.click(screen.getByRole('button', { name: 'Guardar borrador' }));

    expect(api.created).toEqual([]);
    expect(screen.getByText('Escribe una URL completa que empiece con https://.')).toBeTruthy();
  });

  it('sube la portada y exige su alt en español para guardar', async () => {
    const api = new FakeWorksApi();
    const images = new FakeImagesApi();
    await renderEditor(api, 'new', images);

    await type('Slug', 'santo-sazon');
    await type('Título (Español)', 'Santo Sazón');
    const file = new File(['png'], 'portada.png', { type: 'image/png' });
    await fireEvent.change(screen.getByTestId('cover-file'), { target: { files: [file] } });

    expect(images.uploaded).toEqual([file]);
    await fireEvent.click(screen.getByRole('button', { name: 'Guardar borrador' }));
    expect(api.created).toEqual([]);
    expect(screen.getByText('Describe la imagen en español.')).toBeTruthy();

    await type('Texto alternativo (español)', 'La página de inicio');
    await fireEvent.click(screen.getByRole('button', { name: 'Guardar borrador' }));
    expect(api.created[0].cover).toEqual({ url: 'https://storage.test/images/abc.png', alt: { es: 'La página de inicio' } });
  });

  it('rechaza una portada que no es JPEG ni PNG sin subirla', async () => {
    const images = new FakeImagesApi();
    await renderEditor(new FakeWorksApi(), 'new', images);

    const file = new File(['gif'], 'a.gif', { type: 'image/gif' });
    await fireEvent.change(screen.getByTestId('cover-file'), { target: { files: [file] } });

    expect(images.uploaded).toEqual([]);
    expect(notifier.messages('error')).toEqual(['La portada debe ser un JPEG o un PNG.']);
  });

  it('un trabajo publicado: slug bloqueado y acciones de guardar y despublicar', async () => {
    const api = new FakeWorksApi();
    const complete = { title: 'T', heading: '', summary: 'R', content: 'C' };
    api.works = [storedWork({ status: 'published', publishedAt: '2026-12-01T00:00:00.000Z', es: complete, en: complete })];
    await renderEditor(api, 'w1');

    expect(screen.getByRole('heading', { name: 'Editar trabajo' })).toBeTruthy();
    expect(screen.getByLabelText('Slug').hasAttribute('readonly')).toBe(true);
    expect(screen.getByText('No se puede cambiar: el trabajo ya se publicó y cambiarlo rompería su URL.')).toBeTruthy();

    await fireEvent.click(screen.getByRole('button', { name: 'Despublicar' }));
    expect(api.updated[0].body.status).toBe('draft');
    expect(notifier.messages('success')).toEqual(['Trabajo despublicado: ahora es un borrador.']);
  });

  it('un 409 de slug marca el campo con el mensaje', async () => {
    const api = new FakeWorksApi();
    await renderEditor(api, 'new');
    api.nextError = ApiError.from(
      new HttpErrorResponse({ status: 409, error: { type: 'about:blank', title: 'Conflict', status: 409, detail: 'slug already exists' } }),
      'work',
    );

    await type('Slug', 'santo-sazon');
    await type('Título (Español)', 'Santo Sazón');
    await fireEvent.click(screen.getByRole('button', { name: 'Guardar borrador' }));

    expect(screen.getByText('Ese slug ya está en uso. Elige otro.')).toBeTruthy();
    expect(document.activeElement?.id).toBe('slug');
  });

  it('avisa de los cambios sin guardar', async () => {
    const { page } = await renderEditor(new FakeWorksApi(), 'new');
    expect(page.hasUnsavedChanges()).toBe(false);

    await type('Cliente o empresa', 'Acme');
    expect(page.hasUnsavedChanges()).toBe(true);
  });

  it('si el trabajo no existe, lo dice y ofrece volver', async () => {
    await renderEditor(new FakeWorksApi(), 'w404');

    expect(screen.getByRole('alert').textContent).toContain('El trabajo no existe o ya no está disponible.');
    expect(screen.getByRole('link', { name: 'Volver a la lista' })).toBeTruthy();
  });
});
