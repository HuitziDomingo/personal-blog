import { INLINE_IMAGE_TYPES, MAX_INLINE_IMAGE_BYTES } from '../../core/api/images-api';

/** Largo máximo del texto alternativo de una imagen en línea (ADR-040, punto 8). */
export const INLINE_IMAGE_ALT_MAX_LENGTH = 200;

/** El `accept` del selector de archivos: los tipos que la API acepta. */
export const INLINE_IMAGE_ACCEPT = INLINE_IMAGE_TYPES.join(',');

/**
 * Revisa en el navegador lo que la API va a rechazar de todos modos: tipo y
 * tamaño (ADR-040, punto 8). Así el error llega antes de subir 2 MB. El
 * formato real lo comprueba la API por los bytes: el tipo del archivo lo
 * decide el sistema del usuario.
 *
 * Devuelve el mensaje de error, o null si la imagen se puede subir.
 */
export function inlineImageFileProblem(file: File): string | null {
  if (!(INLINE_IMAGE_TYPES as readonly string[]).includes(file.type)) {
    return 'La imagen debe ser un JPEG o un PNG.';
  }

  if (file.size === 0) {
    return 'El archivo está vacío.';
  }

  if (file.size > MAX_INLINE_IMAGE_BYTES) {
    return 'La imagen pesa más de 2 MB.';
  }

  return null;
}
