import { HttpHeaders, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { API_BASE_URL } from '../config/api-config';
import { ApiError } from '../http/api-error';
import { InlineImage } from './api-types';
import { ImagesApi } from './images-api';

const API = 'http://api.test';
const IMAGES = `${API}/api/v1/admin/images`;

const IMAGE: InlineImage = {
  url: 'http://localhost:8080/media/images/0123456789abcdef01234567.png',
  contentType: 'image/png',
  width: 640,
  height: 480,
  size: 1234,
};

function setup() {
  TestBed.configureTestingModule({
    providers: [provideHttpClient(), provideHttpClientTesting(), { provide: API_BASE_URL, useValue: API }],
  });
  return { api: TestBed.inject(ImagesApi), httpMock: TestBed.inject(HttpTestingController) };
}

describe('ImagesApi', () => {
  afterEach(() => TestBed.inject(HttpTestingController).verify());

  it('sube el archivo tal cual, con su tipo', async () => {
    const { api, httpMock } = setup();
    const file = new File(['png'], 'captura.png', { type: 'image/png' });

    const result = firstValueFrom(api.upload(file));
    const request = httpMock.expectOne(IMAGES);
    expect(request.request.method).toBe('POST');
    expect(request.request.body).toBe(file);
    expect(request.request.headers.get('Content-Type')).toBe('image/png');
    request.flush(IMAGE);

    expect(await result).toEqual(IMAGE);
  });

  it.each([
    [400, { detail: 'image must be a JPEG or PNG of at most 4096 px per side' }, 'La imagen debe ser un JPEG o un PNG de 4096 px por lado como máximo.'],
    [413, { detail: 'image is too large' }, 'La imagen pesa más de 2 MB.'],
    [503, { detail: 'file storage is not configured' }, 'La API no tiene almacenamiento de archivos configurado (FILES_STORE): no se puede subir la imagen.'],
    [503, { detail: 'file storage is unavailable' }, 'No se pudo guardar la imagen. Inténtalo de nuevo en unos minutos.'],
  ])('traduce el %d', async (status, body, message) => {
    const { api, httpMock } = setup();

    const result = firstValueFrom(api.upload(new Blob(['x'], { type: 'image/png' })));
    httpMock.expectOne(IMAGES).flush(body, { status, statusText: 'Error' });

    await expect(result).rejects.toEqual(new ApiError(message, status, body.detail));
  });

  it('traduce el 429 con la espera', async () => {
    const { api, httpMock } = setup();

    const result = firstValueFrom(api.upload(new Blob(['x'], { type: 'image/png' })));
    httpMock
      .expectOne(IMAGES)
      .flush({ detail: 'too many requests' }, { status: 429, statusText: 'Too Many Requests', headers: new HttpHeaders({ 'Retry-After': '120' }) });

    await expect(result).rejects.toThrow(/^Subiste demasiadas imágenes seguidas\. .*2 minutos/);
  });
});
