import { Box, Text } from '@chakra-ui/react';
import { getImageProps } from 'next/image';

import { AI_COVER_CAPTION, type Cover } from '@/lib/cover';
import { LIGHTBOX_ATTR, LIGHTBOX_NOTE_ATTR, LIGHTBOX_SRC_ATTR, LIGHTBOX_SRCSET_ATTR, lightboxLabel } from '@/lib/lightbox';

import { BlurImage } from './blur-image';

/**
 * Caja de las portadas, 16:9. La API guarda la imagen del proveedor tal cual
 * (puede ser cuadrada): el recorte al centro lo hace aquí object-fit.
 */
export const COVER_WIDTH = 1024;
export const COVER_HEIGHT = 576;

/**
 * La portada de un post, servida con next/image desde /_next/image: la CSP no
 * cambia (ADR-026, punto 9). Si la generó una IA, lleva la leyenda (punto 6).
 * Con `blurDataUrl` (la miniatura que genera la API al guardarla), blur-up;
 * sin ella, sin placeholder.
 *
 * Va en un botón que abre el lightbox (BLOG-254) con la imagen entera, sin el
 * recorte, también desde /_next/image. Aquí solo se escriben sus URLs: el
 * navegador la pide al abrirlo.
 */
export function PostCover({ cover }: { cover: Cover }) {
  const { src, srcSet } = getImageProps({ src: cover.url, alt: '', width: COVER_WIDTH, height: COVER_HEIGHT, sizes: '100vw' }).props;
  const lightbox = {
    [LIGHTBOX_ATTR]: '',
    [LIGHTBOX_SRC_ATTR]: src,
    ...(srcSet ? { [LIGHTBOX_SRCSET_ATTR]: srcSet } : {}),
    ...(cover.aiGenerated ? { [LIGHTBOX_NOTE_ATTR]: AI_COVER_CAPTION } : {}),
  };

  return (
    <Box as="figure" m="0">
      {/* asChild: `chakra.button` no existe en un componente de servidor. */}
      <Box
        asChild
        display="block"
        width="100%"
        padding="0"
        cursor="zoom-in"
        borderRadius="xl"
        overflow="hidden"
        bg="brand.surface"
        borderWidth="1px"
        _focusVisible={{ outline: '3px solid', outlineColor: 'brand.accent', outlineOffset: '3px' }}
      >
        <button type="button" aria-haspopup="dialog" aria-label={lightboxLabel(cover.alt)} {...lightbox}>
          <BlurImage
            src={cover.url}
            alt={cover.alt}
            {...(cover.blurDataUrl ? { blurDataURL: cover.blurDataUrl } : {})}
            width={COVER_WIDTH}
            height={COVER_HEIGHT}
            sizes="(min-width: 768px) 70ch, calc(100vw - 2rem)"
            // Arriba del contenido: suele ser el elemento del LCP del post.
            preload
            fetchPriority="high"
            style={{ width: '100%', height: 'auto', aspectRatio: '16 / 9', objectFit: 'cover', display: 'block' }}
          />
        </button>
      </Box>
      {cover.aiGenerated && (
        <Text as="figcaption" mt="2" fontSize="sm" color="fg.muted">
          {AI_COVER_CAPTION}
        </Text>
      )}
    </Box>
  );
}
