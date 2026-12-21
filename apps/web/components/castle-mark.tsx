import Image from 'next/image';
import type { CSSProperties } from 'react';

import castillo from '@/assets/img/castillo.webp';

/** Medidas de assets/img/castillo.webp (`node scripts/build-castle-image.mjs`). */
export const CASTLE_IMAGE = { width: 135, height: 256 } as const;

/**
 * El castillo de la isla como adorno (BLOG-230, #245): el estado vacío de la
 * portada. El blog no lo lleva en ningún lado, ni en `/blog` ni en los posts
 * (BLOG-239, BLOG-245), y el footer va sin firma (BLOG-245).
 *
 * - Decorativo: `alt=""` y `aria-hidden`, fuera del árbol de accesibilidad.
 * - Ancho y alto fijos (el ancho sale de la proporción del archivo), así que
 *   el navegador reserva su caja antes de cargarlo: sin CLS.
 * - `loading="lazy"` y sin `preload` ni `fetchPriority`: no compite con el
 *   LCP. Los usos son chicos (el mayor mide 64 px de alto) para que
 *   nunca sea el elemento más grande de la pantalla.
 */
export function CastleMark({ height, style }: { height: number; style?: CSSProperties }) {
  const width = Math.round((height * CASTLE_IMAGE.width) / CASTLE_IMAGE.height);

  return (
    <Image
      src={castillo}
      alt=""
      aria-hidden="true"
      width={width}
      height={height}
      loading="lazy"
      draggable={false}
      style={{ flexShrink: 0, userSelect: 'none', ...style }}
    />
  );
}
