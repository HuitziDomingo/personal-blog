import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, map, Observable, throwError } from 'rxjs';

import { API_BASE_URL } from '../config/api-config';
import { ApiError } from '../http/api-error';
import { API_PATHS } from '../http/api-url';
import { Work, WorkList, WorkWrite } from './api-types';

/**
 * Endpoints de admin de los trabajos del portafolio (ADR-041). Los errores
 * salen como `ApiError`, con el mensaje ya traducido al español.
 */
@Injectable({ providedIn: 'root' })
export class WorksApi {
  private readonly http = inject(HttpClient);
  private readonly apiBaseUrl = inject(API_BASE_URL);
  private readonly baseUrl = `${this.apiBaseUrl}${API_PATHS.adminWorks}`;

  /** Todos los trabajos, en cualquier estado, por `order`. */
  list(): Observable<WorkList> {
    return this.http.get<WorkList>(this.baseUrl).pipe(translate());
  }

  get(id: string): Observable<Work> {
    return this.http.get<Work>(this.workUrl(id)).pipe(translate());
  }

  create(work: WorkWrite): Observable<Work> {
    return this.http.post<Work>(this.baseUrl, work).pipe(translate());
  }

  update(id: string, work: WorkWrite): Observable<Work> {
    return this.http.put<Work>(this.workUrl(id), work).pipe(translate());
  }

  /** `DELETE` despublica: el trabajo vuelve a borrador; la API no lo borra. */
  unpublish(id: string): Observable<void> {
    return this.http.delete<void>(this.workUrl(id)).pipe(
      map(() => undefined),
      translate(),
    );
  }

  /** Guarda el orden: la lista completa de ids; devuelve los trabajos ya ordenados. */
  reorder(ids: readonly string[]): Observable<WorkList> {
    return this.http
      .put<WorkList>(`${this.apiBaseUrl}${API_PATHS.adminWorksOrder}`, { ids: [...ids] })
      .pipe(translate());
  }

  // El ID viene de la URL del admin y no debe poder cambiar la ruta de la
  // petición (igual que en PostsApi).
  private workUrl(id: string): string {
    return `${this.baseUrl}/${encodeURIComponent(id).replaceAll('.', '%2E')}`;
  }
}

function translate<T>() {
  return catchError<T, Observable<never>>((error: unknown) => throwError(() => ApiError.from(error, 'work')));
}
