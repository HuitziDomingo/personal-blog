import { YOUTUBE_ID, YOUTUBE_TITLE_MAX_LENGTH, youtubeWatchUrl } from '@personal-blog/markdown/youtube';

export { YOUTUBE_TITLE_MAX_LENGTH };

/** Hosts de YouTube que acepta el botón de video (ADR-042, punto 14). */
const YOUTUBE_HOSTS = new Set(['youtube.com', 'www.youtube.com', 'm.youtube.com']);
const NOCOOKIE_HOSTS = new Set(['youtube-nocookie.com', 'www.youtube-nocookie.com']);

/** Rutas con el ID en el segundo segmento, con o sin barra final. */
const ID_PATH = /^\/(shorts|live|embed)\/([^/]+)\/?$/;

/**
 * El ID del video de una URL de YouTube que pegó el autor, o null si no es
 * una de las formas aceptadas (ADR-042, punto 14): solo `https:`, sin
 * credenciales ni puerto, y `youtube.com/watch?v=ID`, `youtu.be/ID`,
 * `youtube.com/shorts/ID`, `youtube.com/live/ID`, `youtube.com/embed/ID` o
 * `youtube-nocookie.com/embed/ID`. El resto de parámetros (lista, tiempo de
 * inicio, seguimiento) se descarta.
 */
export function youtubeVideoId(input: string): string | null {
  let url: URL;
  try {
    url = new URL(input.trim());
  } catch {
    return null;
  }
  if (url.protocol !== 'https:' || url.username !== '' || url.password !== '' || url.port !== '') {
    return null;
  }

  const host = url.hostname.toLowerCase();
  let id: string | null | undefined;
  if (host === 'youtu.be') {
    id = /^\/([^/]+)\/?$/.exec(url.pathname)?.[1];
  } else if (YOUTUBE_HOSTS.has(host)) {
    id = url.pathname === '/watch' || url.pathname === '/watch/' ? url.searchParams.get('v') : ID_PATH.exec(url.pathname)?.[2];
  } else if (NOCOOKIE_HOSTS.has(host)) {
    const match = ID_PATH.exec(url.pathname);
    id = match?.[1] === 'embed' ? match[2] : undefined;
  }

  return id !== null && id !== undefined && YOUTUBE_ID.test(id) ? id : null;
}

/** La URL canónica que guarda el Markdown, o null si la entrada no es válida. */
export function canonicalYouTubeUrl(input: string): string | null {
  const id = youtubeVideoId(input);
  return id === null ? null : youtubeWatchUrl(id);
}
