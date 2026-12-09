/**
 * Diff por palabras entre el contenido actual y la redacción sugerida
 * (BLOG-185). Funciones puras, sin dependencias.
 *
 * Va en dos niveles: primero compara bloques (párrafos, líneas en blanco y
 * bloques de código cercados) y después, dentro de cada tramo de bloques que
 * cambió, compara palabras. Así el costo crece con el tamaño de cada párrafo
 * cambiado, no con el del post entero, y un bloque de código nunca se parte:
 * si cambió, sale entero como quitado y el nuevo entero como agregado.
 */

export type DiffOp = 'equal' | 'insert' | 'delete';

export interface DiffSegment {
  readonly op: DiffOp;
  readonly text: string;
  /** Bloque de código cercado completo: se muestra entero y en monoespaciada. */
  readonly code: boolean;
}

export interface TextDiff {
  readonly segments: readonly DiffSegment[];
  /** Tramos cambiados: un reemplazo (quitado y agregado juntos) cuenta uno. */
  readonly changes: number;
  readonly addedWords: number;
  readonly removedWords: number;
  /** Algún tramo superó el límite y se comparó completo, sin detalle por palabras. */
  readonly coarse: boolean;
}

/**
 * Máximo de celdas de la tabla de LCS de una comparación (n × m, después de
 * quitar el prefijo y el sufijo comunes). 2 M de celdas son 4 MB con
 * Uint16Array y unos milisegundos; más allá, el tramo se compara completo.
 */
export const DEFAULT_MAX_CELLS = 2_000_000;

interface Piece {
  readonly op: DiffOp;
  readonly text: string;
  readonly code: boolean;
}

interface Unit {
  readonly text: string;
  readonly code: boolean;
}

// Apertura y cierre de un bloque cercado. Acepta cualquier sangría y prefijos
// de cita (`> `): marcar de más como código solo lo muestra entero, marcar de
// menos lo partiría.
const FENCE_OPEN = /^(?:[ \t]*>)*[ \t]*(`{3,}|~{3,})(.*)$/;
const FENCE_CLOSE = /^(?:[ \t]*>)*[ \t]*(`{3,}|~{3,})[ \t]*$/;
const BLANK_LINE = /^[ \t]*$/;
const WORD = /[\p{L}\p{M}\p{N}_]+/gu;
// Palabras, espacios (con saltos de línea) y cada signo suelto.
const TOKEN = /[\p{L}\p{M}\p{N}_]+|\s+|[^\p{L}\p{M}\p{N}_\s]/gu;

/**
 * Parte el texto en bloques: bloques de código cercados (de la valla de
 * apertura a la de cierre, o hasta el final si no cierra), párrafos (líneas
 * seguidas no vacías) y tramos de líneas en blanco. Unidos dan el texto.
 */
export function splitBlocks(text: string): Unit[] {
  const lines = text.match(/[^\n]*\n|[^\n]+$/g) ?? [];
  const units: Unit[] = [];
  let current: { text: string; kind: 'code' | 'text' | 'blank' } | null = null;
  let fence: { char: string; length: number } | null = null;

  const flush = () => {
    if (current) {
      units.push({ text: current.text, code: current.kind === 'code' });
      current = null;
    }
  };

  for (const line of lines) {
    const bare = line.endsWith('\n') ? line.slice(0, -1) : line;
    if (fence && current) {
      current.text += line;
      const close = FENCE_CLOSE.exec(bare);
      if (close && close[1][0] === fence.char && close[1].length >= fence.length) {
        fence = null;
        flush();
      }
      continue;
    }
    const open = FENCE_OPEN.exec(bare);
    // CommonMark: la info de una valla de acentos graves no lleva acentos graves.
    if (open && !(open[1][0] === '`' && open[2].includes('`'))) {
      flush();
      fence = { char: open[1][0], length: open[1].length };
      current = { text: line, kind: 'code' };
      continue;
    }
    const kind = BLANK_LINE.test(bare) ? 'blank' : 'text';
    if (current?.kind !== kind) {
      flush();
      current = { text: '', kind };
    }
    current.text += line;
  }
  flush();
  return units;
}

/** Palabras, espacios y signos; cada bloque de código es una sola pieza. */
export function tokenize(units: readonly Unit[]): Unit[] {
  return units.flatMap((unit) =>
    unit.code ? [unit] : (unit.text.match(TOKEN) ?? []).map((text) => ({ text, code: false })),
  );
}

/** Clave de comparación: un bloque de código nunca es igual a un texto igual. */
const keyOf = (unit: Unit) => (unit.code ? `\u0000${unit.text}` : unit.text);

/**
 * Subsecuencia común más larga entre dos listas de piezas. Devuelve null si
 * la tabla superaría `maxCells` celdas.
 */
function diffUnits(a: readonly Unit[], b: readonly Unit[], maxCells: number): Piece[] | null {
  const keysA = a.map(keyOf);
  const keysB = b.map(keyOf);
  let start = 0;
  while (start < a.length && start < b.length && keysA[start] === keysB[start]) {
    start++;
  }
  let endA = a.length;
  let endB = b.length;
  while (endA > start && endB > start && keysA[endA - 1] === keysB[endB - 1]) {
    endA--;
    endB--;
  }
  const n = endA - start;
  const m = endB - start;
  if (n * m > maxCells) {
    return null;
  }

  const equal = (unit: Unit): Piece => ({ op: 'equal', ...unit });
  const pieces: Piece[] = a.slice(0, start).map(equal);

  // table[i][j] = LCS de a[start+i..endA) y b[start+j..endB). La LCS no pasa
  // de min(n, m), así que Uint16Array alcanza mientras min(n, m) < 65 536.
  const width = m + 1;
  const table = Math.min(n, m) < 0xffff ? new Uint16Array((n + 1) * width) : new Uint32Array((n + 1) * width);
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      table[i * width + j] =
        keysA[start + i] === keysB[start + j]
          ? table[(i + 1) * width + j + 1] + 1
          : Math.max(table[(i + 1) * width + j], table[i * width + j + 1]);
    }
  }

  let i = 0;
  let j = 0;
  while (i < n || j < m) {
    if (i < n && j < m && keysA[start + i] === keysB[start + j]) {
      pieces.push(equal(a[start + i]));
      i++;
      j++;
    } else if (j >= m || (i < n && table[(i + 1) * width + j] >= table[i * width + j + 1])) {
      pieces.push({ op: 'delete', ...a[start + i] });
      i++;
    } else {
      pieces.push({ op: 'insert', ...b[start + j] });
      j++;
    }
  }

  pieces.push(...a.slice(endA).map(equal));
  return pieces;
}

/**
 * Un espacio igual entre dos cambios pasa a ser parte de ambos: «a b» → «x y»
 * se lee como un reemplazo, no como dos con un espacio suelto en medio.
 */
function absorbSpaces(pieces: readonly Piece[]): Piece[] {
  return pieces.flatMap((piece, index) => {
    const before = pieces[index - 1];
    const after = pieces[index + 1];
    if (
      piece.op === 'equal' &&
      !piece.code &&
      /^[ \t]+$/.test(piece.text) &&
      before &&
      after &&
      before.op !== 'equal' &&
      after.op !== 'equal'
    ) {
      return [
        { op: 'delete' as const, text: piece.text, code: false },
        { op: 'insert' as const, text: piece.text, code: false },
      ];
    }
    return [piece];
  });
}

/** Une las piezas seguidas de la misma operación y tipo. */
function merge(pieces: readonly Piece[]): Piece[] {
  const merged: Piece[] = [];
  for (const piece of pieces) {
    const last = merged.at(-1);
    if (last && last.op === piece.op && !last.code && !piece.code) {
      merged[merged.length - 1] = { ...last, text: last.text + piece.text };
    } else {
      merged.push(piece);
    }
  }
  return merged;
}

const countWords = (text: string) => text.match(WORD)?.length ?? 0;

/**
 * Agrupa cada tramo de cambios como «lo quitado, después lo agregado» y
 * cuenta los tramos y las palabras.
 */
function group(pieces: readonly Piece[], coarse: boolean): TextDiff {
  const segments: Piece[] = [];
  let changes = 0;
  let addedWords = 0;
  let removedWords = 0;
  let run: Piece[] = [];

  const flushRun = () => {
    if (run.length === 0) {
      return;
    }
    changes++;
    segments.push(...merge(run.filter((piece) => piece.op === 'delete')));
    segments.push(...merge(run.filter((piece) => piece.op === 'insert')));
    run = [];
  };

  for (const piece of absorbSpaces(pieces)) {
    if (piece.op === 'equal') {
      flushRun();
      segments.push(piece);
      continue;
    }
    if (piece.op === 'insert') {
      addedWords += countWords(piece.text);
    } else {
      removedWords += countWords(piece.text);
    }
    run.push(piece);
  }
  flushRun();

  return { segments: merge(segments), changes, addedWords, removedWords, coarse };
}

/**
 * Diff por palabras de `before` a `after`, respetando los bloques de código.
 * Unidos, los segmentos `equal` y `delete` dan `before`, y los `equal` e
 * `insert` dan `after`.
 */
export function diffText(before: string, after: string, maxCells = DEFAULT_MAX_CELLS): TextDiff {
  const blocksA = splitBlocks(before);
  const blocksB = splitBlocks(after);
  const byBlock = diffUnits(blocksA, blocksB, maxCells);
  if (byBlock === null) {
    // Miles de bloques distintos: todo quitado y todo agregado.
    return group(
      [
        ...blocksA.map((unit) => ({ op: 'delete' as const, ...unit })),
        ...blocksB.map((unit) => ({ op: 'insert' as const, ...unit })),
      ],
      true,
    );
  }

  const pieces: Piece[] = [];
  let coarse = false;
  let removed: Unit[] = [];
  let added: Unit[] = [];

  const flushRegion = () => {
    if (removed.length > 0 && added.length > 0) {
      const byWord = diffUnits(tokenize(removed), tokenize(added), maxCells);
      if (byWord) {
        pieces.push(...byWord);
      } else {
        coarse = true;
        pieces.push(...removed.map((unit) => ({ op: 'delete' as const, ...unit })));
        pieces.push(...added.map((unit) => ({ op: 'insert' as const, ...unit })));
      }
    } else {
      pieces.push(...removed.map((unit) => ({ op: 'delete' as const, ...unit })));
      pieces.push(...added.map((unit) => ({ op: 'insert' as const, ...unit })));
    }
    removed = [];
    added = [];
  };

  for (const piece of byBlock) {
    if (piece.op === 'equal') {
      flushRegion();
      pieces.push(piece);
    } else if (piece.op === 'delete') {
      removed.push(piece);
    } else {
      added.push(piece);
    }
  }
  flushRegion();

  return group(pieces, coarse);
}

/**
 * Resumen del diff en una frase: «1 cambio: 2 palabras agregadas y 1 palabra
 * quitada.». Lo leen la vista y el lector de pantalla (aria-describedby).
 */
export function diffSummary(diff: TextDiff, equalLabel = 'Sin cambios.'): string {
  if (diff.changes === 0) {
    return equalLabel;
  }
  const changes = diff.changes === 1 ? '1 cambio' : `${diff.changes} cambios`;
  const words = (count: number, word: string) =>
    `${count} ${count === 1 ? 'palabra' : 'palabras'} ${word}${count === 1 ? '' : 's'}`;
  const coarse = diff.coarse ? ' Algunos tramos son muy largos y se muestran completos.' : '';
  return `${changes}: ${words(diff.addedWords, 'agregada')} y ${words(diff.removedWords, 'quitada')}.${coarse}`;
}
