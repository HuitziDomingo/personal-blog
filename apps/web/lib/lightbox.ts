/**
 * Lo que comparten el servidor, que marca las imágenes del post, y el lightbox
 * del navegador (components/image-lightbox.tsx). Los `data-*` solo los escribe
 * código propio: la allowlist de packages/markdown los quita del Markdown.
 */
export const LIGHTBOX_ATTR = 'data-lightbox';
/** La versión grande, si no es la misma que ya se ve en la página. */
export const LIGHTBOX_SRC_ATTR = 'data-lightbox-src';
export const LIGHTBOX_SRCSET_ATTR = 'data-lightbox-srcset';
/** Una leyenda además del texto alternativo, como la de las portadas con IA. */
export const LIGHTBOX_NOTE_ATTR = 'data-lightbox-note';

/** El nombre accesible del botón. Una imagen decorativa no tiene texto alternativo. */
export function lightboxLabel(alt: string): string {
  return alt.trim() === '' ? 'Ampliar imagen' : `Ampliar imagen: ${alt}`;
}

export interface LightboxImage {
  src: string;
  srcSet: string | null;
  alt: string;
  note: string | null;
  /** Lo que ya se ve en la página: ocupa el sitio mientras carga la grande. */
  thumbnail: string | null;
  /** Medidas en px, si la imagen de la página ya cargó. */
  size: { width: number; height: number } | null;
  /** Ancho máximo: una imagen del contenido no se agranda más que su tamaño real. */
  maxWidth: number | null;
}

/** La imagen de un botón, leída al abrir: antes no se pide nada. */
export function lightboxImageOf(button: Element): LightboxImage | null {
  const img = button.querySelector('img');
  if (img === null) {
    return null;
  }

  const large = button.getAttribute(LIGHTBOX_SRC_ATTR);
  const loaded = img.complete && img.naturalWidth > 0 && img.naturalHeight > 0;

  return {
    src: large ?? img.src,
    srcSet: button.getAttribute(LIGHTBOX_SRCSET_ATTR),
    alt: img.alt,
    note: button.getAttribute(LIGHTBOX_NOTE_ATTR),
    thumbnail: loaded ? img.currentSrc || img.src : null,
    size: loaded ? { width: img.naturalWidth, height: img.naturalHeight } : null,
    maxWidth: loaded && large === null ? img.naturalWidth : null,
  };
}
