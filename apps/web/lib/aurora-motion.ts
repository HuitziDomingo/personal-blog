import { AURORA_INTENSITIES, type AuroraIntensity } from './aurora';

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

/** La aurora se congela con la pestaña oculta o con la capa fuera de la pantalla. */
export function shouldPause({ hidden, onScreen }: { hidden: boolean; onScreen: boolean }): boolean {
  return hidden || !onScreen;
}
