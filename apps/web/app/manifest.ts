import type { MetadataRoute } from 'next';

import { palette } from '@/lib/brand';
import { es } from '@/lib/content/es';
import { profile } from '@/lib/site';

/**
 * Manifiesto web (`/manifest.webmanifest`, BLOG-164): nombre e íconos del
 * escudo para «Añadir a la pantalla de inicio». Los PNG los genera
 * `node scripts/build-icons.mjs`; el maskable deja el escudo dentro de la
 * zona segura (círculo del 80 %).
 */
export default function manifest(): MetadataRoute.Manifest {
  return {
    name: profile.name,
    short_name: profile.shortName,
    description: es.siteDescription,
    lang: 'es',
    start_url: '/',
    scope: '/',
    display: 'browser',
    background_color: palette.light.bg,
    theme_color: palette.light.bg,
    icons: [
      { src: '/icons/icon-192.png', sizes: '192x192', type: 'image/png', purpose: 'any' },
      { src: '/icons/icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'any' },
      { src: '/icons/icon-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
    ],
  };
}
