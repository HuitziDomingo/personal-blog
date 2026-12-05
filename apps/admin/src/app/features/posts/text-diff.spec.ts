import { DiffSegment, diffText, splitBlocks, TextDiff } from './text-diff';

/** Lo que queda de un lado del diff: `before` sin los agregados, `after` sin los quitados. */
const side = (diff: TextDiff, which: 'before' | 'after') =>
  diff.segments
    .filter((segment) => segment.op === 'equal' || segment.op === (which === 'before' ? 'delete' : 'insert'))
    .map((segment) => segment.text)
    .join('');

/** Notación compacta: `[-quitado-]` y `{+agregado+}`, como `git diff --word-diff`. */
const notation = (segments: readonly DiffSegment[]) =>
  segments
    .map((segment) =>
      segment.op === 'equal' ? segment.text : segment.op === 'delete' ? `[-${segment.text}-]` : `{+${segment.text}+}`,
    )
    .join('');

/** El diff siempre reconstruye los dos textos. */
function check(before: string, after: string, maxCells?: number): TextDiff {
  const diff = diffText(before, after, maxCells);
  expect(side(diff, 'before')).toBe(before);
  expect(side(diff, 'after')).toBe(after);
  return diff;
}

describe('diffText', () => {
  it('dos textos vacíos no tienen cambios', () => {
    expect(check('', '')).toEqual({ segments: [], changes: 0, addedWords: 0, removedWords: 0, coarse: false });
  });

  it('textos idénticos son un solo segmento igual', () => {
    const text = '# Título\n\nUn párrafo con **énfasis**.\n';
    const diff = check(text, text);
    expect(diff.changes).toBe(0);
    expect(diff.segments).toEqual([{ op: 'equal', text, code: false }]);
  });

  it('de vacío a texto es todo agregado, y al revés todo quitado', () => {
    const added = check('', 'Hola mundo');
    expect(notation(added.segments)).toBe('{+Hola mundo+}');
    expect(added).toMatchObject({ changes: 1, addedWords: 2, removedWords: 0 });

    const removed = check('Hola mundo', '');
    expect(notation(removed.segments)).toBe('[-Hola mundo-]');
    expect(removed).toMatchObject({ changes: 1, addedWords: 0, removedWords: 2 });
  });

  it('marca solo las palabras agregadas', () => {
    const diff = check('El agente responde.', 'El agente siempre responde.');
    expect(notation(diff.segments)).toBe('El agente {+siempre +}responde.');
    expect(diff).toMatchObject({ changes: 1, addedWords: 1, removedWords: 0 });
  });

  it('marca solo las palabras quitadas', () => {
    const diff = check('Es muy muy rápido.', 'Es muy rápido.');
    expect(diff).toMatchObject({ changes: 1, addedWords: 0, removedWords: 1 });
    expect(side(diff, 'after')).toBe('Es muy rápido.');
  });

  it('un reemplazo sale como quitado y después agregado, y cuenta como un cambio', () => {
    const diff = check('Uso un modelo lento hoy.', 'Uso un modelo veloz hoy.');
    expect(notation(diff.segments)).toBe('Uso un modelo [-lento-]{+veloz+} hoy.');
    expect(diff).toMatchObject({ changes: 1, addedWords: 1, removedWords: 1 });
  });

  it('cuenta cada tramo cambiado por separado', () => {
    const diff = check('uno dos tres cuatro cinco', 'UNO dos tres cuatro CINCO');
    expect(diff.changes).toBe(2);
  });

  it('un espacio entre dos cambios se une al reemplazo', () => {
    const diff = check('Antes era así y ya.', 'Antes fue distinto y ya.');
    expect(notation(diff.segments)).toBe('Antes [-era así-]{+fue distinto+} y ya.');
    expect(diff.changes).toBe(1);
  });

  it('la puntuación es su propia pieza: cambiar una coma no marca la palabra', () => {
    const diff = check('Hola, mundo.', 'Hola; mundo.');
    expect(notation(diff.segments)).toBe('Hola[-,-]{+;+} mundo.');
    expect(diff).toMatchObject({ addedWords: 0, removedWords: 0, changes: 1 });
  });

  it('respeta acentos, eñes y palabras unidas por guiones bajos', () => {
    const diff = check('El niño usa snake_case.', 'La niña usa snake_case.');
    expect(notation(diff.segments)).toBe('[-El niño-]{+La niña+} usa snake_case.');
  });

  it('los cambios de espacios y saltos de línea también se ven', () => {
    const newline = check('Una línea. Otra.', 'Una línea.\nOtra.');
    expect(notation(newline.segments)).toBe('Una línea.[- -]{+\n+}Otra.');

    const trailing = check('Fin\n', 'Fin');
    expect(notation(trailing.segments)).toBe('Fin[-\n-]');
    expect(trailing.changes).toBe(1);
  });

  it('separar un párrafo en dos se ve como un salto agregado', () => {
    const diff = check('Primera frase. Segunda frase.\n', 'Primera frase.\n\nSegunda frase.\n');
    expect(diff.changes).toBe(1);
    expect(diff.segments.filter((segment) => segment.op === 'insert').map((segment) => segment.text)).toEqual(['\n\n']);
  });

  it('compara por párrafo: un párrafo igual queda igual aunque cambien los demás', () => {
    const diff = check('Uno cambia.\n\nDos queda.\n\nTres cambia.\n', 'Uno cambió.\n\nDos queda.\n\nTres cambió.\n');
    expect(notation(diff.segments)).toBe('Uno [-cambia-]{+cambió+}.\n\nDos queda.\n\nTres [-cambia-]{+cambió+}.\n');
    expect(diff.changes).toBe(2);
  });

  describe('bloques de código', () => {
    const code = (body: string, fence = '```') => `${fence}go\n${body}\n${fence}\n`;

    it('un bloque igual queda igual, entero y marcado como código', () => {
      const text = `Antes.\n\n${code('fmt.Println("hola")')}\nDespués.\n`;
      const diff = check(text, text.replace('Después', 'Luego'));
      expect(diff.segments).toContainEqual({ op: 'equal', text: code('fmt.Println("hola")'), code: true });
    });

    it('un bloque cambiado sale entero como quitado y el nuevo entero como agregado', () => {
      const before = `Texto.\n\n${code('x := 1\nfmt.Println(x)')}`;
      const after = `Texto.\n\n${code('x := 2\nfmt.Println(x)')}`;
      const diff = check(before, after);
      expect(diff.segments.filter((segment) => segment.op !== 'equal')).toEqual([
        { op: 'delete', text: code('x := 1\nfmt.Println(x)'), code: true },
        { op: 'insert', text: code('x := 2\nfmt.Println(x)'), code: true },
      ]);
      expect(diff.changes).toBe(1);
    });

    it('nunca parte un bloque aunque cambie el texto de alrededor en el mismo tramo', () => {
      const before = `Mira:\n${code('a  b\n\tc')}y ya.`;
      const after = `Observa:\n${code('a  b\n\tc ')}y listo.`;
      const diff = check(before, after);
      for (const segment of diff.segments) {
        if (segment.text.includes('```')) {
          expect(segment.code).toBe(true);
          expect(segment.text.startsWith('```')).toBe(true);
        }
      }
      // Los espacios del código se conservan tal cual.
      expect(diff.segments.find((segment) => segment.op === 'insert' && segment.code)?.text).toBe(code('a  b\n\tc '));
    });

    it('un párrafo con el mismo texto que un bloque de código no es igual al bloque', () => {
      const diff = check('```\nx\n```\n', 'Texto.\n');
      expect(diff.segments.some((segment) => segment.op === 'equal')).toBe(false);
    });

    it('reconoce vallas con tildes, más largas y sin cerrar', () => {
      expect(splitBlocks('~~~\na\n~~~\nb\n')).toEqual([
        { text: '~~~\na\n~~~\n', code: true },
        { text: 'b\n', code: false },
      ]);
      // Una valla de cuatro no cierra con tres.
      expect(splitBlocks('````\n```\n````\n')).toEqual([{ text: '````\n```\n````\n', code: true }]);
      // Sin cierre, el bloque llega al final, como en CommonMark.
      expect(splitBlocks('Hola\n```\nsin cerrar\n\notra')).toEqual([
        { text: 'Hola\n', code: false },
        { text: '```\nsin cerrar\n\notra', code: true },
      ]);
      // Código en línea: no abre un bloque.
      expect(splitBlocks('usa ```x``` aquí\n')).toEqual([{ text: 'usa ```x``` aquí\n', code: false }]);
    });

    it('reconoce bloques sangrados dentro de listas', () => {
      const text = '- paso:\n\n  ```sh\n  make  test\n  ```\n';
      expect(splitBlocks(text).filter((unit) => unit.code)).toEqual([{ text: '  ```sh\n  make  test\n  ```\n', code: true }]);
    });

    it('cambiar solo el texto alrededor deja el bloque igual', () => {
      const block = code('return nil');
      const diff = check(`Antes.\n${block}Fin.`, `Ahora.\n${block}Fin.`);
      expect(diff.segments).toContainEqual({ op: 'equal', text: block, code: true });
      expect(diff.changes).toBe(1);
    });
  });

  describe('rendimiento', () => {
    const words = (count: number, prefix: string) =>
      Array.from({ length: count }, (_, i) => `${prefix}${i}`).join(' ');

    it('un párrafo enorme y del todo distinto se compara completo, sin detalle', () => {
      const before = words(20_000, 'a');
      const after = words(20_000, 'b');
      const started = performance.now();
      const diff = check(before, after);
      expect(performance.now() - started).toBeLessThan(1_000);
      expect(diff.coarse).toBe(true);
      expect(notation(diff.segments)).toBe(`[-${before}-]{+${after}+}`);
    });

    it('un post largo con cambios en cada párrafo se compara por palabras y rápido', () => {
      const paragraphs = Array.from({ length: 300 }, (_, i) => `${words(60, `p${i}w`)}.`);
      const before = paragraphs.join('\n\n');
      const after = paragraphs.map((paragraph) => paragraph.replace('w5 ', 'cambio ')).join('\n\n');
      const started = performance.now();
      const diff = check(before, after);
      expect(performance.now() - started).toBeLessThan(1_000);
      expect(diff).toMatchObject({ coarse: false, changes: 300, addedWords: 300, removedWords: 300 });
    });

    it('con un límite más bajo, solo los tramos que lo superan se comparan completos', () => {
      const diff = check('corto uno\n\nlargo a b c d e f\n', 'corto dos\n\nlargo z y x w v u\n', 40);
      expect(diff.coarse).toBe(true);
      expect(notation(diff.segments)).toContain('corto [-uno-]{+dos+}');
      expect(notation(diff.segments)).toContain('[-largo a b c d e f\n-]{+largo z y x w v u\n+}');
    });
  });
});
