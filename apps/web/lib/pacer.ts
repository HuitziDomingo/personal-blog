/**
 * Espacia peticiones con un cubo de fichas, como el rate limit de la API
 * (ADR-010): `burst` salen de inmediato y las siguientes esperan una ficha, que
 * se repone a `perMinute`. El build lo usa para no pasar la ráfaga anónima por
 * IP de la API, sin importar cuántas páginas pidan datos.
 */
export type Pacer = () => Promise<void>;

export interface PacerClock {
  now: () => number;
  sleep: (ms: number) => Promise<void>;
}

export function createPacer(burst: number, perMinute: number, clock: PacerClock): Pacer {
  if (!Number.isInteger(burst) || burst < 1 || !(perMinute > 0)) {
    throw new Error(`createPacer: burst must be a positive integer and perMinute positive, got ${String(burst)} and ${String(perMinute)}`);
  }

  const msPerToken = 60_000 / perMinute;
  let tokens = burst;
  let last = clock.now();
  // Las esperas se encadenan: cada petición reserva su ficha en orden de
  // llegada, así dos que esperan a la vez no se llevan la misma.
  let queue = Promise.resolve();

  const take = async (): Promise<void> => {
    const now = clock.now();
    tokens = Math.min(burst, tokens + (now - last) / msPerToken);
    last = now;
    if (tokens < 1) {
      const wait = Math.ceil((1 - tokens) * msPerToken);
      await clock.sleep(wait);
      tokens = Math.min(burst, tokens + (clock.now() - last) / msPerToken);
      last = clock.now();
    }
    tokens -= 1;
  };

  return () => {
    const turn = queue.then(take);
    queue = turn.catch(() => undefined);
    return turn;
  };
}
