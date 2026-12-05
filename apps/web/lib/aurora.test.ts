import { describe, expect, it } from 'vitest';

import {
  AURORA_BLOBS,
  AURORA_DURATION_RANGE,
  AURORA_GLOW_ALPHA,
  AURORA_GLOW_MAX_VH,
  AURORA_GLOW_OVALS,
  AURORA_GLOW_BREATH,
  AURORA_GLOW_DRIFT,
  AURORA_GLOW_PAD_VH,
  AURORA_GRAIN,
  AURORA_INTENSITIES,
  AURORA_INTENSITY_DEFAULT,
  AURORA_MOBILE_AMPLITUDE,
  AURORA_MOBILE_MAX_PX,
  AURORA_START_PHASE,
  AURORA_VIEWPORTS,
  FALLOFF,
  alphaFor,
  amplitudeFor,
  colorBox,
  falloff,
  falloffCss,
  glowGradient,
  glowToneVars,
  glowCoverage,
  gridPoints,
  maxCoverage,
  parseHex,
  visibleBlobs,
} from './aurora';
import { driftTravel, easeInOut, progressAt } from './aurora-motion';
import { auditAurora, SURFACES, TEXT_TOKENS, worstContrast } from './aurora-contrast';
import { palette } from './brand';

/** Margen sobre 4.5:1: el modelo omite el antialiasing y el redondeo del compositor. */
const AA_WITH_MARGIN = 4.6;

describe('fondo aurora v2 (BLOG-150)', () => {
  it('5 manchas en escritorio y 3 en móvil', () => {
    expect(visibleBlobs(1440)).toHaveLength(5);
    expect(visibleBlobs(390)).toHaveLength(3);
    expect(visibleBlobs(AURORA_MOBILE_MAX_PX)).toHaveLength(5);
  });

  it('los tonos son ámbar, coral, magenta y violeta, sin cambio de tono (BLOG-151)', () => {
    const tones = new Set(AURORA_BLOBS.map((b) => b.tone.name));
    expect([...tones].sort()).toEqual(['ambar', 'coral', 'magenta', 'violeta']);
  });

  it('el alfa en claro llega a la meta de 0,30 a 0,50 (BLOG-151)', () => {
    for (const blob of AURORA_BLOBS) {
      for (const alpha of [blob.alpha.light, blob.alpha.mobileLight]) {
        expect(alpha).toBeGreaterThanOrEqual(0.3);
        expect(alpha).toBeLessThanOrEqual(0.5);
      }
    }
  });

  it('las manchas se cruzan: al menos un par de lados opuestos se superpone', () => {
    const [w, h] = [1440, 900];
    const left = visibleBlobs(w).filter((b) => b.x < 50);
    const right = visibleBlobs(w).filter((b) => b.x > 50);
    const crosses = gridPoints(w, h).some(
      ([px, py]) => left.some((b) => maxCoverage(b, px, py, w, h) > 0) && right.some((b) => maxCoverage(b, px, py, w, h) > 0),
    );
    expect(crosses).toBe(true);
  });

  const intensities = Object.keys(AURORA_INTENSITIES) as (keyof typeof AURORA_INTENSITIES)[];

  /** Suma de alfas que pueden llegar a un punto: una medida de intensidad. */
  function intensity(px: number, py: number, w: number, h: number, level = AURORA_INTENSITY_DEFAULT): number {
    return visibleBlobs(w).reduce((sum, b) => sum + maxCoverage(b, px, py, w, h, level) * alphaFor(b, 'light', w), 0);
  }

  describe.each(intensities)('intensidad %s', (level) => {
    it.each(AURORA_VIEWPORTS.map(([w, h]) => [`${String(w)}×${String(h)}`, w, h] as const))(
      'en %s, la zona superior central queda más limpia que abajo y los costados',
      (_, w, h) => {
        const topCenter = intensity(w / 2, h * 0.15, w, h, level);
        const edges = [intensity(w * 0.05, h * 0.9, w, h, level), intensity(w * 0.95, h * 0.9, w, h, level), intensity(w / 2, h, w, h, level)];
        for (const edge of edges) expect(topCenter).toBeLessThan(edge / 2);
      },
    );

    describe.each(['light', 'dark'] as const)('contraste AA en %s sobre el peor punto de cada pantalla', (mode) => {
      const audit = auditAurora(mode, AURORA_VIEWPORTS, level);

      for (const surface of SURFACES) {
        it.each(TEXT_TOKENS.map((t) => [t] as const))(`${surface}: %s`, (token) => {
          const worst = audit[surface][token];
          expect(worst.ratio, `${token} en ${surface}, ${worst.where}`).toBeGreaterThanOrEqual(AA_WITH_MARGIN);
        });
      }

      it('informe', () => {
        const rows = SURFACES.map((surface) => `${surface}: ${TEXT_TOKENS.map((t) => `${t} ${audit[surface][t].ratio.toFixed(2)}`).join(', ')}`);
        if (process.env.AURORA_INFORME) console.log(`${level} ${mode}\n${rows.join('\n')}`);
        expect(rows).toHaveLength(SURFACES.length);
      });
    });
  });

  describe('movimiento (BLOG-165)', () => {
    it('cada ida dura de 12 a 40 s (BLOG-168), y las cuatro de una mancha son primos distintos', () => {
      expect(AURORA_GLOW_DRIFT.duration).not.toBe(AURORA_GLOW_BREATH.duration);
      const prime = (n: number) => n > 1 && Array.from({ length: Math.floor(Math.sqrt(n)) - 1 }, (_, i) => i + 2).every((d) => n % d !== 0);
      const all = [...AURORA_BLOBS.flatMap((b) => Object.values(b.durations)), AURORA_GLOW_BREATH.duration, AURORA_GLOW_DRIFT.duration];
      for (const d of all) {
        expect(d).toBeGreaterThanOrEqual(AURORA_DURATION_RANGE.min);
        expect(d).toBeLessThanOrEqual(AURORA_DURATION_RANGE.max);
      }
      expect(AURORA_DURATION_RANGE).toEqual({ min: 12, max: 40 });
      for (const blob of AURORA_BLOBS) {
        const own = Object.values(blob.durations);
        expect(new Set(own).size, blob.name).toBe(own.length);
        for (const d of own) expect(prime(d), `${blob.name} ${String(d)}`).toBe(true);
      }
    });

    it('la deriva horizontal es mayor que la de BLOG-165: de 24 a 40 vw con la intensidad 1', () => {
      for (const blob of AURORA_BLOBS) {
        const [x0, x1] = blob.drift.x;
        expect(x0).toBeLessThan(x1);
        expect(x1 - x0).toBeGreaterThanOrEqual(24);
        expect(x1 - x0).toBeLessThanOrEqual(40);
      }
    });

    it('la intensidad de producción es viva (BLOG-168)', () => {
      expect(AURORA_INTENSITY_DEFAULT).toBe('viva');
    });

    // Regresión de BLOG-168: con BLOG-165 cada ida duraba de 37 a 103 s y
    // todas arrancaban quietas en su extremo (ease-in-out sin fase): en los
    // primeros segundos las manchas se movían de 1 a 13 px y la aurora
    // parecía estática. Ahora cada mancha recorre al menos el 4 % del ancho
    // en sus primeros 3 s, en escritorio y en móvil.
    it.each([
      [1440, 900],
      [390, 844],
    ] as const)('en %i×%i cada mancha se nota en movimiento en sus primeros 3 s', (w, h) => {
      for (const blob of visibleBlobs(w)) {
        const { x } = driftTravel(blob, 3, w, h);
        expect(x, blob.name).toBeGreaterThanOrEqual(w * 0.04);
      }
    });

    it('el modelo reproduce lo que se veía quieto: sin fase de arranque y con las duraciones de BLOG-165', () => {
      const [blob] = AURORA_BLOBS;
      if (!blob) throw new Error('sin manchas');
      const before = { ...blob, drift: { x: [-8, 16] as const, y: blob.drift.y }, durations: { ...blob.durations, x: 41 } };
      expect(driftTravel(before, 3, 1440, 900, 'tranquila', 0).x).toBeLessThan(1440 * 0.01);
      expect(easeInOut(0)).toBeCloseTo(0);
      expect(easeInOut(1)).toBeCloseTo(1);
      expect(easeInOut(0.5)).toBeCloseTo(0.5);
      expect(AURORA_START_PHASE).toBe(0.5);
    });

    it('viva tiene más amplitud que tranquila, y móvil menos que escritorio', () => {
      expect(AURORA_INTENSITIES.viva).toBeGreaterThan(AURORA_INTENSITIES.tranquila);
      expect(amplitudeFor('tranquila', 390)).toBeCloseTo(AURORA_MOBILE_AMPLITUDE);
      expect(amplitudeFor('viva', 1440)).toBe(AURORA_INTENSITIES.viva);
      expect(AURORA_MOBILE_AMPLITUDE).toBeLessThan(1);
    });

    it('el reposo (reduced-motion) queda dentro de la deriva', () => {
      for (const blob of AURORA_BLOBS) {
        expect(blob.drift.x[0]).toBeLessThanOrEqual(0);
        expect(blob.drift.x[1]).toBeGreaterThanOrEqual(0);
        expect(blob.drift.y[0]).toBeLessThanOrEqual(0);
        expect(blob.drift.y[1]).toBeGreaterThanOrEqual(0);
      }
    });

    // BLOG-170: el vertical casi no se notaba (de 6 a 9 vh en 15 s); pasó a
    // de 10 a 14 vh hacia cada lado del centro de su recorrido en escritorio.
    // BLOG-188 lo sube de 2 a 2,4 vh más: de 12,4 a 16 vh, y en móvil lo
    // proporcional.
    const verticalAmplitudes = () => [
      ...AURORA_BLOBS.map((b) => [b.name, b.drift.y, b.durations.y] as const),
      ['resplandor', AURORA_GLOW_DRIFT.y, AURORA_GLOW_DRIFT.duration] as const,
    ];

    it.each([
      [1440, 1],
      [390, AURORA_MOBILE_AMPLITUDE],
    ] as const)('en %i px de ancho, la amplitud vertical es de 12 a 16,5 vh por el factor de pantalla (BLOG-188)', (w, factor) => {
      for (const [name, [y0, y1]] of verticalAmplitudes()) {
        const half = (amplitudeFor(AURORA_INTENSITY_DEFAULT, w) * (y1 - y0)) / 2;
        expect(half, name).toBeGreaterThanOrEqual(12 * factor - 1e-9);
        expect(half, name).toBeLessThanOrEqual(16.5 * factor + 1e-9);
      }
    });

    // Amplitud vertical de BLOG-170 en escritorio, en vh hacia cada lado.
    const blog170 = { 'abajo-izquierda': 10, izquierda: 14, 'abajo-derecha': 10, derecha: 14, 'abajo-centro': 10, resplandor: 14 } as const;

    it('en escritorio, cada mancha y el resplandor suben de 2 a 3 vh su amplitud vertical de BLOG-170 (BLOG-188)', () => {
      expect(Object.keys(blog170).sort()).toEqual(verticalAmplitudes().map(([name]) => name).sort());
      for (const [name, [y0, y1]] of verticalAmplitudes()) {
        const half = (amplitudeFor(AURORA_INTENSITY_DEFAULT, 1440) * (y1 - y0)) / 2;
        const before = blog170[name as keyof typeof blog170];
        expect(half - before, name).toBeGreaterThanOrEqual(2 - 1e-9);
        expect(half - before, name).toBeLessThanOrEqual(3 + 1e-9);
      }
    });

    it('en 1440×900, cada mancha y el resplandor bajan o suben al menos 10 vh en los primeros 10 s (BLOG-170)', () => {
      const [w, h] = [1440, 900];
      for (const [name, [y0, y1], duration] of verticalAmplitudes()) {
        const span = (amplitudeFor(AURORA_INTENSITY_DEFAULT, w) * (y1 - y0) * h) / 100;
        let moved = 0;
        for (let t = 0; t <= 10; t += 0.1) moved = Math.max(moved, span * Math.abs(progressAt(t, duration) - progressAt(0, duration)));
        expect(moved, name).toBeGreaterThanOrEqual(h * 0.1 - 1e-6);
      }
    });

    it('la caja del resplandor cubre su deriva hacia abajo con la intensidad más alta (BLOG-170)', () => {
      const maxK = Math.max(...Object.values(AURORA_INTENSITIES));
      expect(AURORA_GLOW_PAD_VH).toBeGreaterThanOrEqual(maxK * AURORA_GLOW_DRIFT.y[1]);
      expect(AURORA_GLOW_DRIFT.y[0]).toBeLessThanOrEqual(0);
      expect(AURORA_GLOW_DRIFT.y[1]).toBeGreaterThanOrEqual(0);
    });

    it('el resplandor respira sin pasar de su alfa', () => {
      expect(AURORA_GLOW_BREATH.min).toBeGreaterThan(0.5);
      expect(AURORA_GLOW_BREATH.min).toBeLessThan(1);
    });
  });

  describe('aurora v3 (BLOG-156)', () => {
    it('la caída tiene 9 paradas, de 1 a 0, decreciente y plana en el centro y en el borde', () => {
      expect(FALLOFF).toHaveLength(9);
      expect(FALLOFF[0]).toEqual([0, 1]);
      expect(FALLOFF.at(-1)).toEqual([1, 0]);
      for (let i = 1; i < FALLOFF.length; i++) expect(FALLOFF[i]?.[1]).toBeLessThan(FALLOFF[i - 1]?.[1] ?? 0);
      // Pendiente cero en los extremos: sin borde ni anillo.
      expect(1 - falloff(0.01)).toBeLessThan(0.001);
      expect(falloff(0.99)).toBeLessThan(0.0001);
      expect(falloffCss(0.5)).toBeCloseTo(falloff(0.5), 3);
    });

    it('el resplandor se queda en los primeros 45 vh de cada pantalla (más su deriva, BLOG-170)', () => {
      for (const [w, h] of AURORA_VIEWPORTS) {
        for (const oval of AURORA_GLOW_OVALS) {
          for (let x = 0; x <= w; x += w / 24) {
            expect(glowCoverage(oval, x, (h * AURORA_GLOW_MAX_VH) / 100, w, h)).toBe(0);
          }
        }
      }
    });

    it('el resplandor de la variante B: 0,42 en claro y 0,32 en oscuro', () => {
      expect(AURORA_GLOW_ALPHA).toEqual({ light: 0.42, dark: 0.32, mobileLight: 0.42, mobileDark: 0.32 });
    });

    it('el resplandor se escribe una vez, con una parada por punto de la caída', () => {
      const css = glowGradient();
      expect(css.match(/radial-gradient/g)).toHaveLength(AURORA_GLOW_OVALS.length);
      expect(css.match(/var\(--aurora-glow-alpha\)/g)).toHaveLength(AURORA_GLOW_OVALS.length * FALLOFF.length);
      expect(Object.keys(glowToneVars('dark'))).toHaveLength(AURORA_GLOW_OVALS.length);
    });

    it('el grano pesa menos de 15 KB y es el que genera el script', async () => {
      const { grainPng } = await import('../scripts/build-grain');
      const { readFileSync } = await import('node:fs');
      const file = readFileSync(new URL(`../public${AURORA_GRAIN.src}`, import.meta.url));
      expect(file.length).toBeLessThanOrEqual(15 * 1024);
      expect(file.equals(grainPng())).toBe(true);
      expect(file.readUInt32BE(16)).toBe(AURORA_GRAIN.size);
    });
  });

  describe('modelo', () => {
    it('viva llega más lejos que tranquila', () => {
      const blob = AURORA_BLOBS.find((b) => b.name === 'abajo-centro');
      if (!blob) throw new Error('sin abajo-centro');
      const [w, h] = [1440, 900];
      // Un punto a la derecha del reposo, fuera del alcance de tranquila.
      const reach = (level: 'tranquila' | 'viva') => {
        for (let x = w; x > 0; x -= 4) if (maxCoverage(blob, x, h, w, h, level) > 0) return x;
        return 0;
      };
      expect(reach('viva')).toBeGreaterThan(reach('tranquila'));
    });

    it('en el centro en reposo, la mancha llega con todo su alfa (reduced-motion)', () => {
      const [blob] = AURORA_BLOBS;
      if (!blob) throw new Error('sin manchas');
      const [w, h] = [1440, 900];
      expect(maxCoverage(blob, (blob.x * w) / 100, (blob.y * h) / 100, w, h)).toBeCloseTo(1);
    });

    it('lejos de todas las manchas y del resplandor, el color es el del lienzo con el grano', () => {
      const box = colorBox('#f0e7db', 'light', -5000, -5000, 1440, 900);
      const o = AURORA_GRAIN.opacity.light;
      parseHex('#f0e7db').forEach((c, i) => {
        expect(box.lo[i as 0]).toBeCloseTo(c * (1 - o));
        expect(box.hi[i as 0]).toBeCloseTo(c * (1 - o) + o);
      });
    });

    it('worstContrast toma el extremo de la caja más cercano al texto', () => {
      const white = parseHex('#ffffff');
      const black = parseHex('#000000');
      expect(worstContrast('#000000', { lo: white, hi: white })).toBeCloseTo(21);
      expect(worstContrast('#000000', { lo: black, hi: white })).toBe(1);
      expect(worstContrast(palette.light.fg, { lo: parseHex(palette.light.bg), hi: white })).toBeCloseTo(
        worstContrast(palette.light.fg, { lo: parseHex(palette.light.bg), hi: parseHex(palette.light.bg) }),
      );
    });
  });
});
