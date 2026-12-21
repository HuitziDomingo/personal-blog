// Casos de build-architecture.mjs con el runner de Node (node --test).
import assert from 'node:assert/strict';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { after, test } from 'node:test';
import { fileURLToPath } from 'node:url';

import {
  BOUNDARY_LABEL_SPACE,
  BOUNDARY_PADDING,
  buildArchitecture,
  candidateRoutes,
  main,
  MARGIN,
  placeConnection,
  renderModule,
  TEXT,
  wrap,
} from './build-architecture.mjs';

const REAL_JSON = fileURLToPath(new URL('../../../docs/architecture.architecture.json', import.meta.url));
const dir = mkdtempSync(join(tmpdir(), 'build-architecture-'));
after(() => rmSync(dir, { recursive: true, force: true }));

const box = (id, x, y, extra = {}) => ({ id, type: 'backend', label: id.toUpperCase(), pos: [x, y], size: [100, 50], ...extra });

function source(overrides = {}) {
  return {
    meta: { title: 'Prueba' },
    components: [box('a', 0, 0, { sublabel: 'sub a' }), box('b', 200, 0), box('c', 0, 200), box('d', 300, 300)],
    boundaries: [{ label: 'API', wraps: ['a', 'b'] }],
    connections: [
      { id: 'a-b', from: 'a', to: 'b', label: 'llama · lee', variant: 'emphasis' },
      { from: 'a', to: 'c', label: 'baja' },
      { from: 'a', to: 'd' },
    ],
    cards: [{ title: 'Nota', items: ['uno', 'dos'] }],
    ...overrides,
  };
}

test('el JSON real del repo se convierte sin errores y conserva todo', () => {
  const json = JSON.parse(readFileSync(REAL_JSON, 'utf8'));
  const output = join(dir, 'real.generated.ts');
  const diagram = main(REAL_JSON, output);

  assert.deepEqual(
    diagram.components.map((c) => c.id),
    json.components.map((c) => c.id),
  );
  assert.deepEqual(
    diagram.connections.map((c) => [c.from, c.to, c.label]),
    json.connections.map((c) => [c.from, c.to, c.label ?? '']),
  );
  assert.equal(diagram.cards.length, json.cards.length);
  assert.equal(diagram.boundaries.length, json.boundaries.length);
  assert.equal(readFileSync(output, 'utf8'), renderModule(diagram));
});

test('copia los componentes con su posición y tamaño, y parte sus textos en líneas', () => {
  const { components, title } = buildArchitecture(source());

  assert.equal(title, 'Prueba');
  const [a, b] = components;
  assert.deepEqual(
    { id: a.id, type: a.type, label: a.label, sublabel: a.sublabel, x: a.x, y: a.y, width: a.width, height: a.height },
    { id: 'a', type: 'backend', label: 'A', sublabel: 'sub a', x: 0, y: 0, width: 100, height: 50 },
  );
  assert.deepEqual(a.labelLines.map((l) => l.text), ['A']);
  assert.deepEqual(a.sublabelLines.map((l) => l.text), ['sub a']);
  assert.ok(a.labelLines[0].y < a.sublabelLines[0].y);
  assert.ok(a.labelLines[0].y > 0 && a.sublabelLines[0].y < 50);
  assert.equal(b.sublabel, '');
  assert.deepEqual(b.sublabelLines, []);
});

test('una caja crece hacia abajo si su texto no cabe', () => {
  const long = box('a', 0, 0, { sublabel: 'uno · dos · tres · cuatro · cinco · seis · siete · ocho' });
  const [a] = buildArchitecture(source({ components: [long], boundaries: [], connections: [] })).components;

  assert.ok(a.sublabelLines.length > 2);
  assert.ok(a.height > 50);
  assert.ok(a.sublabelLines.at(-1).y < a.y + a.height);
});

test('wrap corta en « · », espacios y «/», sin pasarse del ancho', () => {
  const width = 100;
  const lines = wrap('asistente · moderación · embeddings', TEXT.sublabel, width);

  assert.deepEqual(lines, ['asistente', 'moderación', 'embeddings']);
  assert.deepEqual(wrap('assistant/gemini', TEXT.label, 100), ['assistant/', 'gemini']);
  assert.deepEqual(wrap('corto', TEXT.label, 100), ['corto']);
});

test('el límite envuelve a sus miembros con margen y sitio para la etiqueta', () => {
  const [boundary] = buildArchitecture(source()).boundaries;

  assert.deepEqual(boundary, {
    label: 'API',
    wraps: ['a', 'b'],
    x: -BOUNDARY_PADDING,
    y: -BOUNDARY_PADDING - BOUNDARY_LABEL_SPACE,
    width: 300 + 2 * BOUNDARY_PADDING,
    height: 50 + 2 * BOUNDARY_PADDING + BOUNDARY_LABEL_SPACE,
  });
});

test('el viewBox abarca cajas, límites y etiquetas, con margen', () => {
  const diagram = buildArchitecture(source());
  const { viewBox } = diagram;
  const inside = (b) =>
    b.x >= viewBox.x + MARGIN - 0.1 &&
    b.y >= viewBox.y + MARGIN - 0.1 &&
    b.x + b.width <= viewBox.x + viewBox.width - MARGIN + 0.1 &&
    b.y + b.height <= viewBox.y + viewBox.height - MARGIN + 0.1;

  for (const b of [...diagram.components, ...diagram.boundaries, ...diagram.connections.map((c) => c.labelBox).filter(Boolean)]) {
    assert.ok(inside(b), JSON.stringify(b));
  }
});

test('las conexiones llevan los nombres de sus extremos, la variante y la etiqueta partida en « · »', () => {
  const [ab, ac, ad] = buildArchitecture(source()).connections;

  assert.equal(ab.id, 'a-b');
  assert.equal(ab.fromLabel, 'A');
  assert.equal(ab.toLabel, 'B');
  assert.equal(ab.variant, 'emphasis');
  assert.deepEqual(ab.labelBox.lines.map((l) => l.text), ['llama', 'lee']);
  assert.equal(ac.variant, 'default');
  assert.equal(ac.id, 'a-c-1');
  assert.equal(ad.labelBox, null);
});

const A = { x: 0, y: 0, width: 100, height: 50 };
const B = { x: 200, y: 0, width: 100, height: 50 };
const C = { x: 0, y: 200, width: 100, height: 50 };
const D = { x: 300, y: 300, width: 100, height: 50 };
const empty = () => ({ boxes: [A, B, C, D], labels: [], segments: [] });

test('placeConnection: en la misma fila es una línea horizontal entre los lados', () => {
  assert.deepEqual(placeConnection(A, B, [], empty()).points, [[100, 25], [200, 25]]);
  assert.deepEqual(placeConnection(B, A, [], empty()).points, [[200, 25], [100, 25]]);
});

test('placeConnection: en la misma columna es una línea vertical', () => {
  assert.deepEqual(placeConnection(A, C, [], empty()).points, [[50, 50], [50, 200]]);
});

test('placeConnection: en diagonal hace un codo o una Z, el trazo más corto', () => {
  const { points } = placeConnection(A, D, [], { boxes: [A, D], labels: [], segments: [] });

  // Z por el hueco vertical entre las dos: 100 + 300 + 100.
  assert.deepEqual(points, [[100, 25], [200, 25], [200, 325], [300, 325]]);
});

test('placeConnection: rodea una caja que está en medio', () => {
  const middle = { x: 120, y: 0, width: 40, height: 50 };
  const obstacles = { boxes: [A, B, middle], labels: [], segments: [] };
  const { points } = placeConnection(A, B, [], obstacles);

  for (let i = 1; i < points.length; i++) {
    const [ax, ay] = points[i - 1];
    const [bx, by] = points[i];
    const crosses = Math.min(ax, bx) < 160 && Math.max(ax, bx) > 120 && Math.min(ay, by) < 50 && Math.max(ay, by) > 0;
    assert.equal(crosses, false, JSON.stringify(points));
  }
});

test('placeConnection: la etiqueta no tapa las cajas y queda registrada para las siguientes', () => {
  const obstacles = empty();
  const { label } = placeConnection(A, C, ['etiqueta'], obstacles);

  for (const other of [A, C]) {
    const overlaps = label.x < other.x + other.width && other.x < label.x + label.width && label.y < other.y + other.height && other.y < label.y + label.height;
    assert.equal(overlaps, false);
  }
  assert.deepEqual(obstacles.labels, [label]);
  assert.ok(obstacles.segments.length > 0);
});

test('candidateRoutes: todos los trazos van del borde del origen al borde del destino', () => {
  const onEdge = ([x, y], b) =>
    ((x === b.x || x === b.x + b.width) && y >= b.y && y <= b.y + b.height) ||
    ((y === b.y || y === b.y + b.height) && x >= b.x && x <= b.x + b.width);
  for (const [from, to] of [[A, B], [A, C], [A, D], [D, A]]) {
    for (const route of candidateRoutes(from, to)) {
      assert.ok(onEdge(route[0], from) && onEdge(route.at(-1), to), JSON.stringify(route));
    }
  }
});

test('falla si una conexión apunta a un componente que no existe', () => {
  assert.throws(
    () => buildArchitecture(source({ connections: [{ from: 'a', to: 'z' }] })),
    /connections\[0\]\.to apunta a «z»/,
  );
});

test('falla si un límite envuelve un componente que no existe', () => {
  assert.throws(() => buildArchitecture(source({ boundaries: [{ label: 'X', wraps: ['a', 'z'] }] })), /boundaries\[0\]\.wraps/);
});

test('falla con ids repetidos, tipos o variantes desconocidos y geometría incompleta', () => {
  assert.throws(() => buildArchitecture(source({ components: [box('a', 0, 0), box('a', 1, 1)] })), /repetido/);
  assert.throws(() => buildArchitecture(source({ components: [box('a', 0, 0, { type: 'nube' })] })), /tipo de componente/);
  assert.throws(() => buildArchitecture(source({ components: [box('a', 0, 0, { size: [1] })] })), /pos y size/);
  assert.throws(
    () => buildArchitecture(source({ connections: [{ from: 'a', to: 'b', variant: 'rojo' }] })),
    /variante de conexión/,
  );
  assert.throws(() => buildArchitecture(source({ components: [] })), /lista no vacía/);
});

test('el módulo generado avisa que no se edita y tipa los datos', () => {
  const module = renderModule(buildArchitecture(source()));

  assert.match(module, /^\/\/ Generado por scripts\/build-architecture\.mjs/);
  assert.match(module, /import \{ ArchitectureDiagram \} from '\.\/architecture\.model';/);
  assert.match(module, /export const ARCHITECTURE: ArchitectureDiagram = \{/);
});
