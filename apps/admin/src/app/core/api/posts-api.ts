import { HttpClient, HttpParams } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, map, Observable, throwError } from 'rxjs';

import { API_BASE_URL } from '../config/api-config';
import { ApiError } from '../http/api-error';
import { API_PATHS } from '../http/api-url';
import { ProblemContext } from '../http/problem-messages';
import { CoverAcceptance, CoverPreview, CoverStatus, Post, PostPage, PostStatus, PostWrite, UploadedCoverAssignment } from './api-types';

/** Máximos del contrato para la paginación (`Limit` y `Offset` en openapi.yaml). */
export const MAX_POST_LIMIT = 100;
export const MAX_POST_OFFSET = 10000;

export interface PostListQuery {
  status?: PostStatus;
  limit: number;
  offset: number;
}

/**
 * Endpoints de admin de posts. Los errores salen como `ApiError`, con el
 * mensaje ya traducido al español.
 */
@Injectable({ providedIn: 'root' })
export class PostsApi {
  private readonly http = inject(HttpClient);
  private readonly apiBaseUrl = inject(API_BASE_URL);
  private readonly baseUrl = `${this.apiBaseUrl}${API_PATHS.adminPosts}`;

  list(query: PostListQuery): Observable<PostPage> {
    let params = new HttpParams().set('limit', query.limit).set('offset', query.offset);
    if (query.status) {
      params = params.set('status', query.status);
    }

    return this.http.get<PostPage>(this.baseUrl, { params }).pipe(translate());
  }

  get(id: string): Observable<Post> {
    return this.http.get<Post>(this.postUrl(id)).pipe(translate());
  }

  create(post: PostWrite): Observable<Post> {
    return this.http.post<Post>(this.baseUrl, post).pipe(translate());
  }

  update(id: string, post: PostWrite): Observable<Post> {
    return this.http.put<Post>(this.postUrl(id), post).pipe(translate());
  }

  /** `DELETE` archiva: la API no borra posts. */
  archive(id: string): Observable<void> {
    return this.http.delete<void>(this.postUrl(id)).pipe(
      map(() => undefined),
      translate(),
    );
  }

  /**
   * Si la API tiene las portadas con IA encendidas (IMAGES_ENABLED, ADR-026).
   * Apagadas responde `enabled: false`, no un error.
   */
  coverStatus(): Observable<CoverStatus> {
    return this.http.get<CoverStatus>(`${this.apiBaseUrl}${API_PATHS.coverStatus}`).pipe(translate('cover'));
  }

  /**
   * Genera la portada del post guardado y la devuelve sin guardarla (ADR-026,
   * punto 4). Gasta cuota del proveedor y puede tardar.
   */
  previewCover(id: string): Observable<CoverPreview> {
    return this.http.post<CoverPreview>(`${this.postUrl(id)}/cover/preview`, null).pipe(translate('cover'));
  }

  /** Guarda la vista previa aceptada y la asigna al post; devuelve el post. */
  acceptCover(id: string, acceptance: CoverAcceptance): Observable<Post> {
    return this.http.put<Post>(`${this.postUrl(id)}/cover`, acceptance).pipe(translate('cover'));
  }

  /**
   * Asigna como portada una imagen subida antes con ImagesApi.upload (ADR-042).
   * La API la lee del almacén y la verifica; devuelve el post.
   */
  setUploadedCover(id: string, assignment: UploadedCoverAssignment): Observable<Post> {
    return this.http.put<Post>(`${this.postUrl(id)}/cover/uploaded`, assignment).pipe(translate('cover'));
  }

  /** Deja el post sin portada. La imagen no se borra del almacén. */
  removeCover(id: string): Observable<void> {
    return this.http.delete<void>(`${this.postUrl(id)}/cover`).pipe(
      map(() => undefined),
      translate('cover'),
    );
  }

  // El ID viene de la URL del admin y no debe poder cambiar la ruta de la
  // petición. encodeURIComponent codifica `/`, `?` y `#`, pero no los puntos, y
  // el navegador resuelve un segmento `..` antes de enviar la petición.
  private postUrl(id: string): string {
    return `${this.baseUrl}/${encodeURIComponent(id).replaceAll('.', '%2E')}`;
  }
}

function translate<T>(context: ProblemContext = 'post') {
  return catchError<T, Observable<never>>((error: unknown) =>
    throwError(() => ApiError.from(error, context)),
  );
}
