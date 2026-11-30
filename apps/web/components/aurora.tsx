import type { CSSProperties } from 'react';

import { AURORA_BLOBS, type AuroraBlob } from '@/lib/aurora';

import { AuroraLayer } from './aurora-layer';

function rgb(hex: string): string {
  return [1, 3, 5].map((i) => Number.parseInt(hex.slice(i, i + 2), 16)).join(' ');
}

function blobStyle(blob: AuroraBlob): CSSProperties {
  const size = `min(${String(blob.size)}vw, ${String(blob.maxSizeVh)}vh)`;

  return {
    width: size,
    height: size,
    left: `calc(${String(blob.x)}vw - ${size} / 2)`,
    top: `calc(${String(blob.y)}vh - ${size} / 2)`,
    // Variables que leen los gradientes (por modo y ancho) y las animaciones.
    '--aurora-alpha-light': String(blob.alpha.light),
    '--aurora-alpha-dark': String(blob.alpha.dark),
    '--aurora-alpha-mobile-light': String(blob.alpha.mobileLight),
    '--aurora-alpha-mobile-dark': String(blob.alpha.mobileDark),
    '--aurora-tone-light': rgb(blob.tone.light),
    '--aurora-tone-dark': rgb(blob.tone.dark),
    '--aurora-x0': `${String(blob.drift.x[0])}vw`,
    '--aurora-x1': `${String(blob.drift.x[1])}vw`,
    '--aurora-y0': `${String(blob.drift.y[0])}vh`,
    '--aurora-y1': `${String(blob.drift.y[1])}vh`,
    '--aurora-dur-x': `${String(blob.durations.x)}s`,
    '--aurora-dur-y': `${String(blob.durations.y)}s`,
    '--aurora-dur-breath': `${String(blob.durations.breath)}s`,
    '--aurora-dur-turn': `${String(blob.durations.turn)}s`,
    '--aurora-breath': String(blob.breath),
    '--aurora-turn': `${String(blob.turn)}deg`,
  } as CSSProperties;
}

/**
 * Fondo «aurora» (BLOG-142, BLOG-150, BLOG-151, BLOG-165), detrás de todo el
 * contenido. Las manchas se pintan en el servidor, con HTML y CSS: los
 * estilos y las animaciones están en `.aurora` de theme/system.ts y los datos
 * en lib/aurora.ts. El resplandor superior y el grano son sus ::before y
 * ::after (BLOG-156). Las manchas sin `mobile` llevan `data-desktop` y no se
 * pintan en móvil. Cada mancha es un envoltorio con la mancha pintada
 * dentro: el primero deriva en x y la segunda en y, con otra duración. AuroraLayer solo pausa el movimiento y lee el interruptor
 * de desarrollo. Decorativo: oculto para los lectores de pantalla.
 */
export function Aurora() {
  return (
    <AuroraLayer>
      {AURORA_BLOBS.map((blob) => (
        <span key={blob.name} style={blobStyle(blob)} {...(blob.mobile ? {} : { 'data-desktop': '' })}>
          <span />
        </span>
      ))}
    </AuroraLayer>
  );
}
