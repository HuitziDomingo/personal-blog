import type { components } from '@personal-blog/api-types';

import { createLimiter, type Limiter } from './concurrency';
import { apiBaseUrl, isBuildPhase, REVALIDATE_SECONDS } from './config';
import { isValidSlug } from './slug';

export type Post = components['schemas']['Post'];
export type PostPage = components['schemas']['PostPage'];
export type PostSummary = components['schemas']['PostSummary'];
export type PublicComment = components['schemas']['PublicComment'];
export type PublicCommentPage = components['schemas']['PublicCommentPage'];
export type CurrentCVs = components['schemas']['CurrentCVs'];

/** Máximo de `limit` en el contrato. */
const MAX_LIMIT = 100;
/**
 * Reintentos de un 429 durante el build, y espera máxima por intento: 2 × 10 s
 * dejan margen dentro del staticPageGenerationTimeout de Next (60 s), contando
 * la cola del límite de concurrencia.
 */
const BUILD_RETRIES = 2;
const MAX_RETRY_WAIT_MS = 10_000;
/**
 * Peticiones a la API a la vez, por proceso (BLOG-104). Next genera con varios
 * workers, y cada uno tiene su propio límite.
 */
export const MAX_CONCURRENT_REQUESTS = 4;

/**
 * La API no respondió como se esperaba (429, 5xx, red). Nunca se convierte en
 * un 404: se lanza, y Next conserva la última versión buena de la página.
 */
export class ApiUnavailableError extends Error {
  constructor(
    readonly status: number | null,
    message: string,
    options?: ErrorOptions,
  ) {
    super(message, options);
    this.name = 'ApiUnavailableError';
  }
}

export interface ApiDeps {
  fetch: (url: URL, init: RequestInit & { next?: { revalidate: number } }) => Promise<Response>;
  sleep: (ms: number) => Promise<void>;
  /** Limita las peticiones en vuelo; solo envuelve el fetch, nunca la espera de un 429. */
  limit: Limiter;
  /** Origen de la API, o null para construir sin ella. */
  baseUrl: string | null;
  isBuild: boolean;
}

export interface PostsApi {
  listPublished(page?: { limit?: number; offset?: number }): Promise<PostPage>;
  publishedSummaries(): Promise<PostSummary[]>;
  publishedSlugs(): Promise<string[]>;
  getPublished(slug: string): Promise<Post | null>;
  approvedComments(slug: string): Promise<PublicCommentPage>;
  currentCvPdfs(): Promise<CurrentCVs>;
}

function retryAfterMs(response: Response): number {
  const seconds = Number(response.headers.get('Retry-After'));

  return Number.isFinite(seconds) && seconds > 0 ? Math.min(seconds * 1000, MAX_RETRY_WAIT_MS) : 1000;
}

export function createPostsApi(deps: ApiDeps): PostsApi {
  /** GET con la caché de Next. Devuelve null solo ante un 404 de la API. */
  async function get<T>(path: string, query: Record<string, number> = {}): Promise<T | null> {
    if (deps.baseUrl === null) {
      throw new Error('get called without an API');
    }

    const url = new URL(path, deps.baseUrl);
    for (const [name, value] of Object.entries(query)) {
      url.searchParams.set(name, String(value));
    }

    for (let attempt = 0; ; attempt++) {
      let response: Response;
      try {
        response = await deps.limit(() => deps.fetch(url, { next: { revalidate: REVALIDATE_SECONDS } }));
      } catch (cause) {
        throw new ApiUnavailableError(null, `GET ${url.pathname}: network error`, { cause });
      }

      if (response.ok) {
        return (await response.json()) as T;
      }
      if (response.status === 404) {
        return null;
      }
      // El build sí puede esperar: un 429 ahí no debe tirar el despliegue.
      if (response.status === 429 && deps.isBuild && attempt < BUILD_RETRIES) {
        await deps.sleep(retryAfterMs(response));
        continue;
      }

      throw new ApiUnavailableError(response.status, `GET ${url.pathname}: ${String(response.status)}`);
    }
  }

  async function listPublished({ limit = 20, offset = 0 } = {}): Promise<PostPage> {
    if (deps.baseUrl === null) {
      return { items: [], total: 0, limit, offset };
    }

    const page = await get<PostPage>('/api/v1/posts', { limit, offset });
    if (page === null) {
      throw new ApiUnavailableError(404, 'GET /api/v1/posts: 404');
    }

    return page;
  }

  /**
   * Todos los posts publicados, sin contenido, el más reciente primero. Con la
   * caché de Next cuesta como mucho una pasada por minuto, sin importar cuántas
   * páginas la pidan (posts, sitemap).
   */
  async function publishedSummaries(): Promise<PostSummary[]> {
    const posts: PostSummary[] = [];
    for (let offset = 0; ; offset += MAX_LIMIT) {
      const page = await listPublished({ limit: MAX_LIMIT, offset });
      posts.push(...page.items);
      if (page.items.length < MAX_LIMIT || posts.length >= page.total) {
        return posts;
      }
    }
  }

  /** Los slugs de publishedSummaries(), con las mismas peticiones. */
  async function publishedSlugs(): Promise<string[]> {
    return (await publishedSummaries()).map((post) => post.slug);
  }

  /**
   * Un post publicado por su slug, o null si no existe. Un slug que no cumple
   * el contrato o que no está en la lista de publicados no llega a la API: un
   * slug inventado no gasta el cupo de las IPs de Vercel.
   */
  async function getPublished(slug: string): Promise<Post | null> {
    if (!isValidSlug(slug) || deps.baseUrl === null) {
      return null;
    }
    if (!(await publishedSlugs()).includes(slug)) {
      return null;
    }

    return get<Post>(`/api/v1/posts/${slug}`);
  }

  /**
   * Los comentarios aprobados de un post publicado (ADR-022, punto 6), con la
   * misma caché de Next que el post. Una sola página de 100: más que eso en un
   * post es improbable, y el total permite decir cuántos quedan fuera. Un 404
   * (post no publicado) da una página vacía, que no sabe si la moderación con
   * IA está encendida: dice que sí, para que el aviso avise de más.
   */
  async function approvedComments(slug: string): Promise<PublicCommentPage> {
    const empty: PublicCommentPage = { items: [], total: 0, limit: MAX_LIMIT, offset: 0, aiModeration: true };
    if (!isValidSlug(slug) || deps.baseUrl === null) {
      return empty;
    }

    return (await get<PublicCommentPage>(`/api/v1/posts/${slug}/comments`, { limit: MAX_LIMIT, offset: 0 })) ?? empty;
  }

  /**
   * La URL del PDF vigente de cada idioma (ADR-028, punto 8), con la misma
   * caché que el resto. Sin API o con un 404, ninguno: la página del CV no
   * muestra el botón de descarga. Los demás errores se lanzan, como siempre.
   */
  async function currentCvPdfs(): Promise<CurrentCVs> {
    if (deps.baseUrl === null) {
      return {};
    }

    return (await get<CurrentCVs>('/api/v1/cv')) ?? {};
  }

  return { listPublished, publishedSummaries, publishedSlugs, getPublished, approvedComments, currentCvPdfs };
}

/** El cliente de la app, con fetch y la configuración del entorno. */
export const postsApi: PostsApi = createPostsApi({
  fetch: (url, init) => fetch(url, init),
  sleep: (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
  // Siempre, no solo en el build: en runtime las regeneraciones de ISR son pocas
  // y cada página hace 1 o 2 peticiones, así que el límite no se nota, y un solo
  // camino es más simple de probar.
  limit: createLimiter(MAX_CONCURRENT_REQUESTS),
  get baseUrl() {
    return apiBaseUrl();
  },
  get isBuild() {
    return isBuildPhase();
  },
});
