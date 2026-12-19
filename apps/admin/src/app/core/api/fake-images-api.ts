import { Provider } from '@angular/core';
import { Observable, Subject } from 'rxjs';

import { InlineImage } from './api-types';
import { ImagesApi } from './images-api';

/** Una imagen subida de ejemplo; `overrides` cambia lo que el test necesite. */
export function anInlineImage(overrides: Partial<InlineImage> = {}): InlineImage {
  return {
    url: 'https://storage.googleapis.com/bucket/images/0123456789abcdef01234567.png',
    contentType: 'image/png',
    width: 640,
    height: 480,
    size: 1234,
    ...overrides,
  };
}

/**
 * Doble de ImagesApi para los tests (ADR-015). Guarda los archivos que recibe
 * y responde cuando el test emite en `upload$` (o falla con `upload$.error`).
 */
export class FakeImagesApi implements Pick<ImagesApi, 'upload'> {
  readonly uploaded: Blob[] = [];
  upload$ = new Subject<InlineImage>();

  upload(file: Blob): Observable<InlineImage> {
    this.uploaded.push(file);
    return this.upload$;
  }

  /** Responde la subida pendiente con `image` y prepara la siguiente. */
  respond(image: InlineImage = anInlineImage()): void {
    const pending = this.upload$;
    this.upload$ = new Subject<InlineImage>();
    pending.next(image);
    pending.complete();
  }

  /** Falla la subida pendiente con `error` y prepara la siguiente. */
  fail(error: unknown): void {
    const pending = this.upload$;
    this.upload$ = new Subject<InlineImage>();
    pending.error(error);
  }
}

export function provideFakeImagesApi(fake = new FakeImagesApi()): Provider {
  return { provide: ImagesApi, useValue: fake };
}
