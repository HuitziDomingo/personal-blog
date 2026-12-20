import { HttpErrorResponse } from '@angular/common/http';
import { Component, signal } from '@angular/core';
import { fireEvent, render, screen } from '@testing-library/angular';
import { Observable, of, Subject, throwError } from 'rxjs';

import { Cover, CoverAcceptance, CoverPreview, CoverStatus, Post } from '../../core/api/api-types';
import { PostsApi } from '../../core/api/posts-api';
import { ApiError } from '../../core/http/api-error';
import { FakeNotifier, provideFakeNotifier } from '../../core/feedback/notifier';
import { CoverPanel } from './cover-panel';

const PREVIEW: CoverPreview = {
  image: 'aW1hZ2Vu',
  contentType: 'image/jpeg',
  width: 1024,
  height: 1024,
  subject: 'robots orchestrating tasks',
  alt: 'Robots que se reparten tareas.',
  token: '1764761400.abc',
  expiresAt: '2026-12-03T10:30:00Z',
};

const STORED: Cover = { url: 'https://storage.test/covers/p1/a.jpg', alt: 'Una portada guardada.', aiGenerated: true };

function apiError(status: number, detail?: string): ApiError {
  return ApiError.from(new HttpErrorResponse({ status, error: detail ? { status, detail } : null }), 'cover');
}

/** Doble de las rutas de portada de PostsApi (ADR-015): la vista previa responde cuando el test decide. */
class FakeCoversApi {
  status: Observable<CoverStatus> = of({ enabled: true });
  previews: string[] = [];
  preview$ = new Subject<CoverPreview>();
  accepted: { id: string; body: CoverAcceptance }[] = [];
  acceptError: ApiError | null = null;
  removed: string[] = [];

  coverStatus(): Observable<CoverStatus> {
    return this.status;
  }

  previewCover(id: string): Observable<CoverPreview> {
    this.previews.push(id);
    return this.preview$.asObservable();
  }

  acceptCover(id: string, body: CoverAcceptance): Observable<Post> {
    this.accepted.push({ id, body });
    if (this.acceptError) return throwError(() => this.acceptError);
    return of({
      id,
      authorId: 'a1',
      title: 'T',
      slug: 't',
      content: '# T',
      tags: [],
      status: 'draft',
      publishedAt: null,
      createdAt: PREVIEW.expiresAt,
      updatedAt: PREVIEW.expiresAt,
      cover: { url: 'https://storage.test/covers/p1/new.jpg', alt: body.alt, aiGenerated: true },
    });
  }

  removeCover(id: string): Observable<void> {
    this.removed.push(id);
    return of(undefined);
  }
}

/** Anfitrión que hace de editor: guarda la portada que emite el panel. */
@Component({
  imports: [CoverPanel],
  template: `<app-cover-panel
    [postId]="postId()"
    [cover]="cover()"
    [dirty]="dirty()"
    [disabled]="saving()"
    (coverChange)="changes.push($event); cover.set($event ?? undefined)"
  />`,
})
class Host {
  readonly postId = signal<string | null>('p1');
  readonly cover = signal<Cover | undefined>(undefined);
  readonly dirty = signal(false);
  readonly saving = signal(false);
  readonly changes: (Cover | null)[] = [];
}

// Los avisos de la prueba en curso (BLOG-229).
let notifier = new FakeNotifier();

async function renderPanel(api = new FakeCoversApi(), setup: (host: Host) => void = () => undefined) {
  notifier = new FakeNotifier();
  const result = await render(Host, { providers: [{ provide: PostsApi, useValue: api }, provideFakeNotifier(notifier)] });
  const host = result.fixture.componentInstance;
  setup(host);
  result.fixture.detectChanges();
  await result.fixture.whenStable();

  return { ...result, api, host };
}

async function generate(api: FakeCoversApi, fixture: { detectChanges(): void; whenStable(): Promise<unknown> }) {
  await fireEvent.click(screen.getByRole('button', { name: /Generar/ }));
  api.preview$.next(PREVIEW);
  fixture.detectChanges();
  await fixture.whenStable();
}

const notice = () => screen.getByTestId('cover-notice').textContent ?? '';
const announcement = () => screen.getByTestId('cover-announcement').textContent ?? '';
const altInput = () => screen.getByLabelText('Texto alternativo') as HTMLInputElement;

describe('CoverPanel', () => {
  describe('según IMAGES_ENABLED', () => {
    it('apagadas: no ofrece generar, pero muestra la portada guardada y deja quitarla', async () => {
      const api = new FakeCoversApi();
      api.status = of({ enabled: false });
      await renderPanel(api, (host) => host.cover.set(STORED));

      expect(notice()).toContain('IMAGES_ENABLED=false');
      expect(screen.queryByRole('button', { name: /Generar/ })).toBeNull();
      expect(screen.getByAltText('Una portada guardada.').getAttribute('src')).toBe(STORED.url);
      expect(screen.getByText('Imagen generada con IA')).toBeTruthy();
      expect(screen.getByRole('button', { name: 'Quitar portada' })).toBeTruthy();
    });

    it('si no se pudo saber el estado, no ofrece generar', async () => {
      const api = new FakeCoversApi();
      api.status = throwError(() => apiError(0));
      await renderPanel(api);

      expect(notice()).toContain('No se pudo saber');
      expect(screen.queryByRole('button', { name: /Generar/ })).toBeNull();
    });

    it('un post sin guardar no puede generar: la portada sale del post guardado', async () => {
      await renderPanel(new FakeCoversApi(), (host) => host.postId.set(null));

      expect(notice()).toBe('Guarda el post para poder generar su portada.');
      expect(screen.queryByRole('button', { name: /Generar/ })).toBeNull();
    });

    it('encendidas: ofrece generar y avisa si hay cambios sin guardar', async () => {
      await renderPanel(new FakeCoversApi(), (host) => host.dirty.set(true));

      expect(screen.getByRole('button', { name: 'Generar portada' })).toBeTruthy();
      expect(screen.getByTestId('cover-dirty').textContent).toContain('a partir del post guardado');
    });
  });

  it('genera la vista previa sin guardarla, con el tema y el alt sugerido editable', async () => {
    const { api, fixture, host } = await renderPanel();

    await fireEvent.click(screen.getByRole('button', { name: 'Generar portada' }));
    expect(api.previews).toEqual(['p1']);
    expect(screen.getByText(/Puede tardar hasta un minuto/)).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Generar portada' }) as HTMLButtonElement).disabled).toBe(true);

    api.preview$.next(PREVIEW);
    fixture.detectChanges();
    await fixture.whenStable();

    const image = screen.getByTestId('cover-preview-image');
    expect(image.getAttribute('src')).toBe('data:image/jpeg;base64,aW1hZ2Vu');
    expect(image.getAttribute('alt')).toBe(PREVIEW.alt);
    expect(image.classList).toContain('aspect-video');
    expect(screen.getByText(PREVIEW.subject)).toBeTruthy();
    expect(altInput().value).toBe(PREVIEW.alt);
    expect(screen.getByText(/1024 × 1024 px/)).toBeTruthy();
    expect(announcement()).toContain('Vista previa lista');
    expect(screen.getByRole('button', { name: 'Generar otra' })).toBeTruthy();
    expect(api.accepted).toEqual([]);
    expect(host.changes).toEqual([]);

    await fireEvent.click(screen.getByRole('button', { name: 'Ver completa' }));
    expect(screen.getByTestId('cover-preview-image').classList).not.toContain('aspect-video');
  });

  it('acepta con el alt editado, sin espacios de sobra, y la asigna al post', async () => {
    const { api, fixture, host } = await renderPanel();
    await generate(api, fixture);

    await fireEvent.input(altInput(), { target: { value: '  Dos robots y un tablero.  ' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Aceptar portada' }));

    expect(api.accepted).toEqual([
      { id: 'p1', body: { image: PREVIEW.image, token: PREVIEW.token, alt: 'Dos robots y un tablero.' } },
    ]);
    expect(host.changes).toEqual([{ url: 'https://storage.test/covers/p1/new.jpg', alt: 'Dos robots y un tablero.', aiGenerated: true }]);
    expect(screen.queryByTestId('cover-preview')).toBeNull();
    expect(screen.getByAltText('Dos robots y un tablero.')).toBeTruthy();
    expect(notifier.messages('success')).toEqual(['Portada guardada y asignada al post.']);
    expect(announcement()).toBe('');
    expect(screen.getByRole('button', { name: 'Generar una nueva portada' })).toBeTruthy();
  });

  it.each([
    ['vacío', '   ', 'Escribe el texto alternativo.'],
    ['con caracteres que la API rechaza', 'Robots <b>', 'Usa solo letras, números, espacios y puntuación básica'],
  ])('no envía un alt %s', async (_, alt, message) => {
    const { api, fixture } = await renderPanel();
    await generate(api, fixture);

    await fireEvent.input(altInput(), { target: { value: alt } });
    await fireEvent.click(screen.getByRole('button', { name: 'Aceptar portada' }));

    expect(api.accepted).toEqual([]);
    expect(screen.getByText(new RegExp(message.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')))).toBeTruthy();
  });

  it('descartar no llama a la API y no deja nada guardado', async () => {
    const { api, fixture, host } = await renderPanel();
    await generate(api, fixture);

    await fireEvent.click(screen.getByRole('button', { name: 'Descartar' }));

    expect(screen.queryByTestId('cover-preview')).toBeNull();
    expect(api.accepted).toEqual([]);
    expect(host.changes).toEqual([]);
    expect(announcement()).toBe('Vista previa descartada: no se guardó nada.');
  });

  it('muestra el error de la vista previa y deja reintentar', async () => {
    const { api, fixture } = await renderPanel();

    await fireEvent.click(screen.getByRole('button', { name: 'Generar portada' }));
    api.preview$.error(apiError(503, 'image generation quota exhausted, try again tomorrow'));
    fixture.detectChanges();
    await fixture.whenStable();

    expect(screen.getByRole('alert').textContent).toContain('Se agotó la cuota diaria');
    expect((screen.getByRole('button', { name: 'Generar portada' }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('si aceptar falla, la vista previa sigue ahí con el error', async () => {
    const { api, fixture, host } = await renderPanel();
    await generate(api, fixture);
    api.acceptError = apiError(400, 'invalid or expired cover preview');

    await fireEvent.click(screen.getByRole('button', { name: 'Aceptar portada' }));

    // El aviso lo anuncia; el recuadro queda escrito, sin role=alert.
    expect(notifier.messages('error')[0]).toContain('La vista previa venció');
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByTestId('cover-error').textContent).toContain('La vista previa venció');
    expect(screen.getByTestId('cover-preview')).toBeTruthy();
    expect(host.changes).toEqual([]);
  });

  it('quita la portada solo tras confirmar', async () => {
    const { api, host } = await renderPanel(new FakeCoversApi(), (h) => h.cover.set(STORED));

    await fireEvent.click(screen.getByRole('button', { name: 'Quitar portada' }));
    expect(api.removed).toEqual([]);
    await fireEvent.click(screen.getByRole('button', { name: 'Quitar' }));

    expect(api.removed).toEqual(['p1']);
    expect(host.changes).toEqual([null]);
    expect(screen.queryByTestId('cover-current')).toBeNull();
    expect(announcement()).toBe('Portada quitada.');
  });

  it('mientras el editor guarda no se puede generar ni aceptar', async () => {
    const { api, fixture, host } = await renderPanel();
    await generate(api, fixture);

    host.saving.set(true);
    fixture.detectChanges();

    expect((screen.getByRole('button', { name: 'Aceptar portada' }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: 'Generar otra' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('al cambiar de post descarta la vista previa del anterior', async () => {
    const { api, fixture, host } = await renderPanel();
    await generate(api, fixture);

    host.postId.set('p2');
    fixture.detectChanges();
    await fixture.whenStable();

    expect(screen.queryByTestId('cover-preview')).toBeNull();
  });
});
