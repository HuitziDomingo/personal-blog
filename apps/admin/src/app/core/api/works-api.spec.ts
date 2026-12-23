import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { API_BASE_URL } from '../config/api-config';
import { ApiError } from '../http/api-error';
import { Work, WorkWrite } from './api-types';
import { WorksApi } from './works-api';

const API = 'http://api.test';
const WORKS = `${API}/api/v1/admin/works`;

const work: Work = {
  id: '6650f0c2a1b2c3d4e5f60718',
  slug: 'santo-sazon',
  client: '',
  role: '',
  stack: [],
  links: [],
  status: 'draft',
  order: 0,
  publishedAt: null,
  createdAt: '2026-12-20T10:00:00.000Z',
  updatedAt: '2026-12-20T10:00:00.000Z',
  es: { title: 'Santo Sazón', heading: '', summary: '', content: '' },
  en: { title: '', heading: '', summary: '', content: '' },
};
const write: WorkWrite = { slug: 'santo-sazon', status: 'draft', es: { title: 'Santo Sazón' } };

function setup() {
  TestBed.configureTestingModule({
    providers: [provideHttpClient(), provideHttpClientTesting(), { provide: API_BASE_URL, useValue: API }],
  });
  return { api: TestBed.inject(WorksApi), httpMock: TestBed.inject(HttpTestingController) };
}

describe('WorksApi', () => {
  afterEach(() => TestBed.inject(HttpTestingController).verify());

  it('lista, crea, lee y actualiza contra /admin/works', async () => {
    const { api, httpMock } = setup();

    const list = firstValueFrom(api.list());
    const listRequest = httpMock.expectOne(WORKS);
    expect(listRequest.request.method).toBe('GET');
    listRequest.flush({ items: [work] });
    expect(await list).toEqual({ items: [work] });

    const created = firstValueFrom(api.create(write));
    const createRequest = httpMock.expectOne(WORKS);
    expect(createRequest.request.method).toBe('POST');
    expect(createRequest.request.body).toEqual(write);
    createRequest.flush(work, { status: 201, statusText: 'Created' });
    expect(await created).toEqual(work);

    const got = firstValueFrom(api.get(work.id));
    httpMock.expectOne(`${WORKS}/${work.id}`).flush(work);
    expect(await got).toEqual(work);

    const updated = firstValueFrom(api.update(work.id, write));
    const updateRequest = httpMock.expectOne(`${WORKS}/${work.id}`);
    expect(updateRequest.request.method).toBe('PUT');
    updateRequest.flush(work);
    expect(await updated).toEqual(work);
  });

  it('despublica con DELETE', async () => {
    const { api, httpMock } = setup();

    const result = firstValueFrom(api.unpublish(work.id));
    const request = httpMock.expectOne(`${WORKS}/${work.id}`);
    expect(request.request.method).toBe('DELETE');
    request.flush(null, { status: 204, statusText: 'No Content' });

    expect(await result).toBeUndefined();
  });

  it('guarda el orden con PUT /admin/works/order y la lista completa de ids', async () => {
    const { api, httpMock } = setup();

    const result = firstValueFrom(api.reorder(['b', 'a']));
    const request = httpMock.expectOne(`${WORKS}/order`);
    expect(request.request.method).toBe('PUT');
    expect(request.request.body).toEqual({ ids: ['b', 'a'] });
    request.flush({ items: [work] });

    expect(await result).toEqual({ items: [work] });
  });

  it('no deja que el id cambie la ruta de la petición', () => {
    const { api, httpMock } = setup();

    api.get('../posts').subscribe();
    httpMock.expectOne(`${WORKS}/%2E%2E%2Fposts`).flush(work);
  });

  it('traduce los errores del dominio de trabajos al español', async () => {
    const { api, httpMock } = setup();

    const result = firstValueFrom(api.create(write));
    httpMock.expectOne(WORKS).flush(
      { type: 'about:blank', title: 'Bad Request', status: 400, detail: 'links and cover must use https (http only for localhost)' },
      { status: 400, statusText: 'Bad Request' },
    );

    const error = await result.catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).message).toBe(
      'Los enlaces y la portada deben usar https:// (http:// solo en localhost). No se aceptan mailto: ni tel:.',
    );
  });

  it('un 404 dice que el trabajo no existe', async () => {
    const { api, httpMock } = setup();

    const result = firstValueFrom(api.get(work.id));
    httpMock.expectOne(`${WORKS}/${work.id}`).flush({ status: 404, title: 'Not Found' }, { status: 404, statusText: 'Not Found' });

    const error = (await result.catch((e: unknown) => e)) as ApiError;
    expect(error.message).toBe('El trabajo no existe o ya no está disponible.');
  });
});
