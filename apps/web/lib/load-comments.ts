import { unstable_rethrow } from 'next/navigation';

import type { PublicCommentPage } from './api';

/**
 * Los comentarios aprobados, o null si no se pudieron cargar por cualquier
 * motivo: API caída, un 5xx, un 429 o una respuesta que no es JSON (una página
 * de error de un proxy). Un fallo de los comentarios nunca tira la página del
 * post (ADR-022). Solo deja pasar los errores internos de Next (`notFound`,
 * `redirect`, la detección de rutas dinámicas), que no son fallos.
 */
export async function loadApprovedComments(
  load: () => Promise<PublicCommentPage>,
  rethrow: (error: unknown) => void = unstable_rethrow,
): Promise<PublicCommentPage | null> {
  try {
    return await load();
  } catch (error) {
    rethrow(error);
    console.warn('comments unavailable:', error instanceof Error ? error.message : 'unknown error');

    return null;
  }
}
