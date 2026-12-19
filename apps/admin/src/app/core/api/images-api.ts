import { HttpClient, HttpHeaders } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, Observable, throwError } from 'rxjs';

import { API_BASE_URL } from '../config/api-config';
import { ApiError } from '../http/api-error';
import { API_PATHS } from '../http/api-url';
import { InlineImage } from './api-types';

/** Tamaño máximo de una imagen en línea (ADR-040, punto 2); la API lo vuelve a comprobar. */
export const MAX_INLINE_IMAGE_BYTES = 2 * 1024 * 1024;

/** Tipos que la API acepta (ADR-040, punto 2): JPEG y PNG. */
export const INLINE_IMAGE_TYPES = ['image/jpeg', 'image/png'] as const;

/**
 * Subida de imágenes en línea del editor (ADR-040). Los errores salen como
 * `ApiError`, con el mensaje ya traducido al español.
 */
@Injectable({ providedIn: 'root' })
export class ImagesApi {
  private readonly http = inject(HttpClient);
  private readonly url = `${inject(API_BASE_URL)}${API_PATHS.adminImages}`;

  /**
   * Sube la imagen tal cual, sin multipart: el cuerpo es el archivo, con su
   * tipo. La API la guarda recodificada, sin metadatos, y devuelve su URL.
   */
  upload(file: Blob): Observable<InlineImage> {
    const headers = new HttpHeaders({ 'Content-Type': file.type || 'application/octet-stream' });
    return this.http
      .post<InlineImage>(this.url, file, { headers })
      .pipe(catchError((error: unknown) => throwError(() => ApiError.from(error, 'image'))));
  }
}
