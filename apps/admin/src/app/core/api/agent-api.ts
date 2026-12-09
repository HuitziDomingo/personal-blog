import { HttpClient, HttpParams } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, Observable, throwError, timeout } from 'rxjs';

import { API_BASE_URL } from '../config/api-config';
import { ApiError } from '../http/api-error';
import { API_PATHS } from '../http/api-url';
import { AGENT_DISABLED } from '../http/problem-messages';
import { AgentDraft, AgentRun, AgentRunList } from './api-types';

/**
 * Lo más que el admin espera a que termine una ejecución. La API corta antes:
 * el tiempo total del presupuesto (120 s por defecto, AGENT_TIMEOUT_SECONDS)
 * más el margen de escritura de la ruta (10 s). Esto solo cubre una respuesta
 * que nunca llega.
 */
export const AGENT_CLIENT_TIMEOUT_MS = 150_000;

/** Ejecuciones que pide la lista del post (`limit` de listAgentRuns). */
export const AGENT_RUNS_LIMIT = 10;

const AGENT_TOO_SLOW =
  'El agente tardó demasiado en responder. La ejecución pudo terminar igual: revisa la lista de ejecuciones antes de relanzarla.';

/** Indica si el error es el 503 del agente apagado (AGENT_ENABLED=false). */
export function isAgentDisabled(error: unknown): boolean {
  return error instanceof ApiError && error.status === 503 && error.detail === AGENT_DISABLED;
}

/**
 * Endpoints del agente editorial (ADR-035, tag admin-agent). Los errores salen
 * como `ApiError`, con el mensaje ya traducido al español. Un fallo de Gemini
 * no es un error HTTP: la ejecución llega con su `status`.
 */
@Injectable({ providedIn: 'root' })
export class AgentApi {
  private readonly http = inject(HttpClient);
  private readonly baseUrl = inject(API_BASE_URL);

  /** Lanza el agente sobre el borrador y espera a que termine (hasta ~2 min). */
  launch(postId: string, draft: AgentDraft): Observable<AgentRun> {
    return this.http.post<AgentRun>(this.runsUrl(postId), draft).pipe(
      // Al vencer cancela la petición; la ejecución puede seguir en la API.
      timeout({ first: AGENT_CLIENT_TIMEOUT_MS, with: () => throwError(() => new ApiError(AGENT_TOO_SLOW, 0, null)) }),
      translate(),
    );
  }

  /** Las últimas ejecuciones del post, de la más nueva a la más vieja, sin su traza. */
  list(postId: string, limit = AGENT_RUNS_LIMIT): Observable<AgentRunList> {
    const params = new HttpParams().set('limit', limit);

    return this.http.get<AgentRunList>(this.runsUrl(postId), { params }).pipe(translate());
  }

  /** Una ejecución con su traza y sus sugerencias. */
  get(postId: string, runId: string): Observable<AgentRun> {
    const url = `${this.baseUrl}${API_PATHS.agentRun.replace('{id}', segment(postId)).replace('{runId}', segment(runId))}`;

    return this.http.get<AgentRun>(url).pipe(translate());
  }

  private runsUrl(postId: string): string {
    return `${this.baseUrl}${API_PATHS.agentRuns.replace('{id}', segment(postId))}`;
  }
}

// Los IDs no deben poder cambiar la ruta de la petición: encodeURIComponent
// codifica `/`, `?` y `#`, pero no los puntos, y el navegador resuelve un
// segmento `..` antes de enviar la petición (como PostsApi).
function segment(value: string): string {
  return encodeURIComponent(value).replaceAll('.', '%2E');
}

function translate<T>() {
  return catchError<T, Observable<never>>((error: unknown) =>
    throwError(() => (error instanceof ApiError ? error : ApiError.from(error, 'agent'))),
  );
}
