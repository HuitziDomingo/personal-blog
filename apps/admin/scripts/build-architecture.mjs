#!/usr/bin/env node
// Genera los datos del diagrama de arquitectura del admin (BLOG-233, #244) a
// partir de docs/architecture.architecture.json, la misma fuente que
// `make docs-architecture`. Solo usa módulos de Node.
//
// Valida el JSON (ids únicos, conexiones y límites que apuntan a componentes
// que existen) y calcula la geometría que el SVG necesita: el viewBox, el
// rectángulo de cada límite y el trazo de cada flecha con el sitio de su
// etiqueta. El resultado se escribe en
// src/app/features/architecture/architecture.generated.ts, que no se versiona:
// los scripts start, build y test de package.json lo regeneran antes de
// compilar, así que el admin nunca muestra una copia vieja.
//
// Uso: node scripts/build-architecture.mjs [entrada.json] [salida.ts]
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const DEFAULT_INPUT = fileURLToPath(new URL('../../../docs/architecture.architecture.json', import.meta.url));
const DEFAULT_OUTPUT = fileURLToPath(
  new URL('../src/app/features/architecture/architecture.generated.ts', import.meta.url),
);

/** Margen del viewBox alrededor de todo lo dibujado. */
export const MARGIN = 24;
/** Separación entre un límite y las cajas que envuelve; arriba deja sitio a su etiqueta. */
export const BOUNDARY_PADDING = 20;
export const BOUNDARY_LABEL_SPACE = 22;

const COMPONENT_TYPES = new Set(['frontend', 'backend', 'database', 'cloud', 'security', 'messagebus', 'external']);
const VARIANTS = new Set(['default', 'emphasis', 'dashed', 'security']);

function fail(message) {
  throw new Error(`architecture.json: ${message}`);
}

function isPair(value) {
  return Array.isArray(value) && value.length === 2 && value.every((n) => Number.isFinite(n));
}

function text(value, where) {
  if (typeof value !== 'string' || value.trim() === '') {
    fail(`${where} debe ser un texto no vacío`);
  }
  return value;
}

// Tipografía del SVG, en unidades del viewBox. architecture.page.css usa los
// mismos tamaños. El ancho de un carácter es una estimación para system-ui:
// el script no puede medir texto, así que deja holgura.
export const TEXT = {
  label: { size: 14, line: 17, char: 0.6 },
  sublabel: { size: 11.5, line: 14, char: 0.56 },
  edge: { size: 11.5, line: 14, char: 0.56 },
};
/** Margen interior de las cajas y de las etiquetas de las flechas. */
const BOX_PADDING_X = 8;
const BOX_PADDING_Y = 9;
const LABEL_PADDING_X = 6;
const LABEL_PADDING_Y = 3;

// Penalizaciones al elegir el trazo y el sitio de la etiqueta de cada flecha.
const CROSSES_BOX = 1000;
const LABEL_OVER_BOX = 600;
const LABEL_OVER_LABEL = 600;
const SHARES_LINE = 150;
const LABEL_OVER_LINE = 150;
const BEND = 20;
/** Separación de un trazo en U respecto de las cajas que rodea. */
const DETOUR = 22;

const round = (n) => Math.round(n * 10) / 10;

const textWidth = (value, style) => value.length * style.size * style.char;

/**
 * Parte un texto en líneas que caben en `width`. Corta en « · », en espacios
 * y después de «/»; una palabra que no cabe va sola en su línea.
 */
export function wrap(value, style, width) {
  const tokens = value.split(/(?<= · )|(?<= )|(?<=\/)/);
  const lines = [];
  let line = '';
  for (const token of tokens) {
    const candidate = line + token;
    if (line && textWidth(candidate.trimEnd(), style) > width) {
      lines.push(line.trimEnd().replace(/ ·$/, ''));
      line = token;
    } else {
      line = candidate;
    }
  }
  if (line.trim()) {
    lines.push(line.trimEnd().replace(/ ·$/, ''));
  }
  return lines;
}

/** Las líneas de texto de una caja, centradas en vertical; crece si no caben. */
function layoutComponent(component) {
  const inner = component.width - 2 * BOX_PADDING_X;
  const label = wrap(component.label, TEXT.label, inner);
  const sublabel = component.sublabel ? wrap(component.sublabel, TEXT.sublabel, inner) : [];
  const content = label.length * TEXT.label.line + sublabel.length * TEXT.sublabel.line;
  const height = Math.max(component.height, content + 2 * BOX_PADDING_Y);
  // Línea base aproximada: 0.8 del alto de línea por debajo de su borde superior.
  let top = component.y + (height - content) / 2;
  const lines = (values, style) =>
    values.map((value) => {
      const line = { text: value, y: round(top + style.line * 0.78) };
      top += style.line;
      return line;
    });
  return { ...component, height, labelLines: lines(label, TEXT.label), sublabelLines: lines(sublabel, TEXT.sublabel) };
}

const center = (box) => [box.x + box.width / 2, box.y + box.height / 2];

function overlaps(a, b, gap = 0) {
  return a.x < b.x + b.width + gap && b.x < a.x + a.width + gap && a.y < b.y + b.height + gap && b.y < a.y + a.height + gap;
}

function segmentBox([ax, ay], [bx, by]) {
  return { x: Math.min(ax, bx), y: Math.min(ay, by), width: Math.abs(bx - ax), height: Math.abs(by - ay) };
}

/**
 * Trazos ortogonales posibles entre dos cajas: recto si se solapan en un eje;
 * si no, en L (sale por un lado y entra por arriba o abajo, o al revés) o en
 * Z (el tramo del medio va por el hueco entre las dos cajas).
 */
export function candidateRoutes(from, to) {
  const [fx, fy] = center(from);
  const [tx, ty] = center(to);
  const ox = [Math.max(from.x, to.x), Math.min(from.x + from.width, to.x + to.width)];
  const oy = [Math.max(from.y, to.y), Math.min(from.y + from.height, to.y + to.height)];
  const right = tx > fx;
  const down = ty > fy;
  const fromSideX = right ? from.x + from.width : from.x;
  const toSideX = right ? to.x : to.x + to.width;
  const fromEdgeY = down ? from.y + from.height : from.y;
  const toEdgeY = down ? to.y : to.y + to.height;
  const routes = [];
  if (ox[0] < ox[1]) {
    const x = (ox[0] + ox[1]) / 2;
    routes.push([[x, fromEdgeY], [x, toEdgeY]]);
    if (fx !== tx) {
      const y = (fromEdgeY + toEdgeY) / 2;
      routes.push([[fx, fromEdgeY], [fx, y], [tx, y], [tx, toEdgeY]]);
    }
  } else if (oy[0] < oy[1]) {
    const y = (oy[0] + oy[1]) / 2;
    routes.push([[fromSideX, y], [toSideX, y]]);
    if (fy !== ty) {
      const x = (fromSideX + toSideX) / 2;
      routes.push([[fromSideX, fy], [x, fy], [x, ty], [toSideX, ty]]);
    }
  } else {
    routes.push([[fromSideX, fy], [tx, fy], [tx, toEdgeY]]);
    routes.push([[fx, fromEdgeY], [fx, ty], [toSideX, ty]]);
    const midY = (fromEdgeY + toEdgeY) / 2;
    routes.push([[fx, fromEdgeY], [fx, midY], [tx, midY], [tx, toEdgeY]]);
    const midX = (fromSideX + toSideX) / 2;
    routes.push([[fromSideX, fy], [midX, fy], [midX, ty], [toSideX, ty]]);
  }
  // En U, por fuera de las dos cajas: para cajas muy juntas, donde la
  // etiqueta no cabe en el hueco entre ellas.
  const top = Math.min(from.y, to.y) - DETOUR;
  const bottom = Math.max(from.y + from.height, to.y + to.height) + DETOUR;
  const left = Math.min(from.x, to.x) - DETOUR;
  const rightmost = Math.max(from.x + from.width, to.x + to.width) + DETOUR;
  routes.push([[fx, from.y], [fx, top], [tx, top], [tx, to.y]]);
  routes.push([[fx, from.y + from.height], [fx, bottom], [tx, bottom], [tx, to.y + to.height]]);
  routes.push([[from.x, fy], [left, fy], [left, ty], [to.x, ty]]);
  routes.push([[from.x + from.width, fy], [rightmost, fy], [rightmost, ty], [to.x + to.width, ty]]);
  return routes;
}

function labelBox(lines, [cx, cy]) {
  const width = Math.max(...lines.map((line) => textWidth(line, TEXT.edge))) + 2 * LABEL_PADDING_X;
  const height = lines.length * TEXT.edge.line + 2 * LABEL_PADDING_Y;
  const x = round(cx - width / 2);
  const y = round(cy - height / 2);
  return {
    x,
    y,
    width: round(width),
    height: round(height),
    lines: lines.map((text, i) => ({ text, y: round(y + LABEL_PADDING_Y + TEXT.edge.line * i + TEXT.edge.line * 0.78) })),
  };
}

/**
 * Elige el trazo y el sitio de la etiqueta de una flecha: el que no atraviesa
 * otras cajas, no tapa cajas ni etiquetas ya puestas, no se monta sobre otra
 * flecha y, a igualdad, el más corto y con menos codos.
 */
export function placeConnection(from, to, lines, obstacles) {
  let best = null;
  for (const raw of candidateRoutes(from, to)) {
    const points = raw.map(([x, y]) => [round(x), round(y)]);
    let score = (points.length - 2) * BEND;
    const segments = [];
    for (let i = 1; i < points.length; i++) {
      const segment = segmentBox(points[i - 1], points[i]);
      segments.push({ a: points[i - 1], b: points[i], box: segment });
      score += segment.width + segment.height;
      for (const box of obstacles.boxes) {
        if (box !== from && box !== to && overlaps(segment, box, -1)) {
          score += CROSSES_BOX;
        }
      }
      for (const placed of obstacles.labels) {
        if (overlaps(segment, placed, -1)) {
          score += LABEL_OVER_LINE;
        }
      }
      for (const other of obstacles.segments) {
        const sameLine =
          (segment.width === 0 && other.width === 0 && Math.abs(segment.x - other.x) < 4 && overlaps(segment, other, 0)) ||
          (segment.height === 0 && other.height === 0 && Math.abs(segment.y - other.y) < 4 && overlaps(segment, other, 0));
        if (sameLine) {
          score += SHARES_LINE;
        }
      }
    }

    let label = null;
    if (lines.length > 0) {
      let bestLabel = Infinity;
      for (const { a, b, box } of segments) {
        for (const t of [0.5, 0.35, 0.65, 0.2, 0.8]) {
          const candidate = labelBox(lines, [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t]);
          let labelScore = Math.abs(t - 0.5) * 20 - (box.width + box.height) * 0.02;
          for (const other of obstacles.boxes) {
            if (overlaps(candidate, other, 2)) {
              labelScore += LABEL_OVER_BOX;
            }
          }
          for (const other of obstacles.labels) {
            if (overlaps(candidate, other, 2)) {
              labelScore += LABEL_OVER_LABEL;
            }
          }
          for (const line of obstacles.segments) {
            if (overlaps(candidate, line, -1)) {
              labelScore += LABEL_OVER_LINE;
            }
          }
          if (labelScore < bestLabel) {
            bestLabel = labelScore;
            label = candidate;
          }
        }
      }
      score += bestLabel;
    }

    if (!best || score < best.score) {
      best = { score, points, label, segments };
    }
  }
  obstacles.segments.push(...best.segments.map((s) => s.box));
  if (best.label) {
    obstacles.labels.push(best.label);
  }
  return { points: best.points, label: best.label };
}

/** Lee y valida el JSON de archify y devuelve lo que dibuja el admin. */
export function buildArchitecture(source) {
  if (source === null || typeof source !== 'object') {
    fail('no es un objeto');
  }
  const { meta = {}, components, boundaries = [], connections = [], cards = [] } = source;
  if (!Array.isArray(components) || components.length === 0) {
    fail('components debe ser una lista no vacía');
  }

  const byId = new Map();
  const outComponents = components.map((component, i) => {
    const where = `components[${i}]`;
    const id = text(component?.id, `${where}.id`);
    if (byId.has(id)) {
      fail(`el id «${id}» está repetido`);
    }
    if (!COMPONENT_TYPES.has(component.type)) {
      fail(`${where}.type «${component.type}» no es un tipo de componente`);
    }
    if (!isPair(component.pos) || !isPair(component.size)) {
      fail(`${where} necesita pos y size con dos números`);
    }
    const out = layoutComponent({
      id,
      type: component.type,
      label: text(component.label, `${where}.label`),
      sublabel: typeof component.sublabel === 'string' ? component.sublabel : '',
      x: component.pos[0],
      y: component.pos[1],
      width: component.size[0],
      height: component.size[1],
    });
    byId.set(id, out);
    return out;
  });

  const component = (id, where) => byId.get(id) ?? fail(`${where} apunta a «${id}», que no es un componente`);

  const outBoundaries = boundaries.map((boundary, i) => {
    const where = `boundaries[${i}]`;
    if (!Array.isArray(boundary?.wraps) || boundary.wraps.length === 0) {
      fail(`${where}.wraps debe ser una lista no vacía`);
    }
    const members = boundary.wraps.map((id) => component(id, `${where}.wraps`));
    const left = Math.min(...members.map((m) => m.x)) - BOUNDARY_PADDING;
    const top = Math.min(...members.map((m) => m.y)) - BOUNDARY_PADDING - BOUNDARY_LABEL_SPACE;
    const right = Math.max(...members.map((m) => m.x + m.width)) + BOUNDARY_PADDING;
    const bottom = Math.max(...members.map((m) => m.y + m.height)) + BOUNDARY_PADDING;
    return {
      label: text(boundary.label, `${where}.label`),
      wraps: members.map((m) => m.id),
      x: left,
      y: top,
      width: right - left,
      height: bottom - top,
    };
  });

  // Lo que las flechas y sus etiquetas evitan: las cajas, la etiqueta de cada
  // límite y lo que ya se colocó.
  const obstacles = {
    boxes: [...outComponents],
    labels: outBoundaries.map((b) => ({
      x: b.x,
      y: b.y,
      width: textWidth(b.label, TEXT.label) + 28,
      height: BOUNDARY_LABEL_SPACE + 6,
    })),
    segments: [],
  };

  const connectionIds = new Set();
  const outConnections = connections.map((connection, i) => {
    const where = `connections[${i}]`;
    const from = component(connection?.from, `${where}.from`);
    const to = component(connection.to, `${where}.to`);
    const id = typeof connection.id === 'string' && connection.id ? connection.id : `${from.id}-${to.id}-${i}`;
    if (connectionIds.has(id)) {
      fail(`la conexión «${id}» está repetida`);
    }
    connectionIds.add(id);
    const variant = connection.variant ?? 'default';
    if (!VARIANTS.has(variant)) {
      fail(`${where}.variant «${variant}» no es una variante de conexión`);
    }
    const label = typeof connection.label === 'string' ? connection.label : '';
    // Las etiquetas largas se parten en el « · » que ya usan como separador.
    const placed = placeConnection(from, to, label ? label.split(' · ') : [], obstacles);
    return {
      id,
      from: from.id,
      to: to.id,
      fromLabel: from.label,
      toLabel: to.label,
      label,
      variant,
      points: placed.points,
      labelBox: placed.label,
    };
  });

  const outCards = cards.map((card, i) => ({
    title: text(card?.title, `cards[${i}].title`),
    items: Array.isArray(card.items) ? card.items.map((item, j) => text(item, `cards[${i}].items[${j}]`)) : [],
  }));

  const boxes = [...outComponents, ...outBoundaries, ...obstacles.labels];
  const minX = Math.min(...boxes.map((b) => b.x)) - MARGIN;
  const minY = Math.min(...boxes.map((b) => b.y)) - MARGIN;
  const maxX = Math.max(...boxes.map((b) => b.x + b.width)) + MARGIN;
  const maxY = Math.max(...boxes.map((b) => b.y + b.height)) + MARGIN;

  return {
    title: typeof meta.title === 'string' && meta.title ? meta.title : 'Arquitectura',
    viewBox: { x: round(minX), y: round(minY), width: round(maxX - minX), height: round(maxY - minY) },
    components: outComponents,
    boundaries: outBoundaries,
    connections: outConnections,
    cards: outCards,
  };
}

/** El módulo TypeScript que importa la página. */
export function renderModule(diagram) {
  return [
    '// Generado por scripts/build-architecture.mjs desde docs/architecture.architecture.json.',
    '// No lo edites ni lo versiones: start, build y test lo regeneran (BLOG-233).',
    "import { ArchitectureDiagram } from './architecture.model';",
    '',
    `export const ARCHITECTURE: ArchitectureDiagram = ${JSON.stringify(diagram, null, 2)};`,
    '',
  ].join('\n');
}

export function main(input = DEFAULT_INPUT, output = DEFAULT_OUTPUT) {
  const diagram = buildArchitecture(JSON.parse(readFileSync(input, 'utf8')));
  mkdirSync(dirname(output), { recursive: true });
  writeFileSync(output, renderModule(diagram));
  return diagram;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  try {
    const [input, output] = process.argv.slice(2);
    const diagram = main(input, output);
    console.log(
      `architecture.generated.ts: ${diagram.components.length} componentes, ${diagram.connections.length} conexiones`,
    );
  } catch (error) {
    console.error(error instanceof Error ? error.message : error);
    process.exit(1);
  }
}
