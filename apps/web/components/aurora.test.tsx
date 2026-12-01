import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import {
  AURORA_BLOBS,
  AURORA_INTENSITIES,
  AURORA_INTENSITY_DEFAULT,
  AURORA_MOBILE_AMPLITUDE,
  AURORA_MOBILE_MAX_PX,
} from '@/lib/aurora';

import { Aurora } from './aurora';
import { system } from './theme/system';

describe('Aurora', () => {
  const html = renderToStaticMarkup(<Aurora />);
  const css = (system._config.globalCss ?? {}) as Record<string, Record<string, unknown>>;

  it('es decorativa: oculta para los lectores de pantalla', () => {
    expect(html).toMatch(/^<div class="aurora" aria-hidden="true">/);
  });

  it('un envoltorio y una capa pintada por mancha, sin capas de tono; las de escritorio marcadas', () => {
    expect(html.match(/<span /g)).toHaveLength(AURORA_BLOBS.length);
    expect(html.match(/<span><\/span><\/span>/g)).toHaveLength(AURORA_BLOBS.length);
    expect(html).not.toContain('<i>');
    expect(html.match(/data-desktop=""/g)).toHaveLength(AURORA_BLOBS.filter((b) => !b.mobile).length);
  });

  it('en móvil no se pintan las manchas de escritorio', () => {
    expect(css['.aurora > span[data-desktop]']).toEqual({ '@media (max-width: 767.98px)': { display: 'none' } });
  });

  it('se mueve también en la portada (BLOG-165): ya no hay regla de aurora quieta', () => {
    expect(Object.keys(css).some((selector) => selector.includes('aurora-quieta'))).toBe(false);
  });

  it('con data-pausa congela las manchas y el resplandor', () => {
    expect(css['.aurora[data-pausa] > span, .aurora[data-pausa] > span > span, .aurora[data-pausa]::before']).toEqual({ animationPlayState: 'paused' });
  });

  it('la intensidad por defecto va en .aurora y cada intensidad tiene su selector', () => {
    expect(css['.aurora']).toMatchObject({ '--aurora-k': String(AURORA_INTENSITIES[AURORA_INTENSITY_DEFAULT]), '--aurora-m': '1' });
    expect(css['.aurora']?.['@media (max-width: 767.98px)']).toMatchObject({ '--aurora-m': String(AURORA_MOBILE_AMPLITUDE) });
    for (const [name, k] of Object.entries(AURORA_INTENSITIES)) {
      expect(css[`.aurora[data-intensidad="${name}"]`]).toEqual({ '--aurora-k': String(k) });
    }
  });

  it('cuatro animaciones por mancha, con sus duraciones y los extremos de su deriva', () => {
    expect(css['.aurora > span']?.['@media (prefers-reduced-motion: no-preference)']).toMatchObject({
      animation: 'aurora-deriva-x var(--aurora-dur-x) ease-in-out infinite alternate',
      animationDelay: 'calc(var(--aurora-dur-x) * -0.5)',
    });
    expect(css['.aurora > span > span']?.['@media (prefers-reduced-motion: no-preference)']).toMatchObject({
      animationName: 'aurora-deriva-y, aurora-respira, aurora-giro',
      animationDuration: 'var(--aurora-dur-y), var(--aurora-dur-breath), var(--aurora-dur-turn)',
      animationDelay: 'calc(var(--aurora-dur-y) * -0.5), calc(var(--aurora-dur-breath) * -0.5), calc(var(--aurora-dur-turn) * -0.5)',
    });
    for (const blob of AURORA_BLOBS) {
      expect(html).toContain(`--aurora-x0:${String(blob.drift.x[0])}vw;--aurora-x1:${String(blob.drift.x[1])}vw`);
      expect(html).toContain(`--aurora-y0:${String(blob.drift.y[0])}vh;--aurora-y1:${String(blob.drift.y[1])}vh`);
      for (const [name, d] of Object.entries(blob.durations)) expect(html).toContain(`--aurora-dur-${name}:${String(d)}s`);
    }
  });

  // Regresión de BLOG-168: cada animation-name de la aurora tiene sus
  // keyframes en el tema (si no, el navegador no anima nada) y lee solo
  // variables que el CSS o el HTML definen.
  it('cada animación de la aurora tiene sus keyframes y sus variables definidas', () => {
    const keyframes = system._config.theme?.keyframes ?? {};
    const used = new Set<string>();
    for (const [selector, rule] of Object.entries(css)) {
      if (!selector.startsWith('.aurora')) continue;
      const motion = (rule['@media (prefers-reduced-motion: no-preference)'] ?? {}) as Record<string, string>;
      const names = motion.animationName ?? motion.animation?.split(' ')[0];
      for (const name of names?.split(',').map((n) => n.trim()) ?? []) used.add(name);
    }
    expect([...used].sort()).toEqual(['aurora-deriva-x', 'aurora-deriva-y', 'aurora-giro', 'aurora-respira', 'aurora-resplandor']);
    for (const name of used) expect(keyframes, name).toHaveProperty([name]);

    const defined = new Set([...html.matchAll(/(--aurora-[\w-]+):/g), ...JSON.stringify(css).matchAll(/"(--aurora-[\w-]+)":/g)].map((m) => m[1]));
    const read = JSON.stringify(keyframes).match(/var\((--aurora-[\w-]+)\)/g) ?? [];
    expect(read.length).toBeGreaterThan(0);
    for (const ref of read) expect(defined, ref).toContain(ref.slice(4, -1));
  });

  it('pasa a CSS los tonos y alfas de cada modo y de móvil', () => {
    const [blob] = AURORA_BLOBS;
    if (!blob) throw new Error('sin manchas');
    expect(html).toContain(`--aurora-alpha-light:${String(blob.alpha.light)}`);
    expect(html).toContain(`--aurora-alpha-dark:${String(blob.alpha.dark)}`);
    expect(html).toContain(`--aurora-alpha-mobile-light:${String(blob.alpha.mobileLight)}`);
    expect(html).toContain(`--aurora-alpha-mobile-dark:${String(blob.alpha.mobileDark)}`);
    expect(html).toContain(`--aurora-turn:${String(blob.turn)}deg`);
    expect(html).toContain(`--aurora-tone-light:${[1, 3, 5].map((i) => Number.parseInt(blob.tone.light.slice(i, i + 2), 16)).join(' ')}`);
  });

  it('el alfa de móvil vale por debajo del md de Chakra', () => {
    expect(String(AURORA_MOBILE_MAX_PX - 0.02)).toBe('767.98');
    expect(css['.aurora > span > span']).toHaveProperty(['@media (max-width: 767.98px)']);
  });

  it('el grano es estático (BLOG-156); el resplandor solo respira con movimiento permitido (BLOG-165)', () => {
    for (const [selector, rule] of Object.entries(css)) {
      if (selector.includes('.aurora') && selector.includes('::after')) expect(JSON.stringify(rule)).not.toMatch(/animation|transition/i);
    }
    const glow = css['.aurora::before'] ?? {};
    expect(Object.keys(glow).some((k) => k.startsWith('animation'))).toBe(false);
    expect(JSON.stringify(glow['@media (prefers-reduced-motion: no-preference)'])).toContain('aurora-resplandor');
    expect(css['.aurora::after']).toMatchObject({ backgroundImage: 'url(/img/aurora-grano.png)' });
    expect(css['.aurora::before']).toHaveProperty('background');
    expect(css['.aurora']).toHaveProperty('--aurora-glow-alpha');
    expect(css['.dark .aurora']).toHaveProperty('--aurora-glow-alpha');
    expect(Object.keys(css).some((selector) => selector.includes('data-variant'))).toBe(false);
  });

  it('el body no tiene fondo propio: taparía la capa de z-index -1', () => {
    expect(system._config.globalCss?.body).toMatchObject({ bg: 'transparent' });
  });

  it.each(['aurora-deriva-x', 'aurora-deriva-y', 'aurora-respira', 'aurora-giro', 'aurora-resplandor'])('%s solo anima transformaciones y opacity', (name) => {
    const keyframes = system._config.theme?.keyframes?.[name] ?? {};
    const props = new Set(Object.values(keyframes).flatMap((frame) => Object.keys(frame as object)));

    expect(props.size).toBeGreaterThan(0);
    for (const prop of props) expect(['opacity', 'transform', 'translate', 'scale', 'rotate']).toContain(prop);
  });

  it('nada de la aurora usa filter', () => {
    for (const [selector, rule] of Object.entries(css)) {
      if (selector.startsWith('.aurora')) expect(JSON.stringify(rule)).not.toMatch(/filter/i);
    }
  });

  it('con reduced-motion no hay animación: solo dentro de prefers-reduced-motion: no-preference', () => {
    for (const selector of ['.aurora > span', '.aurora > span > span', '.aurora::before']) {
      const rule = css[selector] ?? {};
      expect(Object.keys(rule).some((k) => k.startsWith('animation') || k === 'willChange')).toBe(false);
    }
  });
});
