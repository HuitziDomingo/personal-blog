import { describe, expect, it } from 'vitest';

import { clampView, MAX_SCALE, RESTING_VIEW, swipeOf, zoomAt } from './pinch-zoom';

const image = { width: 300, height: 200 };
const screen = { width: 360, height: 600 };

describe('zoomAt', () => {
  it('deja quieto el punto entre los dedos', () => {
    const point = { x: 50, y: -20 };
    const view = zoomAt(RESTING_VIEW, 2, point);

    // El punto de la imagen que estaba en (50, -20) sigue ahí.
    expect({ x: 50 * view.scale + view.x, y: -20 * view.scale + view.y }).toEqual(point);
  });

  it('sigue a los dedos si se mueven juntos', () => {
    expect(zoomAt({ scale: 2, x: 10, y: 0 }, 2, { x: 0, y: 0 }, { x: 15, y: 5 })).toEqual({ scale: 2, x: 25, y: 5 });
  });

  it('no pasa de los límites de escala', () => {
    expect(zoomAt(RESTING_VIEW, 50, { x: 0, y: 0 }).scale).toBe(MAX_SCALE);
    expect(zoomAt(RESTING_VIEW, 0.2, { x: 0, y: 0 }).scale).toBe(1);
  });
});

describe('clampView', () => {
  it('sin zoom, centrada', () => {
    expect(clampView({ scale: 1, x: 80, y: -40 }, image, screen)).toEqual({ scale: 1, x: 0, y: -0 });
  });

  it('con zoom, solo se mueve lo que sobresale', () => {
    // A 2×, 600 × 400: sobresale 120 px por lado a lo ancho y nada a lo alto.
    expect(clampView({ scale: 2, x: 500, y: 90 }, image, screen)).toEqual({ scale: 2, x: 120, y: 0 });
  });
});

describe('swipeOf', () => {
  it.each([
    [80, 10, 'previous'],
    [-80, 10, 'next'],
    [10, 90, 'close'],
    [10, -90, 'close'],
    [30, 30, null],
  ])('(%i, %i) → %s', (dx, dy, expected) => {
    expect(swipeOf(dx, dy)).toBe(expected);
  });
});
