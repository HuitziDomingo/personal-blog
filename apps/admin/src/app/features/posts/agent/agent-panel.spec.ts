import { HttpErrorResponse, HttpHeaders } from '@angular/common/http';
import { Component, signal } from '@angular/core';
import { fireEvent, render, screen, within } from '@testing-library/angular';

import { AgentRun, AgentRunSummary } from '../../../core/api/api-types';
import { FakeAgentApi, provideFakeAgentApi } from '../../../core/api/fake-agent-api';
import { ApiError } from '../../../core/http/api-error';
import { AgentPanel } from './agent-panel';

const BUDGET = {
  maxTurns: 8,
  maxToolCalls: 12,
  maxInputTokens: 120000,
  maxOutputTokens: 16000,
  maxDurationMs: 120000,
  maxToolResultBytes: 8192,
};

function run(overrides: Partial<AgentRun> = {}): AgentRun {
  return {
    id: 'r1',
    postId: 'p1',
    status: 'done',
    model: 'gemini-test',
    budget: BUDGET,
    usage: { turns: 2, toolCalls: 3, inputTokens: 18200, outputTokens: 950, durationMs: 41000 },
    summary: 'Propongo un link interno y un título más claro.',
    steps: [
      {
        number: 1,
        kind: 'model',
        model: 'gemini-test',
        decision: 'Busco posts relacionados antes de proponer links.',
        functionCalls: 2,
        inputTokens: 9000,
        outputTokens: 300,
        durationMs: 3200,
      },
      {
        number: 2,
        kind: 'tool',
        tool: 'search_posts',
        args: '{"query":"orquestación de agentes","limit":4}',
        result: '3 resultados: go-hexagonal, agentes-ia, mcp-blog',
        resultBytes: 2048,
        truncated: false,
        durationMs: 180,
      },
      {
        number: 3,
        kind: 'tool',
        tool: 'get_post',
        args: '{"slug":"agentes-ia"}',
        result: '8192 bytes',
        resultBytes: 8192,
        truncated: true,
        durationMs: 95,
      },
      {
        number: 4,
        kind: 'tool',
        tool: 'delete_post',
        args: '{"slug":"go-hexagonal"}',
        rejected: 'tool is not in the allowed list',
        durationMs: 0,
      },
    ],
    suggestions: [
      { kind: 'internal_link', reason: 'Habla de lo mismo.', slug: 'agentes-ia', anchorText: 'agentes de IA' },
      { kind: 'style_seo', reason: 'Título más concreto.', before: 'Notas sueltas', after: 'Cómo orquesto agentes en Go' },
    ],
    discarded: [{ suggestion: { kind: 'internal_link', reason: 'Otro post.', slug: 'no-existe' }, reason: 'unknown slug' }],
    startedAt: '2026-12-09T10:00:00Z',
    finishedAt: '2026-12-09T10:00:41Z',
    expiresAt: '2027-01-08T10:00:00Z',
    ...overrides,
  };
}

function summary(overrides: Partial<AgentRunSummary> = {}): AgentRunSummary {
  const { id, postId, status, model, budget, usage, startedAt, finishedAt, expiresAt } = run();
  return { id, postId, status, model, budget, usage, startedAt, finishedAt, expiresAt, suggestionCount: 2, ...overrides };
}

function apiError(status: number, detail?: string, headers?: Record<string, string>): ApiError {
  return ApiError.from(
    new HttpErrorResponse({ status, error: detail ? { status, detail } : { status }, headers: new HttpHeaders(headers) }),
    'agent',
  );
}

/** Anfitrión que hace de editor: el formulario es lo que hay en sus signals. */
@Component({
  imports: [AgentPanel],
  template: `<app-agent-panel
    [postId]="postId()"
    [title]="title()"
    [excerpt]="excerpt()"
    [tags]="tags()"
    [content]="content()"
    [disabled]="saving()"
  />`,
})
class Host {
  readonly postId = signal<string | null>('p1');
  readonly title = signal('Notas sueltas');
  readonly excerpt = signal('');
  readonly tags = signal('go, ia');
  readonly content = signal('# Notas\n\nTexto sin guardar.');
  readonly saving = signal(false);
}

async function renderPanel(
  api = new FakeAgentApi(),
  setup: (host: Host) => void = () => undefined,
  initial: Partial<Host> = {},
) {
  const result = await render(Host, { providers: [provideFakeAgentApi(api)], componentProperties: initial });
  const host = result.fixture.componentInstance;
  setup(host);
  result.fixture.detectChanges();
  await result.fixture.whenStable();

  const settle = async () => {
    result.fixture.detectChanges();
    await result.fixture.whenStable();
  };

  return { ...result, api, host, settle };
}

const notice = () => screen.getByTestId('agent-notice').textContent ?? '';
const announcement = () => screen.getByTestId('agent-announcement').textContent ?? '';
const launchButton = () => screen.queryByRole('button', { name: /Revisar con el agente|Revisando/ }) as HTMLButtonElement | null;
const outcome = () => screen.getByTestId('agent-outcome').textContent ?? '';

async function launchWith(result: AgentRun) {
  const rendered = await renderPanel();
  await fireEvent.click(launchButton()!);
  rendered.api.launch$.next(result);
  await rendered.settle();
  return rendered;
}

describe('AgentPanel', () => {
  it('un paso de herramienta muestra los tokens que gastó en Gemini por dentro (BLOG-210)', async () => {
    await launchWith(
      run({
        steps: [
          {
            number: 1,
            kind: 'tool',
            tool: 'propose_cover_idea',
            args: '{"slug":"agentes-ia"}',
            result: '120 bytes',
            resultBytes: 120,
            truncated: false,
            inputTokens: 1200,
            outputTokens: 350,
            durationMs: 2100,
          },
          { number: 2, kind: 'tool', tool: 'get_post', args: '{}', resultBytes: 80, truncated: false, durationMs: 4 },
        ],
      }),
    );

    const [cover, post] = screen.getAllByTestId('agent-step');
    expect(within(cover).getByTestId('agent-step-tool-tokens').textContent).toContain(
      'Gemini dentro de la herramienta: 1,200 tokens de entrada, 350 de salida',
    );
    expect(within(post).queryByTestId('agent-step-tool-tokens')).toBeNull();
  });

  it('dice en español los rechazos y errores conocidos, con el original como detalle (BLOG-198)', async () => {
    const evil = '<img src=x onerror=alert(1)>';
    await launchWith(
      run({
        steps: [
          { number: 1, kind: 'tool', tool: evil, args: '{}', rejected: `tool "${evil}" is not allowed in this run`, durationMs: 0 },
          { number: 2, kind: 'tool', tool: 'get_post', args: '{}', error: 'mongo: connection reset', durationMs: 4 },
        ],
        discarded: [
          { suggestion: { kind: 'internal_link', reason: 'Otro post.', slug: 'x' }, reason: 'slug was not returned by any tool in this run' },
        ],
      }),
    );

    const [rejected, failed] = screen.getAllByTestId('agent-step');
    expect(rejected.textContent).toContain(`La herramienta «${evil}» no está permitida en esta ejecución.`);
    expect(within(rejected).getByTestId('agent-step-flag-original').textContent).toContain(`tool "${evil}" is not allowed in this run`);
    expect(within(rejected).getByTestId('agent-step-flag-original').querySelector('[lang=en]')).toBeTruthy();
    // El nombre que eligió el modelo es texto, nunca HTML.
    expect(rejected.querySelector('img')).toBeNull();

    // Uno desconocido sale tal cual, sin «Mensaje original».
    expect(failed.textContent).toContain('Error: mongo: connection reset');
    expect(within(failed).queryByTestId('agent-step-flag-original')).toBeNull();

    const discarded = screen.getByTestId('agent-discarded');
    expect(discarded.textContent).toContain('El post enlazado no salió de ninguna herramienta en esta ejecución.');
    expect(within(discarded).getByTestId('agent-discarded-original').textContent).toContain('slug was not returned by any tool in this run');
  });

  it('en un post nuevo explica que hay que guardarlo y no llama a la API', async () => {
    // Nuevo desde el primer render: sin id no hay nada que pedir.
    const { api } = await renderPanel(new FakeAgentApi(), undefined, { postId: signal<string | null>(null) });

    expect(notice()).toContain('Guarda el post');
    expect(launchButton()).toBeNull();
    expect(api.listed).toEqual([]);
  });

  it('con el agente apagado (503) lo explica y no ofrece el botón', async () => {
    const api = new FakeAgentApi();
    api.failList(apiError(503, 'editorial agent is disabled'));
    await renderPanel(api);

    expect(api.listed).toEqual(['p1']);
    expect(notice()).toContain('AGENT_ENABLED=false');
    expect(launchButton()).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('si la lista falla por otra causa, lo dice y deja reintentar', async () => {
    const api = new FakeAgentApi();
    api.failList(apiError(0));
    const { settle } = await renderPanel(api);

    expect(screen.getByRole('alert').textContent).toContain('No se pudo conectar');
    expect(launchButton()).toBeNull();

    api.respondList({ items: [] });
    await fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }));
    await settle();

    expect(launchButton()).not.toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  describe('mientras corre', () => {
    afterEach(() => vi.useRealTimers());

    it('envía el borrador del formulario y muestra una espera accesible con el tiempo transcurrido', async () => {
      const { api, settle, host } = await renderPanel();
      host.excerpt.set('Un extracto');
      await settle();
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] });

      await fireEvent.click(launchButton()!);
      await settle();

      expect(api.launched).toEqual([
        { postId: 'p1', draft: { title: 'Notas sueltas', excerpt: 'Un extracto', tags: ['go', 'ia'], content: '# Notas\n\nTexto sin guardar.' } },
      ]);
      expect(screen.getByTestId('agent-panel').getAttribute('aria-busy')).toBe('true');
      expect(launchButton()!.disabled).toBe(true);
      expect(launchButton()!.textContent).toContain('Revisando');
      expect(announcement()).toContain('El agente está revisando el borrador');
      const timer = screen.getByRole('timer');
      expect(timer.textContent).toContain('Lleva 0 s de un máximo de 2 min');

      vi.advanceTimersByTime(3000);
      await settle();
      expect(screen.getByRole('timer').textContent).toContain('Lleva 3 s');

      // Al terminar, la espera desaparece y el botón vuelve.
      api.launch$.next(run());
      await settle();
      expect(screen.queryByRole('timer')).toBeNull();
      expect(screen.getByTestId('agent-panel').getAttribute('aria-busy')).toBe('false');
      expect(launchButton()!.disabled).toBe(false);
    });

    it('sin contenido no lanza el agente', async () => {
      const { api } = await renderPanel(new FakeAgentApi(), (host) => host.content.set('  '));

      await fireEvent.click(launchButton()!);

      expect(api.launched).toEqual([]);
      expect(screen.getByRole('alert').textContent).toContain('Escribe algo de contenido');
    });

    it('mientras el editor guarda, el botón está deshabilitado', async () => {
      await renderPanel(new FakeAgentApi(), (host) => host.saving.set(true));

      expect(launchButton()!.disabled).toBe(true);
    });
  });

  describe('al terminar', () => {
    it('done: estado, resumen, consumo frente al presupuesto, traza y sugerencias', async () => {
      const { api } = await launchWith(run());

      expect(outcome()).toContain('Revisión terminada');
      expect(outcome()).toContain('2 sugerencias');
      expect(announcement()).toBe('Revisión lista. Estado: Terminada, 2 sugerencias.');
      expect(screen.getByTestId('agent-summary').textContent).toBe('Propongo un link interno y un título más claro.');

      const usage = screen.getByTestId('agent-usage');
      expect(within(usage).getByText('2 de 8')).toBeTruthy();
      expect(within(usage).getByText('3 de 12')).toBeTruthy();
      expect(within(usage).getByText('18,200 de 120,000')).toBeTruthy();
      expect(within(usage).getByText('950 de 16,000')).toBeTruthy();
      expect(within(usage).getByText('41 s de 2 min')).toBeTruthy();

      const steps = screen.getAllByTestId('agent-step');
      expect(steps).toHaveLength(4);
      expect(steps[0].textContent).toContain('1. Modelo');
      expect(steps[0].textContent).toContain('Busco posts relacionados antes de proponer links.');
      expect(steps[0].textContent).toContain('3.2 s');
      expect(steps[1].textContent).toContain('2. Herramienta search_posts');
      expect(steps[1].textContent).toContain('query: «orquestación de agentes»; limit: 4');
      expect(steps[1].textContent).toContain('3 resultados');
      expect(steps[2].textContent).toContain('Resultado recortado antes de llegar al modelo');
      expect(steps[3].textContent).toContain('Rechazado por el orquestador');
      expect(steps[3].textContent).toContain('tool is not in the allowed list');
      expect(screen.getAllByTestId('agent-step-flag')).toHaveLength(2);

      const suggestions = screen.getAllByTestId('agent-suggestion');
      expect(suggestions).toHaveLength(2);
      expect(suggestions[0].textContent).toContain('Link interno');
      expect(suggestions[0].textContent).toContain('agentes-ia');
      expect(suggestions[1].textContent).toContain('Cómo orquesto agentes en Go');
      expect(screen.getByTestId('agent-discarded').textContent).toContain('unknown slug');

      // La lista se vuelve a pedir para incluir la nueva ejecución.
      expect(api.listed).toEqual(['p1', 'p1']);
    });

    it('el texto del modelo se muestra como texto, nunca como HTML', async () => {
      const hostile = '<img src=x onerror="alert(1)"><b>negrita</b>';
      await launchWith(
        run({
          summary: hostile,
          steps: [{ number: 1, kind: 'model', decision: hostile, durationMs: 10 }],
          suggestions: [{ kind: 'cover_idea', reason: hostile, subject: hostile, alt: hostile }],
        }),
      );

      const view = screen.getByTestId('agent-run');
      expect(view.querySelector('img, b')).toBeNull();
      expect(screen.getByTestId('agent-summary').textContent).toBe(hostile);
    });

    it('cut: dice qué límite la cortó en lenguaje claro', async () => {
      await launchWith(run({ status: 'cut', cutReason: 'turns', suggestions: [] }));

      expect(outcome()).toContain('Revisión cortada');
      expect(outcome()).toContain('al llegar al límite de vueltas del modelo (8)');
      expect(outcome()).toContain('No alcanzó a validar ninguna sugerencia');
    });

    it('cut por tiempo', async () => {
      await launchWith(run({ status: 'cut', cutReason: 'time' }));

      expect(outcome()).toContain('al llegar al límite de tiempo total (2 min)');
      expect(outcome()).toContain('Se quedan las 2 sugerencias que alcanzó a validar');
    });

    it('provider_unavailable: sugiere relanzar', async () => {
      await launchWith(run({ status: 'provider_unavailable', suggestions: [] }));

      expect(outcome()).toContain('Gemini no respondió');
      expect(outcome()).toContain('vuelve a lanzar la revisión');
      expect(launchButton()!.disabled).toBe(false);
    });

    it('quota_exhausted: dice cuándo intentarlo de nuevo con el Retry-After', async () => {
      await launchWith(run({ status: 'quota_exhausted', retryAfterSeconds: 900, suggestions: [] }));

      expect(outcome()).toContain('Se agotó la cuota de Gemini');
      expect(outcome()).toMatch(/Gemini pidió esperar 15 minutos: inténtalo después de las \d{2}:\d{2}\./);
    });

    it('quota_exhausted sin Retry-After', async () => {
      await launchWith(run({ status: 'quota_exhausted', suggestions: [] }));

      expect(outcome()).toContain('no dijo cuándo volver');
    });

    it('failed: mensaje genérico', async () => {
      await launchWith(run({ status: 'failed', summary: undefined, suggestions: [] }));

      expect(outcome()).toContain('La revisión falló');
      expect(outcome()).toContain('error inesperado');
      expect(screen.queryByTestId('agent-summary')).toBeNull();
    });
  });

  describe('errores de la API al lanzar', () => {
    it('el 429 del límite del agente se distingue de la cuota de Gemini', async () => {
      const { api, settle } = await renderPanel();
      await fireEvent.click(launchButton()!);
      api.launch$.error(apiError(429, 'rate limit exceeded', { 'Retry-After': '40' }));
      await settle();

      expect(screen.getByRole('alert').textContent).toContain(
        'Lanzaste el agente demasiadas veces seguidas o llegaste al tope diario de revisiones. Inténtalo de nuevo en 40 segundos.',
      );
      expect(screen.queryByTestId('agent-outcome')).toBeNull();
      expect(launchButton()!.disabled).toBe(false);
      expect(announcement()).toBe('');
    });

    it('un 503 del agente apagado al lanzar quita el botón', async () => {
      const { api, settle } = await renderPanel();
      await fireEvent.click(launchButton()!);
      api.launch$.error(apiError(503, 'editorial agent is disabled'));
      await settle();

      expect(notice()).toContain('AGENT_ENABLED=false');
      expect(launchButton()).toBeNull();
    });
  });

  describe('lista de ejecuciones', () => {
    it('sin ejecuciones lo dice', async () => {
      await renderPanel();

      expect(screen.getByTestId('agent-runs-empty')).toBeTruthy();
    });

    it('muestra estado, fecha, sugerencias y consumo, y al elegir una carga su traza', async () => {
      const api = new FakeAgentApi();
      api.respondList({
        items: [
          summary({ id: 'r2', status: 'quota_exhausted', suggestionCount: 0, retryAfterSeconds: 60 }),
          summary({ id: 'r1', status: 'done', suggestionCount: 1, usage: { turns: 1, toolCalls: 1, inputTokens: 1000, outputTokens: 200, durationMs: 72000 } }),
        ],
      });
      const { settle } = await renderPanel(api);

      const items = within(screen.getByTestId('agent-runs')).getAllByRole('button');
      expect(items).toHaveLength(2);
      expect(items[0].textContent).toContain('Cuota de Gemini agotada');
      expect(items[0].textContent).toContain('0 sugerencias');
      expect(items[1].textContent).toContain('Terminada');
      expect(items[1].textContent).toContain('1 sugerencia · 1 vuelta, 1 herramienta, 1,200 tokens, 1 min 12 s');
      expect(screen.queryByTestId('agent-run')).toBeNull();

      await fireEvent.click(items[1]);
      expect(api.fetched).toEqual([{ postId: 'p1', runId: 'r1' }]);
      expect(announcement()).toBe('Cargando la ejecución…');

      api.run$.next(run());
      await settle();

      expect(screen.getByTestId('agent-run').getAttribute('data-status')).toBe('done');
      expect(screen.getAllByTestId('agent-step')).toHaveLength(4);
      expect(within(screen.getByTestId('agent-runs')).getAllByRole('button')[1].getAttribute('aria-current')).toBe('true');
    });

    it('si la ejecución ya no existe, lo dice', async () => {
      const api = new FakeAgentApi();
      api.respondList({ items: [summary()] });
      const { settle } = await renderPanel(api);

      await fireEvent.click(within(screen.getByTestId('agent-runs')).getByRole('button'));
      api.run$.error(apiError(404));
      await settle();

      expect(screen.getByRole('alert').textContent).toContain('ya no existe');
    });

    it('al cambiar de post vuelve a pedir la lista y olvida la ejecución anterior', async () => {
      const { api, host, settle } = await launchWith(run());
      expect(screen.getByTestId('agent-run')).toBeTruthy();

      host.postId.set('p2');
      await settle();

      expect(api.listed.at(-1)).toBe('p2');
      expect(screen.queryByTestId('agent-run')).toBeNull();
    });
  });
});
