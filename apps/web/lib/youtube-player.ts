// La entrada ./youtube no trae DOMPurify ni marked: es lo único del paquete
// que llega al navegador.
import { YOUTUBE_ID, youtubeEmbedUrl } from '@personal-blog/markdown/youtube';

/**
 * El clic en la fachada de un video (ADR-042, punto 17): en lugar de ir a
 * YouTube, la cambia por el reproductor de youtube-nocookie.com. Antes del
 * clic no se carga nada de YouTube. Con Ctrl, Cmd, Mayús o el botón del
 * medio, el navegador abre el link como siempre.
 *
 * Devuelve el iframe creado, o null si el clic no era sobre una fachada.
 */
export function playYouTube(event: MouseEvent): HTMLIFrameElement | null {
  if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
    return null;
  }

  const target = event.target;
  const link = target instanceof Element ? target.closest<HTMLAnchorElement>('a.youtube-embed-link[data-youtube-id]') : null;
  const id = link?.getAttribute('data-youtube-id') ?? '';
  // El ID salió de un link validado en el servidor; se comprueba otra vez
  // antes de ponerlo en una URL.
  if (link === null || !YOUTUBE_ID.test(id)) {
    return null;
  }

  event.preventDefault();

  const iframe = link.ownerDocument.createElement('iframe');
  iframe.src = youtubeEmbedUrl(id);
  iframe.title = link.querySelector('.youtube-embed-title')?.textContent ?? 'Video de YouTube';
  // Sin referrerpolicy="no-referrer": el reproductor necesita el origen de la
  // página, que ya envía Referrer-Policy: strict-origin-when-cross-origin.
  iframe.setAttribute('allow', 'autoplay; encrypted-media; picture-in-picture; fullscreen');
  iframe.setAttribute('allowfullscreen', '');
  iframe.className = 'youtube-embed-player';

  link.replaceWith(iframe);
  iframe.focus();

  return iframe;
}
