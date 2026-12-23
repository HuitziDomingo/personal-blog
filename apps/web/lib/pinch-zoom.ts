export interface Point {
  x: number;
  y: number;
}

/** Escala y desplazamiento en px de una imagen, desde su centro. */
export interface View extends Point {
  scale: number;
}

export interface Size {
  width: number;
  height: number;
}

export const MIN_SCALE = 1;
export const MAX_SCALE = 4;
/** La escala del doble toque. */
export const TAP_SCALE = 2.5;
export const RESTING_VIEW: View = { scale: 1, x: 0, y: 0 };

/** Px que se arrastra la imagen, sin zoom, para pasar a otra o cerrar. */
export const SWIPE_PX = 60;

const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value));

/**
 * Limita la vista: la escala entre MIN_SCALE y MAX_SCALE, y el desplazamiento
 * a lo que la imagen sobresale de la pantalla, para que no se pierda fuera.
 */
export function clampView(view: View, image: Size, screen: Size): View {
  const scale = clamp(view.scale, MIN_SCALE, MAX_SCALE);
  const maxX = Math.max(0, (image.width * scale - screen.width) / 2);
  const maxY = Math.max(0, (image.height * scale - screen.height) / 2);

  return { scale, x: clamp(view.x, -maxX, maxX), y: clamp(view.y, -maxY, maxY) };
}

/**
 * Cambia la escala dejando quieto el punto `from` de la imagen y llevándolo a
 * `to` (los dos medidos desde el centro): el punto medio de los dedos antes y
 * después de moverlos.
 */
export function zoomAt(view: View, scale: number, from: Point, to: Point = from): View {
  const next = clamp(scale, MIN_SCALE, MAX_SCALE);
  const ratio = next / view.scale;

  return { scale: next, x: to.x - (from.x - view.x) * ratio, y: to.y - (from.y - view.y) * ratio };
}

export const distance = (a: Point, b: Point) => Math.hypot(a.x - b.x, a.y - b.y);
export const midpoint = (a: Point, b: Point): Point => ({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 });

export type Swipe = 'previous' | 'next' | 'close';

/** Qué pide un arrastre sin zoom: a los lados, otra imagen; hacia arriba o abajo, cerrar. */
export function swipeOf(dx: number, dy: number): Swipe | null {
  if (Math.max(Math.abs(dx), Math.abs(dy)) < SWIPE_PX) {
    return null;
  }
  if (Math.abs(dy) > Math.abs(dx)) {
    return 'close';
  }

  return dx > 0 ? 'previous' : 'next';
}
