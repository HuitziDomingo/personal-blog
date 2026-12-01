import {
  AURORA_INTENSITIES,
  AURORA_INTENSITY_DEFAULT,
  AURORA_START_PHASE,
  amplitudeFor,
  type AuroraBlob,
  type AuroraIntensity,
} from './aurora';

/**
 * Interruptor de desarrollo de la intensidad de la aurora (BLOG-165):
 * `?aurora=viva` o `?aurora=tranquila`. Devuelve null en producción, con otro
 * valor o sin el parámetro: entonces vale la intensidad por defecto del CSS.
 */
export function devIntensity(search: string, nodeEnv: string | undefined): AuroraIntensity | null {
  if (nodeEnv === 'production') return null;
  const value = new URLSearchParams(search).get('aurora');

  return value !== null && Object.hasOwn(AURORA_INTENSITIES, value) ? (value as AuroraIntensity) : null;
}

/**
 * La aurora se congela solo con la pestaña oculta (BLOG-168). Es una capa
 * fija que siempre cubre la pantalla: no se pausa por estar «fuera» de ella.
 */
export function shouldPause({ hidden }: { hidden: boolean }): boolean {
  return hidden;
}

/** La curva `ease-in-out` de CSS, `cubic-bezier(0.42, 0, 0.58, 1)`, resuelta por bisección. */
export function easeInOut(p: number): number {
  const bezier = (s: number, p1: number, p2: number) => 3 * (1 - s) ** 2 * s * p1 + 3 * (1 - s) * s * s * p2 + s ** 3;
  let lo = 0;
  let hi = 1;
  for (let i = 0; i < 40; i++) {
    const mid = (lo + hi) / 2;
    if (bezier(mid, 0.42, 0.58) < p) lo = mid;
    else hi = mid;
  }

  return bezier((lo + hi) / 2, 0, 1);
}

/**
 * Progreso (0–1, ya con ease-in-out) a los `t` s de una animación
 * `infinite alternate` de ida `duration` s que arranca en la fracción `phase`
 * de su ida (el `animation-delay` negativo).
 */
export function progressAt(t: number, duration: number, phase = AURORA_START_PHASE): number {
  const cycle = (t / duration + phase) % 2;

  return easeInOut(cycle <= 1 ? cycle : 2 - cycle);
}

/**
 * Cuánto se ha desplazado, en px, el centro de la mancha en x y en y entre la
 * carga y los `t` s, en una pantalla de w × h px. Es lo que el CSS de
 * theme/system.ts hace con los datos de lib/aurora.ts: el test de que el
 * movimiento se nota (BLOG-168) lo mide aquí.
 */
export function driftTravel(
  blob: AuroraBlob,
  t: number,
  w: number,
  h: number,
  intensity: AuroraIntensity = AURORA_INTENSITY_DEFAULT,
  phase = AURORA_START_PHASE,
): { x: number; y: number } {
  const k = amplitudeFor(intensity, w);
  const span = (range: readonly [number, number], unit: number) => k * (range[1] - range[0]) * unit;
  const moved = (duration: number) => Math.abs(progressAt(t, duration, phase) - progressAt(0, duration, phase));

  return {
    x: span(blob.drift.x, w / 100) * moved(blob.durations.x),
    y: span(blob.drift.y, h / 100) * moved(blob.durations.y),
  };
}
