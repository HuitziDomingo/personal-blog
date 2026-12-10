import { describe, expect, it } from 'vitest';

import { createPacer, type PacerClock } from './pacer';

/** Reloj falso (ADR-015): sleep avanza el tiempo y registra cada espera. */
function fakeClock(): PacerClock & { sleeps: number[]; advance: (ms: number) => void } {
  let now = 0;
  const sleeps: number[] = [];
  return {
    sleeps,
    now: () => now,
    sleep: (ms) => {
      sleeps.push(ms);
      now += ms;
      return Promise.resolve();
    },
    advance: (ms) => {
      now += ms;
    },
  };
}

describe('createPacer', () => {
  it('deja pasar la ráfaga sin esperar y espacia las siguientes al ritmo de reposición', async () => {
    const clock = fakeClock();
    const pace = createPacer(3, 60, clock);

    await Promise.all(Array.from({ length: 5 }, () => pace()));

    // 3 de inmediato; las otras 2, una ficha por segundo (60 por minuto).
    expect(clock.sleeps).toEqual([1000, 1000]);
  });

  it('nunca pasa de burst en ninguna ventana: 22 peticiones con ráfaga de 20 tardan 2 s más', async () => {
    const clock = fakeClock();
    const pace = createPacer(20, 60, clock);
    const times: number[] = [];

    await Promise.all(
      Array.from({ length: 22 }, async () => {
        await pace();
        times.push(clock.now());
      }),
    );

    expect(times.filter((t) => t === 0)).toHaveLength(20);
    expect(Math.max(...times)).toBe(2000);
  });

  it('las fichas se reponen con el tiempo, hasta burst', async () => {
    const clock = fakeClock();
    const pace = createPacer(2, 60, clock);

    await pace();
    await pace();
    clock.advance(10_000);
    await pace();
    await pace();
    expect(clock.sleeps).toEqual([]);

    await pace();
    expect(clock.sleeps).toEqual([1000]);
  });

  it('rechaza una configuración inválida', () => {
    expect(() => createPacer(0, 60, fakeClock())).toThrow('positive integer');
    expect(() => createPacer(2, 0, fakeClock())).toThrow('perMinute positive');
  });
});
