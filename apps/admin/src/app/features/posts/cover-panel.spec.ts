import { HttpErrorResponse } from '@angular/common/http';
import { Component, signal } from '@angular/core';
import { fireEvent, render, screen } from '@testing-library/angular';
import { Observable, of, Subject, throwError } from 'rxjs';

import { Cover, CoverAcceptance, CoverPreview, CoverStatus, InlineImage, Post, UploadedCoverAssignment } from '../../core/api/api-types';
import { ImagesApi } from '../../core/api/images-api';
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

  assigned: { id: string; body: UploadedCoverAssignment }[] = [];
  assignError: ApiError | null = null;

  setUploadedCover(id: string, body: UploadedCoverAssignment): Observable<Post> {
    this.assigned.push({ id, body });
    if (this.assignError) return throwError(() => this.assignError);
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
      cover: { url: body.url, alt: body.alt, aiGenerated: body.aiGenerated },
    });
  }
}

const UPLOADED: InlineImage = {
  url: 'https://storage.test/images/0123456789abcdef01234567.png',
  contentType: 'image/png',
  width: 1200,
  height: 675,
  size: 4096,
};

/** Doble de ImagesApi (ADR-015): registra lo que sube y responde UPLOADED. */
class FakeImagesApi {
  uploads: Blob[] = [];
  response: InlineImage = UPLOADED;

  upload(file: Blob): Observable<InlineImage> {
    this.uploads.push(file);
    return of(this.response);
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

let images = new FakeImagesApi();

async function renderPanel(api = new FakeCoversApi(), setup: (host: Host) => void = () => undefined) {
  notifier = new FakeNotifier();
  images = new FakeImagesApi();
  const result = await render(Host, {
    providers: [{ provide: PostsApi, useValue: api }, { provide: ImagesApi, useValue: images }, provideFakeNotifier(notifier)],
  });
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

      expect(notice()).toBe('Guarda el post para poder subir o generar su portada.');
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

  describe('portada subida (ADR-042)', () => {
    const png = (bytes = 10) => new File([new Uint8Array(bytes)], 'faro.png', { type: 'image/png' });

    async function choose(fixture: { detectChanges(): void; whenStable(): Promise<unknown> }, file: File) {
      fireEvent.change(screen.getByTestId('cover-file'), { target: { files: [file] } });
      // upload() espera la lectura de las dimensiones antes de subir.
      await new Promise((resolve) => setTimeout(resolve));
      fixture.detectChanges();
      await fixture.whenStable();
    }

    const uploadedAltInput = () => screen.getByLabelText('Texto alternativo') as HTMLInputElement;
    const aiCheckbox = () => screen.getByTestId('cover-uploaded-ai') as HTMLInputElement;

    afterEach(() => vi.unstubAllGlobals());

    it('sin post guardado no ofrece subir', async () => {
      await renderPanel(new FakeCoversApi(), (host) => host.postId.set(null));

      expect(screen.queryByTestId('cover-file')).toBeNull();
    });

    it('con IMAGES_ENABLED=false se puede subir una portada propia', async () => {
      const api = new FakeCoversApi();
      api.status = of({ enabled: false });
      await renderPanel(api);

      expect(screen.queryByRole('button', { name: /Generar/ })).toBeNull();
      expect(screen.getByTestId('cover-file')).toBeTruthy();
      expect(notice()).toContain('Puedes subir una portada propia');
    });

    it('sube, muestra la vista previa con la casilla desmarcada y asigna sin la leyenda', async () => {
      const { fixture, api, host } = await renderPanel();

      await choose(fixture, png());

      expect(images.uploads).toHaveLength(1);
      expect((screen.getByTestId('cover-uploaded-image') as HTMLImageElement).src).toBe(UPLOADED.url);
      expect(aiCheckbox().checked).toBe(false);
      expect(announcement()).toContain('Imagen subida');

      fireEvent.input(uploadedAltInput(), { target: { value: '  Un faro al amanecer  ' } });
      await fireEvent.click(screen.getByRole('button', { name: 'Usar como portada' }));
      fixture.detectChanges();

      expect(api.assigned).toEqual([{ id: 'p1', body: { url: UPLOADED.url, alt: 'Un faro al amanecer', aiGenerated: false } }]);
      expect(host.changes).toEqual([{ url: UPLOADED.url, alt: 'Un faro al amanecer', aiGenerated: false }]);
      expect(notifier.messages('success')).toEqual(['Portada subida y asignada al post.']);
      expect(screen.queryByTestId('cover-uploaded')).toBeNull();
      expect(screen.queryByText('Imagen generada con IA')).toBeNull();
    });

    it('con «Generada con IA» marcada envía aiGenerated: true', async () => {
      const { fixture, api } = await renderPanel();
      await choose(fixture, png());

      fireEvent.input(uploadedAltInput(), { target: { value: 'Robots' } });
      await fireEvent.click(aiCheckbox());
      await fireEvent.click(screen.getByRole('button', { name: 'Usar como portada' }));
      fixture.detectChanges();

      expect(api.assigned[0]?.body.aiGenerated).toBe(true);
      expect(screen.getByText('Imagen generada con IA')).toBeTruthy();
    });

    it('sin texto alternativo no asigna', async () => {
      const { fixture, api } = await renderPanel();
      await choose(fixture, png());

      await fireEvent.click(screen.getByRole('button', { name: 'Usar como portada' }));
      fixture.detectChanges();

      expect(api.assigned).toEqual([]);
      expect(screen.getByText('Escribe el texto alternativo.')).toBeTruthy();
    });

    it('cancelar no asigna nada', async () => {
      const { fixture, api, host } = await renderPanel();
      await choose(fixture, png());

      await fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }));
      fixture.detectChanges();

      expect(api.assigned).toEqual([]);
      expect(host.changes).toEqual([]);
      expect(screen.queryByTestId('cover-uploaded')).toBeNull();
      expect(announcement()).toContain('el post no cambió');
    });

    it.each([
      ['un GIF', new File(['GIF89a'], 'a.gif', { type: 'image/gif' }), 'No se aceptan GIF'],
      ['un WebP', new File(['RIFF'], 'a.webp', { type: 'image/webp' }), 'debe ser un JPEG o un PNG'],
      ['una imagen de más de 2 MB', new File([new Uint8Array(2 * 1024 * 1024 + 1)], 'a.png', { type: 'image/png' }), 'pesa más de 2 MB'],
    ])('rechaza %s antes de subirlo', async (_name, file, message) => {
      const { fixture } = await renderPanel();

      await choose(fixture, file);

      expect(images.uploads).toEqual([]);
      expect(notifier.messages('error')[0]).toContain(message);
      expect(screen.getByTestId('cover-error').textContent).toContain(message);
    });

    it('rechaza antes de subir una imagen con el lado corto menor a 512 px', async () => {
      vi.stubGlobal('createImageBitmap', () => Promise.resolve({ width: 800, height: 400, close: () => undefined }));
      const { fixture } = await renderPanel();

      await choose(fixture, png());

      expect(images.uploads).toEqual([]);
      expect(notifier.messages('error')[0]).toContain('800 × 400 px');
    });

    it('si el navegador no pudo medirla, la comprueba con lo que responde la subida', async () => {
      const { fixture } = await renderPanel();
      images.response = { ...UPLOADED, width: 640, height: 480 };

      await choose(fixture, png());

      expect(images.uploads).toHaveLength(1);
      expect(screen.queryByTestId('cover-uploaded')).toBeNull();
      expect(notifier.messages('error')[0]).toContain('640 × 480 px');
    });

    it('traduce el 400 de una imagen que no sirve como portada', async () => {
      const api = new FakeCoversApi();
      api.assignError = apiError(
        400,
        'cover must be a JPEG or PNG uploaded with POST /api/v1/admin/images, at least 512 px on its shortest side',
      );
      const { fixture } = await renderPanel(api);
      await choose(fixture, png());

      fireEvent.input(uploadedAltInput(), { target: { value: 'Faro' } });
      await fireEvent.click(screen.getByRole('button', { name: 'Usar como portada' }));
      fixture.detectChanges();

      expect(notifier.messages('error')[0]).toContain('La imagen no sirve como portada');
      expect(screen.getByTestId('cover-uploaded')).toBeTruthy();
    });

    it('generar con IA descarta la subida sin asignar', async () => {
      const { fixture, api } = await renderPanel();
      await choose(fixture, png());

      await generate(api, fixture);

      expect(screen.queryByTestId('cover-uploaded')).toBeNull();
      expect(screen.getByTestId('cover-preview')).toBeTruthy();
    });
  });
});
