/** Segundos que Next sirve una página desde caché antes de regenerarla (ADR-017). */
export const REVALIDATE_SECONDS = 60;

export type Env = Readonly<Record<string, string | undefined>>;

/** Posts que el build pregenera por defecto (ADR-020). */
export const DEFAULT_PRERENDER_LIMIT = 10;

/** Ráfaga anónima por IP de la API (ADR-010; sin cambios en ADR-016, punto 3). */
export const API_ANONYMOUS_BURST = 20;

/** Reposición del límite anónimo por IP de la API: 60 por minuto (ADR-010). */
export const API_ANONYMOUS_PER_MINUTE = 60;

/**
 * Posts que el build pregenera, los más recientes (ADR-020). El resto se genera
 * en su primera visita. Acota las peticiones del build a la API: 1 lista de
 * inicio + 1 lista de slugs por cada 100 publicados + N posts, que con el valor
 * por defecto queda por debajo de la ráfaga anónima de 20 por IP (ADR-010 y
 * ADR-016). Con comentarios, o con varios workers que piden la lista más de
 * una vez, pueden pasar la ráfaga: el build espacia las que sobran al ritmo de
 * la API y reintenta un 429 (BLOG-212).
 */
export function prerenderLimit(env: Env = process.env): number {
  const configured = env['WEB_PRERENDER_LIMIT'];
  if (configured === undefined || configured === '') {
    warnIfOverBurst(DEFAULT_PRERENDER_LIMIT, env);
    return DEFAULT_PRERENDER_LIMIT;
  }
  if (!/^\d+$/.test(configured)) {
    throw new Error(`WEB_PRERENDER_LIMIT must be a non-negative integer, got "${configured}"`);
  }

  const limit = Number(configured);
  warnIfOverBurst(limit, env);

  return limit;
}

/**
 * Peticiones del build a la API: lista de inicio + una página de slugs + los
 * posts (ADR-020, Consecuencias), y con comentarios una más por post. Las que
 * pasan la ráfaga anónima salen una por segundo: el build no truena, tarda más.
 */
export function buildRequests(limit: number, env: Env = process.env): number {
  return 2 + limit * (commentsEnabled(env) ? 2 : 1);
}

function warnIfOverBurst(limit: number, env: Env): void {
  const requests = buildRequests(limit, env);
  if (requests > API_ANONYMOUS_BURST) {
    console.warn(
      `WEB_PRERENDER_LIMIT=${String(limit)} needs about ${String(requests)} build requests, over the API anonymous burst (${String(API_ANONYMOUS_BURST)}): the build spaces the extra ${String(requests - API_ANONYMOUS_BURST)} at the API refill rate (about 1 per second)`,
    );
  }
}

/**
 * Origen de la API sin barra final, o `null` si se pidió construir sin API
 * (`WEB_SKIP_API=1`, solo para el build del CI). En producción `API_BASE_URL`
 * es obligatoria: sin ella el build falla en lugar de publicar un sitio vacío.
 */
export function apiBaseUrl(env: Env = process.env): string | null {
  if (env['WEB_SKIP_API'] === '1') {
    // En Vercel publicaría un sitio vacío y cachearía 404 en cada post.
    if (env['VERCEL']) {
      throw new Error('WEB_SKIP_API is only for CI builds, never on Vercel');
    }
    return null;
  }

  const configured = env['API_BASE_URL'];
  if (configured) {
    return configured.replace(/\/+$/, '');
  }
  if (env['NODE_ENV'] === 'production') {
    throw new Error('API_BASE_URL is required (or WEB_SKIP_API=1 to build without the API)');
  }

  return 'http://localhost:8080';
}

/** URL pública del sitio: decide qué links son internos. */
export function siteUrl(env: Env = process.env): string {
  return env['SITE_URL'] ?? 'https://huitzi.xyz';
}

/** `true` mientras corre `next build`: solo ahí se espacian y reintentan las peticiones. */
export function isBuildPhase(env: Env = process.env): boolean {
  return env['NEXT_PHASE'] === 'phase-production-build';
}

/**
 * Comentarios en los posts (ADR-022, punto 10). Apagados por defecto, igual
 * que `COMMENTS_ENABLED` de la API: con `false` la sección no se muestra, no se
 * piden comentarios a la API y la CSP no abre `connect-src` a la API. Debe
 * coincidir con el valor de la API; si la web los muestra y la API no, el
 * envío responde 404 y el formulario lo dice.
 */
export function commentsEnabled(env: Env = process.env): boolean {
  return env['COMMENTS_ENABLED'] === 'true';
}

/**
 * Origen al que el navegador envía los comentarios: el de la API, solo con
 * los comentarios encendidos y una API configurada. Es lo único que se agrega
 * a `connect-src` (ADR-022, punto 8).
 */
export function commentsApiOrigin(env: Env = process.env): string | null {
  if (!commentsEnabled(env)) {
    return null;
  }
  const base = apiBaseUrl(env);

  return base === null ? null : new URL(base).origin;
}

/**
 * Prefijo de las URLs de las portadas de los posts (ADR-026, punto 9), por
 * ejemplo `https://storage.googleapis.com/<bucket>/covers/`, o `null` sin
 * portadas. Es lo único que se agrega a `images.remotePatterns` de next/image:
 * no se escribe un bucket real en el código. Sin barra final se le agrega.
 * Una URL que no sea http o https, o con consulta o fragmento, hace fallar el
 * build.
 */
export function coverImagesBaseUrl(env: Env = process.env): URL | null {
  const configured = env['COVER_IMAGES_BASE_URL'];
  if (configured === undefined || configured === '') {
    return null;
  }

  let url: URL;
  try {
    url = new URL(configured);
  } catch {
    throw new Error(`COVER_IMAGES_BASE_URL must be an absolute URL, got "${configured}"`);
  }
  if ((url.protocol !== 'https:' && url.protocol !== 'http:') || url.search !== '' || url.hash !== '' || url.username !== '') {
    throw new Error(`COVER_IMAGES_BASE_URL must be an http(s) URL without query, fragment or credentials, got "${configured}"`);
  }
  if (!url.pathname.endsWith('/')) {
    url.pathname += '/';
  }

  return url;
}

/**
 * El prefijo de las imágenes subidas por el autor, `images/` (ADR-040), que
 * también pueden ser portada (ADR-042 y ADR-043): el hermano de `covers/` en
 * el mismo almacén. Solo existe si COVER_IMAGES_BASE_URL termina en `/covers/`;
 * si no, null y la web solo acepta COVER_IMAGES_BASE_URL.
 */
export function uploadedImagesBaseUrl(env: Env = process.env): URL | null {
  const base = coverImagesBaseUrl(env);
  if (base === null || !base.pathname.endsWith('/covers/')) {
    return null;
  }

  const images = new URL(base.href);
  images.pathname = `${base.pathname.slice(0, -'covers/'.length)}images/`;

  return images;
}

/**
 * El `remotePatterns` de next/image para las portadas: solo bajo su prefijo y,
 * si existe, el de las imágenes subidas (ADR-043).
 */
export function coverRemotePatterns(
  env: Env = process.env,
): { protocol: 'http' | 'https'; hostname: string; port: string; pathname: string; search: string }[] {
  return [coverImagesBaseUrl(env), uploadedImagesBaseUrl(env)]
    .filter((base): base is URL => base !== null)
    .map((base) => ({
      protocol: base.protocol === 'https:' ? 'https' : 'http',
      hostname: base.hostname,
      port: base.port,
      pathname: `${base.pathname}**`,
      search: '',
    }));
}
