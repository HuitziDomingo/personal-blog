import { Box, Flex } from '@chakra-ui/react';
import type { ReactNode } from 'react';

import type { SiteContent } from '@/lib/content/types';

import { IslandHero } from './island-hero';

/** Ancho de la isla del hero compacto, por breakpoint de Chakra (sm 480 px, md 768 px). */
export const PAGE_HERO_ISLAND_WIDTH = { base: 120, sm: 176, md: 240 } as const;

/**
 * Por debajo de sm (la isla de 120 px) el hero es siempre la imagen fija:
 * three.js no se descarga en móvil (BLOG-246).
 */
export const PAGE_HERO_STATIC_BELOW = 480;

/** `sizes` de la imagen fija del hero: el ancho de la isla en cada breakpoint. */
export function pageHeroSizes(desktopWidth: number): string {
  const { base, sm } = PAGE_HERO_ISLAND_WIDTH;
  return `(min-width: 768px) ${String(desktopWidth)}px, (min-width: 480px) ${String(sm)}px, ${String(base)}px`;
}

/**
 * El encabezado de la 404, el CV, el índice de trabajos y cada trabajo
 * (BLOG-245): el título a la izquierda y, a su lado, la isla de la portada en
 * chico, también en móvil, para que el contenido siga a la vista sin bajar.
 *
 * Es el mismo `IslandHero` de la portada con `priority={false}`: la imagen
 * fija es lazy y sin `fetchPriority`, el hueco guarda la proporción de la
 * imagen (CLS 0) y la escena arranca cuando el navegador queda libre. Con
 * reduced-motion, y siempre en móvil (BLOG-246), se queda la imagen fija. Los textos son los de la portada.
 */
export function PageHero({
  content,
  children,
  desktopWidth = PAGE_HERO_ISLAND_WIDTH.md,
}: {
  content: SiteContent;
  children: ReactNode;
  /** Ancho de la isla desde md, en px. */
  desktopWidth?: number;
}) {
  const { island } = content.ui.home;
  const { base, sm } = PAGE_HERO_ISLAND_WIDTH;

  return (
    // Arriba y no centrado: si el título cambia de alto al llegar la fuente
    // web, centrado se movería (CLS).
    <Flex align="start" gap={{ base: '4', md: '8' }} data-page-hero="">
      <Box flex="1" minW="0">
        {children}
      </Box>
      <Box flexShrink={0} w={{ base: `${String(base)}px`, sm: `${String(sm)}px`, md: `${String(desktopWidth)}px` }}>
        <IslandHero
          alt={island.alt}
          controls={island}
          maxWidth={desktopWidth}
          priority={false}
          sizes={pageHeroSizes(desktopWidth)}
          staticBelow={PAGE_HERO_STATIC_BELOW}
        />
      </Box>
    </Flex>
  );
}
