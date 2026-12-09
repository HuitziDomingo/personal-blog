import { AgentBudget, AgentCutReason, AgentRun, AgentRunStatus, AgentStep, AgentUsage } from '../../../core/api/api-types';
import { formatWait } from '../../../core/http/problem-messages';

/** Tono de un estado: el mismo juego de colores que el veredicto de la moderación. */
export type AgentTone = 'approve' | 'review' | 'reject' | 'neutral';

export const AGENT_STATUS_LABELS: Record<AgentRunStatus, string> = {
  running: 'En curso',
  done: 'Terminada',
  cut: 'Cortada por el presupuesto',
  provider_unavailable: 'Gemini no respondió',
  quota_exhausted: 'Cuota de Gemini agotada',
  failed: 'Falló',
};

export const AGENT_STATUS_TONES: Record<AgentRunStatus, AgentTone> = {
  running: 'neutral',
  done: 'approve',
  cut: 'review',
  provider_unavailable: 'reject',
  quota_exhausted: 'reject',
  failed: 'reject',
};

/** Qué límite cortó la ejecución, dicho como «el límite de …». */
const CUT_REASONS: Record<AgentCutReason, (budget: AgentBudget) => string> = {
  turns: (budget) => `vueltas del modelo (${formatCount(budget.maxTurns)})`,
  tool_calls: (budget) => `llamadas a herramientas (${formatCount(budget.maxToolCalls)})`,
  input_tokens: (budget) => `tokens de entrada (${formatCount(budget.maxInputTokens)})`,
  output_tokens: (budget) => `tokens de salida (${formatCount(budget.maxOutputTokens)})`,
  time: (budget) => `tiempo total (${formatDuration(budget.maxDurationMs)})`,
};

export interface AgentOutcome {
  tone: AgentTone;
  title: string;
  detail: string;
}

const NUMBER = new Intl.NumberFormat('es-MX');
const TIME = new Intl.DateTimeFormat('es-MX', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
const DATE_TIME = new Intl.DateTimeFormat('es-MX', { dateStyle: 'medium', timeStyle: 'short' });
const SECONDS = new Intl.NumberFormat('es-MX', { maximumFractionDigits: 1 });

export function formatCount(value: number): string {
  return NUMBER.format(value);
}

/** 850 ms, 4.2 s o 1 min 12 s. */
export function formatDuration(ms: number): string {
  if (ms < 1000) {
    return `${Math.round(ms)} ms`;
  }
  if (ms < 60_000) {
    return `${SECONDS.format(ms / 1000)} s`;
  }
  const totalSeconds = Math.round(ms / 1000);
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;

  return seconds === 0 ? `${minutes} min` : `${minutes} min ${seconds} s`;
}

/** Fecha y hora en la zona horaria del navegador. */
export function formatRunDate(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : DATE_TIME.format(date);
}

export function suggestionCountLabel(count: number): string {
  return count === 1 ? '1 sugerencia' : `${formatCount(count)} sugerencias`;
}

/**
 * Por qué terminó la ejecución, en lenguaje claro (ADR-035, punto 6). El
 * texto de la API (el resumen, la traza) no entra aquí: solo el estado, el
 * motivo del corte y la espera, que son enums y números del contrato.
 */
export function runOutcome(run: Pick<AgentRun, 'status' | 'cutReason' | 'budget' | 'retryAfterSeconds' | 'startedAt' | 'finishedAt'>, suggestions: number): AgentOutcome {
  const tone = AGENT_STATUS_TONES[run.status];
  switch (run.status) {
    case 'done':
      return {
        tone,
        title: 'Revisión terminada',
        detail:
          suggestions === 0
            ? 'El agente terminó sin sugerencias para este borrador.'
            : `El agente terminó con ${suggestionCountLabel(suggestions)}. Revísalas abajo: no se aplicó nada.`,
      };
    case 'cut': {
      const reason = run.cutReason ? `al límite de ${CUT_REASONS[run.cutReason](run.budget)}` : 'a un límite del presupuesto';
      const kept =
        suggestions === 0
          ? 'No alcanzó a validar ninguna sugerencia, pero la traza muestra hasta dónde llegó.'
          : suggestions === 1
            ? 'Se queda la sugerencia que alcanzó a validar.'
            : `Se quedan las ${suggestionCountLabel(suggestions)} que alcanzó a validar.`;
      return { tone, title: 'Revisión cortada', detail: `El agente se detuvo al llegar ${reason}. ${kept}` };
    }
    case 'provider_unavailable':
      return {
        tone,
        title: 'Gemini no respondió',
        detail:
          'Gemini no respondió ni después de los reintentos. La traza muestra hasta dónde llegó. Suele ser pasajero: vuelve a lanzar la revisión en unos minutos.',
      };
    case 'quota_exhausted':
      return { tone, title: 'Se agotó la cuota de Gemini', detail: quotaDetail(run) };
    case 'failed':
      return {
        tone,
        title: 'La revisión falló',
        detail: 'La ejecución terminó por un error inesperado. Inténtalo de nuevo; si se repite, revisa los logs de la API.',
      };
    case 'running':
      return {
        tone,
        title: 'Ejecución sin terminar',
        detail: 'La ejecución sigue en curso o se interrumpió antes de terminar. Se muestran los pasos que lleva.',
      };
  }
}

function quotaDetail(run: Pick<AgentRun, 'retryAfterSeconds' | 'startedAt' | 'finishedAt'>): string {
  const seconds = run.retryAfterSeconds;
  const since = new Date(run.finishedAt ?? run.startedAt);
  if (!seconds || Number.isNaN(since.getTime())) {
    return 'Gemini respondió que no queda cuota y no dijo cuándo volver. Inténtalo más tarde.';
  }

  const retryAt = new Date(since.getTime() + seconds * 1000);
  return `Gemini pidió esperar ${formatWait(seconds)}: inténtalo después de las ${TIME.format(retryAt)}.`;
}

export interface UsageRow {
  label: string;
  used: number;
  max: number;
  text: string;
  /** Proporción usada, de 0 a 100, para la barra. */
  percent: number;
}

/** Consumo frente al presupuesto (ADR-035, punto 4). */
export function usageRows(usage: AgentUsage, budget: AgentBudget): UsageRow[] {
  const row = (label: string, used: number, max: number, format: (value: number) => string): UsageRow => ({
    label,
    used,
    max,
    text: `${format(used)} de ${format(max)}`,
    percent: max > 0 ? Math.min(100, Math.round((used / max) * 100)) : 0,
  });

  return [
    row('Vueltas del modelo', usage.turns, budget.maxTurns, formatCount),
    row('Llamadas a herramientas', usage.toolCalls, budget.maxToolCalls, formatCount),
    row('Tokens de entrada', usage.inputTokens, budget.maxInputTokens, formatCount),
    row('Tokens de salida', usage.outputTokens, budget.maxOutputTokens, formatCount),
    row('Tiempo', usage.durationMs, budget.maxDurationMs, formatDuration),
  ];
}

/** Una línea con el consumo, para la lista de ejecuciones. */
export function usageLine(usage: AgentUsage): string {
  const turns = usage.turns === 1 ? '1 vuelta' : `${formatCount(usage.turns)} vueltas`;
  const tools = usage.toolCalls === 1 ? '1 herramienta' : `${formatCount(usage.toolCalls)} herramientas`;
  const tokens = `${formatCount(usage.inputTokens + usage.outputTokens)} tokens`;

  return `${turns}, ${tools}, ${tokens}, ${formatDuration(usage.durationMs)}`;
}

const MAX_ARG_VALUE = 80;
const MAX_ARGS = 240;

/**
 * Los argumentos de una herramienta en una línea: `clave: valor; …`. La API
 * los recorta a 500 caracteres, así que pueden no ser JSON válido: entonces
 * se muestra el texto recortado. Siempre es texto, nunca HTML.
 */
export function summarizeArgs(args: string | undefined): string {
  if (!args || args.trim() === '' || args.trim() === '{}') {
    return 'sin argumentos';
  }

  try {
    const parsed: unknown = JSON.parse(args);
    if (typeof parsed === 'object' && parsed !== null && !Array.isArray(parsed)) {
      const parts = Object.entries(parsed).map(([key, value]) => `${key}: ${clip(stringify(value), MAX_ARG_VALUE)}`);
      return clip(parts.join('; '), MAX_ARGS);
    }
  } catch {
    // Recortado por la API: se muestra tal cual.
  }

  return clip(args, MAX_ARGS);
}

function stringify(value: unknown): string {
  if (typeof value === 'string') {
    return `«${value}»`;
  }
  return JSON.stringify(value) ?? String(value);
}

function clip(text: string, max: number): string {
  const chars = Array.from(text);
  return chars.length <= max ? text : `${chars.slice(0, max - 1).join('')}…`;
}

/** Lo que la traza señala de un paso: rechazado, con error o recortado. */
export interface StepFlag {
  tone: AgentTone;
  label: string;
  detail?: string;
}

export function stepFlags(step: AgentStep): StepFlag[] {
  const flags: StepFlag[] = [];
  if (step.rejected) {
    flags.push({ tone: 'reject', label: 'Rechazado por el orquestador', detail: step.rejected });
  }
  if (step.error) {
    flags.push({ tone: 'reject', label: 'Error', detail: step.error });
  }
  if (step.truncated) {
    flags.push({ tone: 'review', label: 'Resultado recortado antes de llegar al modelo' });
  }
  return flags;
}

/** «Modelo», «Turno de cierre» o el nombre de la herramienta. */
export function stepTitle(step: AgentStep): string {
  if (step.kind === 'tool') {
    return `Herramienta ${step.tool ?? 'desconocida'}`;
  }
  return step.closing ? 'Modelo, turno de cierre' : 'Modelo';
}
