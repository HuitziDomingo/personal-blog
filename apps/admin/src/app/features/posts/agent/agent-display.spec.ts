import { agentMessage, formatDuration, stepFlags, stepTitle, summarizeArgs, usageRows } from './agent-display';

describe('agent-display', () => {
  it('formatea duraciones en ms, segundos o minutos', () => {
    expect(formatDuration(850)).toBe('850 ms');
    expect(formatDuration(4200)).toBe('4.2 s');
    expect(formatDuration(72000)).toBe('1 min 12 s');
    expect(formatDuration(120000)).toBe('2 min');
  });

  describe('summarizeArgs', () => {
    it('resume un objeto JSON como clave: valor', () => {
      expect(summarizeArgs('{"query":"go","limit":4,"tags":["a"]}')).toBe('query: «go»; limit: 4; tags: ["a"]');
    });

    it('sin argumentos', () => {
      expect(summarizeArgs(undefined)).toBe('sin argumentos');
      expect(summarizeArgs('{}')).toBe('sin argumentos');
    });

    it('un JSON recortado por la API se muestra tal cual', () => {
      expect(summarizeArgs('{"query":"orquest')).toBe('{"query":"orquest');
    });

    it('recorta los valores largos', () => {
      const summary = summarizeArgs(JSON.stringify({ query: 'x'.repeat(200) }));
      expect(Array.from(summary).length).toBeLessThanOrEqual(90);
      expect(summary.endsWith('…')).toBe(true);
    });
  });

  it('señala los pasos rechazados, con error o recortados', () => {
    const flags = stepFlags({ number: 1, kind: 'tool', tool: 't', rejected: 'r', error: 'e', truncated: true, durationMs: 1 });
    expect(flags.map((flag) => flag.label)).toEqual([
      'Rechazado por el orquestador',
      'Error',
      'Resultado recortado antes de llegar al modelo',
    ]);
    expect(stepFlags({ number: 1, kind: 'model', durationMs: 1 })).toEqual([]);
  });

  describe('mensajes de la API en español (BLOG-198)', () => {
    it('traduce un rechazo conocido y conserva el original', () => {
      expect(agentMessage('tool "delete_post" is not allowed in this run')).toEqual({
        text: 'La herramienta «delete_post» no está permitida en esta ejecución.',
        original: 'tool "delete_post" is not allowed in this run',
      });
      expect(agentMessage('invalid arguments: larger than 131072 bytes').text).toBe('Los argumentos pasan del máximo de 131,072 bytes.');
      expect(agentMessage('invalid arguments: arguments.query: missing required property').text).toBe(
        'Los argumentos no cumplen el esquema de la herramienta.',
      );
      expect(agentMessage('anchorText does not exist in the draft content').text).toBe('El texto del link no está en el contenido del borrador.');
      expect(agentMessage('subject must not contain a URL').text).toBe('El tema de la portada no puede llevar una URL.');
      expect(agentMessage('alt must not contain a URL').text).toBe('El texto alternativo de la portada no puede llevar una URL.');
      expect(agentMessage('after adds a URL that is not in the draft').text).toBe('El texto de después agrega una URL que no está en el borrador.');
    });

    it('reconoce los errores del modelo aunque vengan envueltos', () => {
      expect(agentMessage('agent run: ai provider quota exhausted').text).toBe('Se agotó la cuota de Gemini.');
      expect(agentMessage('writing assistant returned an invalid suggestion: the final answer is not the proposal JSON').text).toBe(
        'La respuesta final del modelo no es el JSON de la propuesta.',
      );
    });

    it('deja tal cual un mensaje desconocido, sin original aparte', () => {
      expect(agentMessage('post not found')).toEqual({ text: 'post not found', original: null });
    });

    it('las señales del paso llevan la traducción y el original', () => {
      const [rejected] = stepFlags({ number: 1, kind: 'tool', tool: 't', rejected: 'tool call budget exhausted', durationMs: 1 });
      expect(rejected).toEqual({
        tone: 'reject',
        label: 'Rechazado por el orquestador',
        detail: 'Se agotaron las llamadas a herramientas del presupuesto.',
        original: 'tool call budget exhausted',
      });
      const [error] = stepFlags({ number: 1, kind: 'tool', tool: 't', error: 'connection reset', durationMs: 1 });
      expect(error).toEqual({ tone: 'reject', label: 'Error', detail: 'connection reset' });
    });
  });

  it('nombra el paso', () => {
    expect(stepTitle({ number: 1, kind: 'model', closing: true, durationMs: 1 })).toBe('Modelo, turno de cierre');
    expect(stepTitle({ number: 2, kind: 'tool', tool: 'find_related_posts', durationMs: 1 })).toBe('Herramienta find_related_posts');
  });

  it('el consumo no pasa del 100 % en la barra', () => {
    const rows = usageRows(
      { turns: 9, toolCalls: 0, inputTokens: 0, outputTokens: 0, durationMs: 0 },
      { maxTurns: 8, maxToolCalls: 12, maxInputTokens: 1, maxOutputTokens: 1, maxDurationMs: 1, maxToolResultBytes: 1 },
    );
    expect(rows[0]).toMatchObject({ text: '9 de 8', percent: 100 });
  });
});
