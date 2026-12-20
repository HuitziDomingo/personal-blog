// @vitest-environment jsdom
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { CASTLE_IMAGE, CastleMark } from './castle-mark';

/** Ancho y alto del lienzo de un WebP extendido (chunk VP8X). */
function webpSize(webp: Buffer) {
  expect(webp.toString('ascii', 0, 4)).toBe('RIFF');
  expect(webp.toString('ascii', 8, 16)).toBe('WEBPVP8X');
  return { width: webp.readUIntLE(24, 3) + 1, height: webp.readUIntLE(27, 3) + 1 };
}

describe('CastleMark (BLOG-230)', () => {
  it('es decorativo: alt vacío y fuera del árbol de accesibilidad', () => {
    const { container } = render(<CastleMark height={48} />);
    const img = container.querySelector('img');

    expect(img?.getAttribute('alt')).toBe('');
    expect(img?.getAttribute('aria-hidden')).toBe('true');
    expect(img?.hasAttribute('tabindex')).toBe(false);
  });

  it('lleva ancho y alto fijos con la proporción del archivo', () => {
    const { container } = render(<CastleMark height={128} />);
    const img = container.querySelector('img');

    expect(img?.getAttribute('height')).toBe('128');
    expect(img?.getAttribute('width')).toBe('68');
  });

  it('carga en diferido y sin prioridad: no compite con el LCP', () => {
    const { container } = render(<CastleMark height={32} />);
    const img = container.querySelector('img');

    expect(img?.getAttribute('loading')).toBe('lazy');
    expect(img?.hasAttribute('fetchpriority')).toBe(false);
  });

  it('CASTLE_IMAGE coincide con las medidas de assets/img/castillo.webp', () => {
    const webp = readFileSync(join(__dirname, '..', 'assets/img/castillo.webp'));

    expect(webpSize(webp)).toEqual(CASTLE_IMAGE);
    // Imagen ligera: el objetivo es menos de 15 KB.
    expect(webp.length).toBeLessThan(15 * 1024);
  });
});
