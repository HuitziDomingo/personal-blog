import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { API_BASE_URL } from '../config/api-config';
import { ApiError } from '../http/api-error';
import { AGENT_CLIENT_TIMEOUT_MS, AgentApi, isAgentDisabled } from './agent-api';
import { AgentRun } from './api-types';

const API = 'http://api.test';
const RUNS = `${API}/api/v1/admin/posts/p1/agent-runs`;

const RUN: AgentRun = {
  id: 'r1',
  postId: 'p1',
  status: 'done',
  model: 'gemini-test',
  budget: { maxTurns: 8, maxToolCalls: 12, maxInputTokens: 120000, maxOutputTokens: 16000, maxDurationMs: 120000, maxToolResultBytes: 8192 },
  usage: { turns: 2, toolCalls: 1, inputTokens: 900, outputTokens: 120, durationMs: 4000 },
  steps: [],
  suggestions: [],
  discarded: [],
  startedAt: '2026-12-09T10:00:00Z',
  finishedAt: '2026-12-09T10:00:04Z',
  expiresAt: '2027-01-08T10:00:00Z',
};

function setup() {
  TestBed.configureTestingModule({
    providers: [provideHttpClient(), provideHttpClientTesting(), { provide: API_BASE_URL, useValue: API }],
  });

  return { api: TestBed.inject(AgentApi), httpMock: TestBed.inject(HttpTestingController) };
}

const failure = (promise: Promise<unknown>) => promise.catch((error: unknown) => error);

describe('AgentApi', () => {
  afterEach(() => TestBed.inject(HttpTestingController).verify());

  it('lanza el agente con POST y el borrador como cuerpo', async () => {
    const { api, httpMock } = setup();
    const draft = { title: 'T', excerpt: 'E', tags: ['go'], content: '# T' };

    const result = firstValueFrom(api.launch('p1', draft));
    const request = httpMock.expectOne({ method: 'POST', url: RUNS });
    expect(request.request.body).toEqual(draft);
    request.flush(RUN, { status: 201, statusText: 'Created' });

    expect(await result).toEqual(RUN);
  });

  it('lista las ejecuciones con GET y un límite', async () => {
    const { api, httpMock } = setup();

    const result = firstValueFrom(api.list('p1'));
    const request = httpMock.expectOne((req) => req.method === 'GET' && req.url === RUNS);
    expect(request.request.params.get('limit')).toBe('10');
    request.flush({ items: [] });

    expect(await result).toEqual({ items: [] });
  });

  it('lee una ejecución por su ID', async () => {
    const { api, httpMock } = setup();

    const result = firstValueFrom(api.get('p1', 'r1'));
    httpMock.expectOne({ method: 'GET', url: `${RUNS}/r1` }).flush(RUN);

    expect(await result).toEqual(RUN);
  });

  it('codifica los IDs para que no cambien la ruta', async () => {
    const { api, httpMock } = setup();

    const result = firstValueFrom(api.get('../x', 'a/b'));
    httpMock.expectOne(`${API}/api/v1/admin/posts/%2E%2E%2Fx/agent-runs/a%2Fb`).flush(RUN);

    await result;
  });

  it('distingue el 503 del agente apagado', async () => {
    const { api, httpMock } = setup();

    const result = failure(firstValueFrom(api.list('p1')));
    httpMock
      .expectOne((req) => req.url === RUNS)
      .flush({ status: 503, detail: 'editorial agent is disabled' }, { status: 503, statusText: 'Service Unavailable' });

    const error = await result;
    expect(error).toBeInstanceOf(ApiError);
    expect(isAgentDisabled(error)).toBe(true);
    expect((error as ApiError).message).toContain('AGENT_ENABLED=false');
  });

  it('otro 503 no es el agente apagado', async () => {
    const { api, httpMock } = setup();

    const result = failure(firstValueFrom(api.list('p1')));
    httpMock.expectOne((req) => req.url === RUNS).flush(null, { status: 503, statusText: 'Service Unavailable' });

    expect(isAgentDisabled(await result)).toBe(false);
  });

  it('traduce el 429 del límite del agente con el Retry-After', async () => {
    const { api, httpMock } = setup();

    const result = failure(firstValueFrom(api.launch('p1', { title: '', content: 'x' })));
    httpMock
      .expectOne(RUNS)
      .flush({ status: 429, detail: 'rate limit exceeded' }, { status: 429, statusText: 'Too Many Requests', headers: { 'Retry-After': '45' } });

    const error = (await result) as ApiError;
    expect(error.status).toBe(429);
    expect(error.message).toBe(
      'Lanzaste el agente demasiadas veces seguidas o llegaste al tope diario de revisiones. Inténtalo de nuevo en 45 segundos.',
    );
  });

  it('el tope diario da la espera en horas', async () => {
    const { api, httpMock } = setup();

    const result = failure(firstValueFrom(api.launch('p1', { title: '', content: 'x' })));
    httpMock.expectOne(RUNS).flush(null, { status: 429, statusText: 'Too Many Requests', headers: { 'Retry-After': '36000' } });

    expect(((await result) as ApiError).message).toContain('Inténtalo de nuevo en 10 horas.');
  });

  describe('sin respuesta', () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    it('espera más que la API y al vencer cancela la petición', async () => {
      const { api, httpMock } = setup();
      // Más que lo que espera la API: 120 s de presupuesto y 10 s de margen de escritura.
      expect(AGENT_CLIENT_TIMEOUT_MS).toBeGreaterThan(130_000);

      const result = failure(firstValueFrom(api.launch('p1', { title: '', content: 'x' })));
      const request = httpMock.expectOne(RUNS);
      await vi.advanceTimersByTimeAsync(AGENT_CLIENT_TIMEOUT_MS - 1);
      expect(request.cancelled).toBe(false);
      await vi.advanceTimersByTimeAsync(1);

      const error = (await result) as ApiError;
      expect(request.cancelled).toBe(true);
      expect(error).toBeInstanceOf(ApiError);
      expect(error.message).toContain('El agente tardó demasiado en responder');
    });
  });
});
