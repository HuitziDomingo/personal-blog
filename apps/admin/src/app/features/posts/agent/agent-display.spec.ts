import { formatDuration, stepFlags, stepTitle, summarizeArgs, usageRows } from './agent-display';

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
