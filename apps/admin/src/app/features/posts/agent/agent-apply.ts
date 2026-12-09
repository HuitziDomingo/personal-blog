import { AgentSuggestion } from '../../../core/api/api-types';
import { POST_LIMITS } from '../post-form';

/**
 * Cómo se aplica una sugerencia del agente al formulario del editor
 * (BLOG-198). Funciones puras: reciben los campos tal como están ahora en el
 * formulario y devuelven el campo y su nuevo valor, o por qué no se aplica.
 * Nunca guardan nada: el editor solo cambia el formulario, y León guarda.
 */

/** Los campos del formulario que una sugerencia puede cambiar. */
export type AgentField = 'title' | 'excerpt' | 'content';

export type AgentFields = Record<AgentField, string>;

/** Un cambio del formulario: el campo y su valor completo nuevo. */
export interface AgentEdit {
  field: AgentField;
  value: string;
}

/** Una idea de portada que se lleva al panel de portadas, sin generar la imagen. */
export interface AgentCoverIdea {
  subject: string;
  alt: string;
}

/** Lo que el diff muestra: el tramo afectado, antes y después. */
export interface AgentPlan {
  ok: true;
  edit: AgentEdit;
  before: string;
  after: string;
}

export interface AgentBlocked {
  ok: false;
  reason: string;
}

export type AgentPlanResult = AgentPlan | AgentBlocked;

export const AGENT_FIELD_LABELS: Record<AgentField, string> = {
  title: 'el título',
  excerpt: 'el extracto',
  content: 'el contenido',
};

/** Ruta de un post en la web (apps/web/app/(es)/blog/[slug]). */
export function postPath(slug: string): string {
  return `/blog/${encodeURIComponent(slug)}`;
}

/** Cuántas veces aparece `needle` en `text`, sin solapes. */
export function occurrences(text: string, needle: string): number {
  if (needle === '') {
    return 0;
  }
  let count = 0;
  for (let at = text.indexOf(needle); at !== -1; at = text.indexOf(needle, at + needle.length)) {
    count++;
  }
  return count;
}

const FIELD_LIMITS: Partial<Record<AgentField, number>> = {
  title: POST_LIMITS.title,
  excerpt: POST_LIMITS.excerpt,
};

/**
 * Ajuste de estilo o SEO: reemplaza `before` por `after` en el campo donde
 * está. La regla segura: se aplica solo si `before` aparece **exactamente una
 * vez** sumando título, extracto y contenido. Si no aparece (León editó
 * después de lanzar el agente) o aparece más de una vez (no se sabe cuál
 * quería cambiar el agente), no se aplica y se explica por qué.
 */
export function planStyleSeo(suggestion: AgentSuggestion, fields: AgentFields): AgentPlanResult {
  const before = suggestion.before ?? '';
  const after = suggestion.after ?? '';
  if (before === '' || after === '') {
    return { ok: false, reason: 'La sugerencia no trae el texto de antes y el de después.' };
  }

  const found = (Object.keys(AGENT_FIELD_LABELS) as AgentField[])
    .map((field) => ({ field, count: occurrences(fields[field], before) }))
    .filter((item) => item.count > 0);
  const total = found.reduce((sum, item) => sum + item.count, 0);

  if (total === 0) {
    return {
      ok: false,
      reason: 'El texto de antes ya no está en el título, el extracto ni el contenido: lo cambiaste después de lanzar el agente. No se aplicó nada.',
    };
  }
  if (total > 1) {
    const where = found.map((item) => AGENT_FIELD_LABELS[item.field]).join(' y ');
    return {
      ok: false,
      reason: `El texto de antes aparece ${total} veces (en ${where}) y no se sabe cuál cambiar. No se aplicó nada: cámbialo a mano donde corresponda.`,
    };
  }

  const field = found[0].field;
  const value = fields[field].replace(before, () => after);
  const limit = FIELD_LIMITS[field];
  if (limit !== undefined && Array.from(value).length > limit) {
    return {
      ok: false,
      reason: `Con el cambio, ${AGENT_FIELD_LABELS[field]} pasaría del máximo de ${limit} caracteres. No se aplicó nada.`,
    };
  }

  return { ok: true, edit: { field, value }, before, after };
}

/**
 * Escapa el texto de un link de Markdown: los corchetes que no estén ya
 * escapados, que cerrarían el link antes de tiempo, y una barra invertida
 * final, que escaparía el `]` de cierre. Lo demás queda tal cual, para que el
 * texto se vea igual que antes de enlazarlo.
 */
export function escapeLinkText(text: string): string {
  let out = '';
  let escaped = false;
  for (const char of text) {
    if (escaped) {
      out += char;
      escaped = false;
    } else if (char === '\\') {
      out += char;
      escaped = true;
    } else {
      out += char === '[' || char === ']' ? `\\${char}` : char;
    }
  }
  return escaped ? `${out}\\` : out;
}

/** La línea de `text` que contiene la posición `at`, con su inicio. */
function lineAt(text: string, at: number): { start: number; end: number } {
  const start = text.lastIndexOf('\n', at - 1) + 1;
  const newline = text.indexOf('\n', at);
  return { start, end: newline === -1 ? text.length : newline };
}

/** Si la posición `at` cae dentro de un bloque de código cercado. */
function inFence(text: string, at: number): boolean {
  let open = false;
  for (const line of text.slice(0, lineAt(text, at).start).split('\n')) {
    if (/^ {0,3}(```|~~~)/.test(line)) {
      open = !open;
    }
  }
  return open;
}

/**
 * Enlace interno: convierte la **primera** aparición de `anchorText` en el
 * contenido en un link Markdown a `/blog/<slug>`. No se aplica si el texto ya
 * no está, si la primera aparición cae dentro de código (bloque o `código`) o
 * de otro link, o si el texto ocupa más de un párrafo: en esos casos el link
 * se pone a mano. El diff muestra la línea afectada, antes y después.
 */
export function planInternalLink(suggestion: AgentSuggestion, fields: AgentFields): AgentPlanResult {
  const anchor = suggestion.anchorText ?? '';
  const slug = suggestion.slug ?? '';
  if (anchor.trim() === '' || slug === '') {
    return { ok: false, reason: 'La sugerencia no trae el texto del link o el post enlazado.' };
  }

  const content = fields.content;
  const at = content.indexOf(anchor);
  if (at === -1) {
    return {
      ok: false,
      reason: 'El texto del link ya no está en el contenido: lo cambiaste después de lanzar el agente. No se aplicó nada.',
    };
  }
  if (/\n\s*\n/.test(anchor)) {
    return { ok: false, reason: 'El texto del link ocupa más de un párrafo. No se aplicó nada: ponlo a mano.' };
  }

  const line = lineAt(content, at);
  const prefix = content.slice(line.start, at);
  const inCode = inFence(content, at) || (prefix.match(/`/g)?.length ?? 0) % 2 === 1;
  const inLink = /\[[^\]]*$/.test(prefix) || /\]\([^)]*$/.test(prefix);
  if (inCode || inLink) {
    return {
      ok: false,
      reason: `La primera aparición del texto está dentro de ${inCode ? 'código' : 'otro link'}. No se aplicó nada: ponlo a mano donde corresponda.`,
    };
  }

  const link = `[${escapeLinkText(anchor)}](${postPath(slug)})`;
  const value = content.slice(0, at) + link + content.slice(at + anchor.length);
  // La línea (o líneas) afectadas, para que el diff no muestre el post entero.
  const end = lineAt(content, at + anchor.length).end;
  const before = content.slice(line.start, end);
  const after = value.slice(line.start, end + link.length - anchor.length);

  return { ok: true, edit: { field: 'content', value }, before, after };
}

/** El plan de una sugerencia que cambia el formulario; null para la idea de portada. */
export function planSuggestion(suggestion: AgentSuggestion, fields: AgentFields): AgentPlanResult | null {
  switch (suggestion.kind) {
    case 'style_seo':
      return planStyleSeo(suggestion, fields);
    case 'internal_link':
      return planInternalLink(suggestion, fields);
    default:
      return null;
  }
}
