/**
 * Videos de YouTube en el contenido (ADR-042, parte 2). Un video es un link
 * solo en su párrafo con la forma canónica `https://www.youtube.com/watch?v=ID`.
 * Sobre el HTML ya sanitizado, ese párrafo se cambia por una fachada: un link
 * a YouTube con una miniatura y el título. El reproductor de
 * youtube-nocookie.com lo crea la web solo al hacer clic.
 *
 * La fachada la escribe este código con el ID validado y el título como texto
 * (`textContent`), nunca HTML copiado del Markdown: la allowlist de la
 * sanitización no cambia.
 */

/** El `href` exacto que se reconoce (ADR-042, punto 15). */
export const YOUTUBE_WATCH_URL = /^https:\/\/www\.youtube\.com\/watch\?v=([A-Za-z0-9_-]{11})$/;

/** Un ID de video: 11 caracteres de `[A-Za-z0-9_-]`. */
export const YOUTUBE_ID = /^[A-Za-z0-9_-]{11}$/;

/** El título más largo que acepta el botón del editor (ADR-042, punto 14). */
export const YOUTUBE_TITLE_MAX_LENGTH = 200;

/** La URL canónica que guarda el Markdown para un ID. */
export function youtubeWatchUrl(id: string): string {
  return `https://www.youtube.com/watch?v=${id}`;
}

/** La miniatura del video; la sirve `i.ytimg.com`, dentro de `img-src https:`. */
export function youtubeThumbnailUrl(id: string): string {
  return `https://i.ytimg.com/vi/${id}/hqdefault.jpg`;
}

/** La URL del reproductor sin cookies, que la web carga al hacer clic (ADR-042, punto 17). */
export function youtubeEmbedUrl(id: string): string {
  return `https://www.youtube-nocookie.com/embed/${id}?autoplay=1`;
}

/**
 * El ID del video si el párrafo es solo un link de YouTube con la forma
 * canónica y un texto, o null. Espacios alrededor del link no cuentan.
 */
function videoOf(paragraph: Element): { id: string; title: string } | null {
  let link: Element | null = null;
  for (const node of paragraph.childNodes) {
    if (node.nodeType === 3 && (node.textContent ?? '').trim() === '') {
      continue;
    }
    if (link !== null || node.nodeType !== 1 || (node as Element).tagName !== 'A') {
      return null;
    }
    link = node as Element;
  }

  const id = YOUTUBE_WATCH_URL.exec(link?.getAttribute('href') ?? '')?.[1];
  const title = (link?.textContent ?? '').trim();
  if (id === undefined || title === '') {
    return null;
  }

  return { id, title: title.slice(0, YOUTUBE_TITLE_MAX_LENGTH) };
}

function facade(document: Document, { id, title }: { id: string; title: string }): HTMLElement {
  const figure = document.createElement('figure');
  figure.setAttribute('class', 'youtube-embed');

  // Sin JavaScript, el link abre el video en YouTube.
  const link = document.createElement('a');
  link.setAttribute('class', 'youtube-embed-link');
  link.setAttribute('href', youtubeWatchUrl(id));
  link.setAttribute('target', '_blank');
  link.setAttribute('rel', 'noopener noreferrer');
  link.setAttribute('data-youtube-id', id);

  // Nunca con prioridad: no compite con la portada por el LCP (ADR-042, punto 18).
  const thumbnail = document.createElement('img');
  thumbnail.setAttribute('class', 'youtube-embed-thumbnail');
  thumbnail.setAttribute('src', youtubeThumbnailUrl(id));
  thumbnail.setAttribute('alt', '');
  thumbnail.setAttribute('width', '480');
  thumbnail.setAttribute('height', '360');
  thumbnail.setAttribute('loading', 'lazy');
  thumbnail.setAttribute('decoding', 'async');

  const play = document.createElement('span');
  play.setAttribute('class', 'youtube-embed-play');
  play.setAttribute('aria-hidden', 'true');

  const caption = document.createElement('span');
  caption.setAttribute('class', 'youtube-embed-title');
  caption.textContent = title;

  link.append(thumbnail, play, caption);
  figure.append(link);

  return figure;
}

/** Cambia cada párrafo de video por su fachada, en el lugar. */
export function embedYouTubeIn(root: Element): void {
  const document = root.ownerDocument;
  for (const paragraph of [...root.querySelectorAll('p')]) {
    const video = videoOf(paragraph);
    if (video !== null) {
      paragraph.replaceWith(facade(document, video));
    }
  }
}
