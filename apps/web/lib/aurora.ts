/**
 * Fondo «aurora» de la web (BLOG-142; v2 viva en BLOG-150, ajustada en
 * BLOG-151; v3 en BLOG-156; más movimiento en BLOG-165): cinco manchas de
 * color abajo y a los costados (tres en móvil) que derivan despacio. Los datos
 * viven aquí, sin React ni CSS, para que el test de contraste mida
 * exactamente lo que se pinta.
 *
 * - Cada mancha es un `radial-gradient(closest-side, …)`: ya nace borrosa,
 *   sin `filter`. Su opacidad cae del centro (`alpha`) al borde (0) con la
 *   curva `falloff`, en `FALLOFF` paradas (BLOG-156).
 * - Arriba, un resplandor (`AURORA_GLOW_OVALS`, BLOG-156): óvalos de tonos
 *   algo más saturados que se apagan antes de `AURORA_GLOW_MAX_VH`, con el
 *   alfa de `AURORA_GLOW_ALPHA`. «Respira»: su opacidad va y vuelve entre
 *   `AURORA_GLOW_BREATH.min` y 1 (BLOG-165).
 * - Encima de todo, un grano estático muy tenue (`AURORA_GRAIN`) que rompe
 *   las bandas de los degradados.
 * - Cada mancha tiene un solo tono (`tone`): sin cambio de tono, que
 *   costaba una capa compuesta más por mancha (BLOG-151).
 * - En móvil (< `AURORA_MOBILE_MAX_PX`) solo se pintan las manchas con
 *   `mobile: true`, con menos amplitud (`AURORA_MOBILE_AMPLITUDE`).
 * - Movimiento (BLOG-165): cuatro animaciones independientes por mancha, cada
 *   una de ida y vuelta y con su propia duración: la deriva horizontal (en un
 *   envoltorio), la vertical, la escala (que achata la mancha en un óvalo) con
 *   la opacidad, y un giro corto del óvalo. Las cuatro de una mancha duran
 *   segundos primos distintos, así que su recorrido no se repite a la vista.
 * - Perceptible (BLOG-168): cada ida dura de `AURORA_DURATION_RANGE.min` a
 *   `.max` segundos y todas arrancan en `AURORA_START_PHASE` de su ida, donde
 *   ease-in-out va más rápido: el movimiento se nota en los primeros segundos
 *   y no arranca quieto en un extremo.
 * - Vertical (BLOG-170, ampliada en BLOG-188): cada mancha y el resplandor
 *   (`AURORA_GLOW_DRIFT`) derivan de 12,4 a 16 vh hacia cada lado en
 *   escritorio. Las laterales suben más de lo que bajan y las de abajo bajan
 *   más de lo que suben: así no cubren más la columna de texto. En BLOG-188
 *   las de abajo solo ganan recorrido hacia abajo y el resplandor solo hacia
 *   arriba, fuera de la pantalla; las laterales ganan 1 vh hacia cada lado
 *   (con la intensidad 1), lo que deja el peor contraste en 4,61:1.
 * - Dos intensidades (`AURORA_INTENSITIES`): multiplican la amplitud de la
 *   deriva, de la escala y del giro. La de producción es
 *   `AURORA_INTENSITY_DEFAULT` (viva desde BLOG-168).
 * - Con prefers-reduced-motion se queda quieta en su reposo con opacidad 1:
 *   visible, sin movimiento.
 * - `alpha` es por modo y por ancho: en móvil (< `AURORA_MOBILE_MAX_PX`) puede
 *   ser otra.
 */

export type AuroraMode = 'light' | 'dark';

export interface AuroraTone {
  name: 'ambar' | 'coral' | 'magenta' | 'violeta';
  /** `#rrggbb` por modo: claros y saturados en claro, hondos y saturados en oscuro. */
  light: string;
  dark: string;
}

export interface AuroraBlob {
  name: string;
  tone: AuroraTone;
  /** Si se pinta en móvil (< `AURORA_MOBILE_MAX_PX`). */
  mobile: boolean;
  /** Opacidad del centro, por modo, en escritorio y en móvil. */
  alpha: { light: number; dark: number; mobileLight: number; mobileDark: number };
  /** Diámetro, en vw, con tope en vh (pantallas muy anchas). */
  size: number;
  maxSizeVh: number;
  /** Centro en reposo: x en vw desde la izquierda, y en vh desde arriba. */
  x: number;
  y: number;
  /**
   * Deriva con la intensidad 1, desde el reposo: va y vuelve entre `x[0]` y
   * `x[1]` vw y, con otra duración, entre `y[0]` y `y[1]` vh.
   */
  drift: { x: readonly [number, number]; y: readonly [number, number] };
  /** Amplitud de la escala con la intensidad 1: x entre 1 ± breath, y a contrafase con la mitad. */
  breath: number;
  /** Giro máximo, en grados, con la intensidad 1 (va de −turn a +turn). */
  turn: number;
  /** Duración de cada ida, en segundos: deriva en x y en y, escala y giro. */
  durations: { x: number; y: number; breath: number; turn: number };
}

/** Multiplicador de amplitud de cada intensidad (deriva, escala y giro). */
export const AURORA_INTENSITIES = { tranquila: 1, viva: 1.6 } as const;

export type AuroraIntensity = keyof typeof AURORA_INTENSITIES;

/** La intensidad de producción: cambiarla aquí basta para cambiar el sitio. */
export const AURORA_INTENSITY_DEFAULT: AuroraIntensity = 'viva';

/** Duración de cada ida, en segundos (BLOG-168): ni tan corta que distraiga ni tan larga que parezca quieta. */
export const AURORA_DURATION_RANGE = { min: 12, max: 40 } as const;

/**
 * Fracción de su ida en la que arranca cada animación (BLOG-168), con un
 * `animation-delay` negativo: a mitad de camino, donde ease-in-out va más
 * rápido. Sin ella todas arrancaban quietas en su extremo `from`.
 */
export const AURORA_START_PHASE = 0.5;

/** `animation-delay` de una animación cuya duración está en la variable CSS `durVar`. */
export function startDelay(durVar: `--${string}`): string {
  return `calc(var(${durVar}) * -${String(AURORA_START_PHASE)})`;
}

/** En móvil, la amplitud se multiplica además por este factor. */
export const AURORA_MOBILE_AMPLITUDE = 0.6;

/** Factor de amplitud de una intensidad en una pantalla de `w` px de ancho. */
export function amplitudeFor(intensity: AuroraIntensity, w: number): number {
  return AURORA_INTENSITIES[intensity] * (w < AURORA_MOBILE_MAX_PX ? AURORA_MOBILE_AMPLITUDE : 1);
}

/** Opacidad de la mancha entera: va y vuelve entre `min` y 1 junto con la escala. */
export const AURORA_BLOB_OPACITY = { min: 0.8 } as const;

/**
 * Caída de la opacidad de una mancha o de un óvalo del resplandor, del
 * centro (t = 0) al borde (t = 1): el núcleo triweight (1 − t²)³, parecido a
 * una gaussiana, con pendiente cero en el centro y en el borde: no deja
 * bordes ni anillos (BLOG-156).
 */
export function falloff(t: number): number {
  if (t >= 1) return 0;
  const u = 1 - t * t;

  return u * u * u;
}

/** Paradas del degradado `[posición 0–1, fracción del alfa]`, redondeadas como se escriben en CSS. */
export const FALLOFF: readonly (readonly [number, number])[] = Array.from({ length: 9 }, (_, i) => {
  const t = i / 8;

  return [t, Math.round(falloff(t) * 1000) / 1000] as const;
});

/** Lo que pinta el navegador con `FALLOFF`: interpolación lineal entre paradas. */
export function falloffCss(t: number): number {
  if (t >= 1) return 0;
  const segments = FALLOFF.length - 1;
  const i = Math.floor(t * segments);
  const f = t * segments - i;
  const a = FALLOFF[i]?.[1] ?? 0;
  const b = FALLOFF[i + 1]?.[1] ?? 0;

  return a * (1 - f) + b * f;
}

export const TONES = {
  ambar: { name: 'ambar', light: '#ffd25a', dark: '#7a3d00' },
  coral: { name: 'coral', light: '#ffc4a3', dark: '#82200f' },
  magenta: { name: 'magenta', light: '#ffbfdf', dark: '#7d0c4a' },
  violeta: { name: 'violeta', light: '#d7c7ff', dark: '#3f1a99' },
} as const satisfies Record<string, AuroraTone>;

const { ambar, coral, magenta, violeta } = TONES;

const ALPHA = { light: 0.5, dark: 0.45, mobileLight: 0.5, mobileDark: 0.45 };

export const AURORA_BLOBS: readonly AuroraBlob[] = [
  { name: 'abajo-izquierda', tone: ambar, mobile: true, alpha: ALPHA, size: 70, maxSizeVh: 110, x: -2, y: 88, drift: { x: [-10, 22], y: [-2, 13.5] }, breath: 0.06, turn: 8, durations: { x: 31, y: 17, breath: 13, turn: 37 } },
  { name: 'izquierda', tone: coral, mobile: false, alpha: ALPHA, size: 52, maxSizeVh: 84, x: 2, y: 48, drift: { x: [-8, 16], y: [-15, 5] }, breath: 0.06, turn: 10, durations: { x: 23, y: 19, breath: 29, turn: 37 } },
  { name: 'abajo-derecha', tone: magenta, mobile: true, alpha: ALPHA, size: 66, maxSizeVh: 106, x: 102, y: 92, drift: { x: [-22, 10], y: [-2, 13.5] }, breath: 0.06, turn: -8, durations: { x: 29, y: 13, breath: 17, turn: 31 } },
  { name: 'derecha', tone: ambar, mobile: false, alpha: ALPHA, size: 50, maxSizeVh: 80, x: 98, y: 50, drift: { x: [-16, 8], y: [-15, 5] }, breath: 0.06, turn: -10, durations: { x: 19, y: 17, breath: 29, turn: 37 } },
  { name: 'abajo-centro', tone: violeta, mobile: true, alpha: ALPHA, size: 62, maxSizeVh: 92, x: 46, y: 112, drift: { x: [-20, 20], y: [-3, 12.5] }, breath: 0.06, turn: 6, durations: { x: 37, y: 17, breath: 19, turn: 23 } },
];

/** Óvalo del resplandor superior: centro en vw/vh y radios en vw/vh. */
export interface GlowOval {
  name: string;
  tone: AuroraTone;
  x: number;
  y: number;
  rx: number;
  ry: number;
}

/** Tonos del resplandor: los de las manchas, algo más saturados (BLOG-156). */
export const GLOW_TONES = {
  ambar: { name: 'ambar', light: '#ffc640', dark: '#8f4600' },
  magenta: { name: 'magenta', light: '#ffa8d4', dark: '#940a57' },
  violeta: { name: 'violeta', light: '#c6b0ff', dark: '#4a1cc4' },
} as const satisfies Record<string, AuroraTone>;

/**
 * Respiración del resplandor (BLOG-165): su opacidad va y vuelve entre `min`
 * y 1 en `duration` segundos. Nunca pasa de 1: el contraste no empeora.
 */
export const AURORA_GLOW_BREATH = { min: 0.8, duration: 29 } as const;

/**
 * Deriva vertical del resplandor (BLOG-170), en vh con la intensidad 1: va y
 * vuelve entre `y[0]` y `y[1]` en `duration` segundos, escalada por la
 * intensidad y por el factor de móvil como la de las manchas.
 */
export const AURORA_GLOW_DRIFT = { y: [-11.75, 8.75] as const, duration: 17 } as const;

/**
 * La caja del resplandor empieza este alto, en vh, por encima de la pantalla
 * (BLOG-170): al derivar hacia abajo no deja ver su borde superior. Cubre la
 * deriva hacia abajo de la intensidad más alta.
 */
export const AURORA_GLOW_PAD_VH = 20;

/** El resplandor no llega por debajo de este alto, en vh, más su deriva hacia abajo. */
export const AURORA_GLOW_MAX_VH = 45;

/** De abajo arriba en el orden de pintado. */
export const AURORA_GLOW_OVALS: readonly GlowOval[] = [
  { name: 'centro', tone: GLOW_TONES.ambar, x: 50, y: -6, rx: 42, ry: 44 },
  { name: 'izquierda', tone: GLOW_TONES.magenta, x: 14, y: -4, rx: 40, ry: 42 },
  { name: 'derecha', tone: GLOW_TONES.violeta, x: 86, y: -4, rx: 40, ry: 42 },
];

export interface GlowAlpha {
  light: number;
  dark: number;
  mobileLight: number;
  mobileDark: number;
}

/**
 * Alfa del centro de cada óvalo del resplandor: la variante B, la media de
 * las tres que se compararon (BLOG-156). El máximo que pasa el test de
 * contraste es 0,60 en claro (link sobre el óvalo violeta) y 0,45 en oscuro
 * (texto atenuado sobre el centro).
 */
export const AURORA_GLOW_ALPHA: GlowAlpha = { light: 0.42, dark: 0.32, mobileLight: 0.42, mobileDark: 0.32 };

export function glowAlphaFor(mode: AuroraMode, viewportWidth: number): number {
  const alpha = AURORA_GLOW_ALPHA;
  const mobile = viewportWidth < AURORA_MOBILE_MAX_PX;
  if (mode === 'light') return mobile ? alpha.mobileLight : alpha.light;

  return mobile ? alpha.mobileDark : alpha.dark;
}

/** Fracción del alfa del óvalo en el punto (px, py) de una pantalla de w × h px. */
export function glowCoverage(oval: GlowOval, px: number, py: number, w: number, h: number): number {
  const rx = (oval.rx * w) / 100;
  const ry = (oval.ry * h) / 100;

  return falloffCss(Math.hypot((px - (oval.x * w) / 100) / rx, (py - (oval.y * h) / 100) / ry));
}

/**
 * Grano estático (BLOG-156): un mosaico de `size` px (scripts/build-grain.ts)
 * en que cada píxel es blanco o negro con un alfa al azar, pintado con
 * `opacity` encima de las manchas. Basta para romper las bandas de 1/255 de
 * los degradados sin verse como textura. Su peor caso (un píxel blanco o
 * negro opaco) entra en el test de contraste.
 */
export const AURORA_GRAIN = {
  src: '/img/aurora-grano.png',
  size: 128,
  opacity: { light: 0.012, dark: 0.006 },
} as const;

/** Por debajo de este ancho (el `md` de Chakra, 48em) vale el alfa de móvil. */
export const AURORA_MOBILE_MAX_PX = 768;

export function alphaFor(blob: AuroraBlob, mode: AuroraMode, viewportWidth: number): number {
  const mobile = viewportWidth < AURORA_MOBILE_MAX_PX;
  if (mode === 'light') return mobile ? blob.alpha.mobileLight : blob.alpha.light;

  return mobile ? blob.alpha.mobileDark : blob.alpha.dark;
}

/**
 * La mayor fracción de su `alpha` con que la mancha puede llegar al punto
 * (px, py) de una pantalla de w × h px, con la intensidad dada. Las cuatro
 * animaciones tienen duraciones primas entre sí, así que cualquier
 * combinación llega a darse: el centro recorre todo el rectángulo de la
 * deriva, la opacidad llega a 1 y, como la escala solo achata y el giro solo
 * orienta el óvalo, basta un círculo con el mayor radio posible, que lo
 * contiene en cualquier giro. La cobertura cae con la distancia: el máximo
 * está en el punto del rectángulo más cercano. Incluye el reposo quieto de
 * reduced-motion.
 */
export function maxCoverage(
  blob: AuroraBlob,
  px: number,
  py: number,
  w: number,
  h: number,
  intensity: AuroraIntensity = AURORA_INTENSITY_DEFAULT,
): number {
  const vw = w / 100;
  const vh = h / 100;
  const k = amplitudeFor(intensity, w);
  const radius = Math.min(blob.size * vw, blob.maxSizeVh * vh) / 2;
  const clamp = (v: number, lo: number, hi: number) => Math.min(Math.max(v, lo), hi);
  const cx = blob.x * vw;
  const cy = blob.y * vh;
  const atRest = falloffCss(Math.hypot(px - cx, py - cy) / radius);
  const nearX = clamp(px, cx + k * blob.drift.x[0] * vw, cx + k * blob.drift.x[1] * vw);
  const nearY = clamp(py, cy + k * blob.drift.y[0] * vh, cy + k * blob.drift.y[1] * vh);
  const moving = falloffCss(Math.hypot(px - nearX, py - nearY) / (radius * (1 + blob.breath * k)));

  return Math.max(atRest, moving);
}

export type Rgb = readonly [number, number, number];

export function parseHex(hex: string): Rgb {
  const n = Number.parseInt(hex.slice(1), 16);

  return [(n >> 16) / 255, ((n >> 8) & 255) / 255, (n & 255) / 255];
}

/** Rango posible de cada canal (0–1) del color de un punto. */
export interface ColorBox {
  lo: Rgb;
  hi: Rgb;
}

/** Puntos del rango de la respiración del resplandor que mide `colorBox`. */
const GLOW_BREATH_SAMPLES = 4;

/** Puntos de la deriva vertical del resplandor que mide `colorBox`. */
const GLOW_DRIFT_SAMPLES = 12;

/** Las manchas que se pintan en una pantalla de `w` px de ancho. */
export function visibleBlobs(w: number): readonly AuroraBlob[] {
  return w < AURORA_MOBILE_MAX_PX ? AURORA_BLOBS.filter((b) => b.mobile) : AURORA_BLOBS;
}

/**
 * Los colores que puede tener el punto (px, py): el lienzo con cada mancha
 * visible encima, en el orden del DOM, con cualquier opacidad entre 0 y su
 * máximo en ese punto. Las duraciones no tienen un múltiplo común cercano,
 * así que cualquier combinación de fases llega a darse.
 *
 * La composición «over» en sRGB (como la hace el navegador) es lineal en la
 * opacidad y creciente en el color de abajo: el extremo de cada canal sale de
 * opacidad 0 o de la máxima, siguiendo el mínimo y el máximo de cada canal.
 * Medir en el extremo de cada canal es del lado seguro: no todas las esquinas
 * de la caja se dan a la vez.
 */
export function colorBox(
  bg: string,
  mode: AuroraMode,
  px: number,
  py: number,
  w: number,
  h: number,
  intensity: AuroraIntensity = AURORA_INTENSITY_DEFAULT,
): ColorBox {
  const bgRgb = parseHex(bg);
  const lo = [1, 1, 1];
  const hi = [0, 0, 0];

  // El resplandor respira: su opacidad va de AURORA_GLOW_BREATH.min a 1. Se
  // mide en varios puntos de ese rango y se queda el extremo de cada canal.
  // Y deriva en vertical (BLOG-170): se mide en GLOW_DRIFT_SAMPLES puntos de
  // su recorrido, todo el resplandor junto.
  const glowAlpha = glowAlphaFor(mode, w);
  const k = amplitudeFor(intensity, w);
  const [gy0, gy1] = AURORA_GLOW_DRIFT.y;
  for (let j = 0; j <= GLOW_DRIFT_SAMPLES; j++) for (let i = 0; i <= GLOW_BREATH_SAMPLES; i++) {
    const dy = (k * (gy0 + ((gy1 - gy0) * j) / GLOW_DRIFT_SAMPLES) * h) / 100;
    const breath = AURORA_GLOW_BREATH.min + ((1 - AURORA_GLOW_BREATH.min) * i) / GLOW_BREATH_SAMPLES;
    const color = [...bgRgb];
    for (const oval of AURORA_GLOW_OVALS) {
      const a = glowCoverage(oval, px, py - dy, w, h) * glowAlpha * breath;
      if (a === 0) continue;
      const tone = parseHex(oval.tone[mode]);
      for (let c = 0; c < 3; c++) color[c] = (color[c] ?? 0) * (1 - a) + (tone[c as 0]) * a;
    }
    for (let c = 0; c < 3; c++) {
      lo[c] = Math.min(lo[c] ?? 1, color[c] ?? 1);
      hi[c] = Math.max(hi[c] ?? 0, color[c] ?? 0);
    }
  }

  for (const blob of visibleBlobs(w)) {
    const a = maxCoverage(blob, px, py, w, h, intensity) * alphaFor(blob, mode, w);
    if (a === 0) continue;
    const tone = parseHex(blob.tone[mode]);
    for (let c = 0; c < 3; c++) {
      const over = (v: number) => v * (1 - a) + (tone[c as 0]) * a;
      lo[c] = Math.min(lo[c] ?? 1, over(lo[c] ?? 1));
      hi[c] = Math.max(hi[c] ?? 0, over(hi[c] ?? 0));
    }
  }

  // El grano, encima de todo: cada píxel puede ir de negro a blanco.
  const grain = AURORA_GRAIN.opacity[mode];
  for (let c = 0; c < 3; c++) {
    lo[c] = (lo[c] ?? 0) * (1 - grain);
    hi[c] = (hi[c] ?? 0) * (1 - grain) + grain;
  }

  return { lo: lo as unknown as Rgb, hi: hi as unknown as Rgb };
}

function cssRgb(hex: string): string {
  return [1, 3, 5].map((i) => Number.parseInt(hex.slice(i, i + 2), 16)).join(' ');
}

function pct(t: number): string {
  return `${String(Math.round(t * 1000) / 10)}%`;
}

/** Degradado de una mancha: lee el tono y el alfa de variables CSS. */
export function blobGradient(toneVar: string, alphaVar: string): string {
  const stops = FALLOFF.map(([t, g]) => `rgb(var(${toneVar}) / calc(var(${alphaVar}) * ${String(g)})) ${pct(t)}`);

  return `radial-gradient(closest-side, ${stops.join(', ')})`;
}

/** Variable CSS con el tono (`r g b`) de un óvalo del resplandor. */
export function glowToneVar(oval: GlowOval): `--${string}` {
  return `--aurora-glow-${oval.name}`;
}

/** Tonos del resplandor de un modo, como variables CSS. */
export function glowToneVars(mode: AuroraMode): Record<`--${string}`, string> {
  return Object.fromEntries(AURORA_GLOW_OVALS.map((oval) => [glowToneVar(oval), cssRgb(oval.tone[mode])]));
}

/**
 * Fondo del resplandor, escrito una sola vez: los tonos y el alfa salen de
 * variables CSS (`glowToneVars` y `--aurora-glow-alpha`), que cambian por
 * modo y ancho. El primer óvalo de la lista va arriba en CSS. La caja
 * empieza `AURORA_GLOW_PAD_VH` por encima de la pantalla: los centros bajan
 * eso mismo dentro de ella.
 */
export function glowGradient(): string {
  return [...AURORA_GLOW_OVALS]
    .reverse()
    .map((oval) => {
      const stops = FALLOFF.map(([t, g]) => `rgb(var(${glowToneVar(oval)}) / calc(var(--aurora-glow-alpha) * ${String(g)})) ${pct(t)}`);

      return `radial-gradient(${String(oval.rx)}vw ${String(oval.ry)}vh at ${String(oval.x)}vw ${String(oval.y + AURORA_GLOW_PAD_VH)}vh, ${stops.join(', ')})`;
    })
    .join(', ');
}

/** Pantallas en que se mide: móviles, tableta y escritorio hasta 2560 px. */
export const AURORA_VIEWPORTS: readonly (readonly [number, number])[] = [
  [360, 740],
  [390, 844],
  [430, 932],
  [768, 1024],
  [1280, 720],
  [1440, 900],
  [1920, 1080],
  [2560, 1440],
];

/** Puntos por lado de la rejilla con que se mide cada pantalla. */
export const AURORA_GRID = 24;

/** Los puntos de la rejilla de una pantalla, bordes incluidos. */
export function gridPoints(w: number, h: number, n = AURORA_GRID): [number, number][] {
  const points: [number, number][] = [];
  for (let i = 0; i <= n; i++) for (let j = 0; j <= n; j++) points.push([(w * i) / n, (h * j) / n]);

  return points;
}
