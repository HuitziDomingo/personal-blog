import type { SiteContent } from '@/lib/content/types';

import { COMPACT_MAX_WIDTH, IslandHero } from './island-hero';

/**
 * La isla de la portada en otra página (BLOG-235): el mismo componente, más
 * chica y sin prioridad (no es el LCP). Los textos son los de la portada.
 */
export function PageIsland({ content, maxWidth = COMPACT_MAX_WIDTH }: { content: SiteContent; maxWidth?: number }) {
  const { island } = content.ui.home;

  return <IslandHero alt={island.alt} controls={island} maxWidth={maxWidth} priority={false} />;
}
