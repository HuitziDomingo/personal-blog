import { Provider } from '@angular/core';
import { Observable, of, Subject, throwError } from 'rxjs';

import { AgentApi } from './agent-api';
import { AgentDraft, AgentRun, AgentRunList } from './api-types';

/**
 * Doble de AgentApi para los tests (ADR-015). La lista responde al momento con
 * `list` (o falla con `listError`); el lanzamiento y la lectura de una
 * ejecución responden cuando el test emite en `launch$` o `run$`.
 */
export class FakeAgentApi implements Pick<AgentApi, 'launch' | 'list' | 'get'> {
  list$: () => Observable<AgentRunList> = () => of({ items: [] });
  readonly launch$ = new Subject<AgentRun>();
  readonly run$ = new Subject<AgentRun>();

  readonly launched: { postId: string; draft: AgentDraft }[] = [];
  readonly listed: string[] = [];
  readonly fetched: { postId: string; runId: string }[] = [];

  /** La lista responde con estas ejecuciones. */
  respondList(list: AgentRunList): void {
    this.list$ = () => of(list);
  }

  /** La lista falla con este error. */
  failList(error: unknown): void {
    this.list$ = () => throwError(() => error);
  }

  launch(postId: string, draft: AgentDraft): Observable<AgentRun> {
    this.launched.push({ postId, draft });
    return this.launch$.asObservable();
  }

  list(postId: string): Observable<AgentRunList> {
    this.listed.push(postId);
    return this.list$();
  }

  get(postId: string, runId: string): Observable<AgentRun> {
    this.fetched.push({ postId, runId });
    return this.run$.asObservable();
  }
}

export function provideFakeAgentApi(api = new FakeAgentApi()): Provider {
  return { provide: AgentApi, useValue: api };
}
