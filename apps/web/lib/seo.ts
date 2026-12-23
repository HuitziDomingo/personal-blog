import type { Metadata } from 'next';

import { localizedPath } from './content/routes';
import { toSiteIso } from './format';
import { OG_SIZE, OG_TYPE } from './og';
import type { Locale } from './content/types';
import { profile } from './site';

/**
 * Feed RSS. Va en `alternates` de cada página porque Next no fusiona
 * `alternates` entre layout y página: la canónica de la página lo borraría.
 */
export const RSS_ALTERNATE = { 'application/rss+xml': [{ url: '/feed.xml', title: `Blog de ${profile.shortName}` }] };

/**
 * Imagen para redes con medidas, tipo y texto alternativo: sin `width` y
 * `height`, WhatsApp y otros no reservan la vista grande (BLOG-232).
 */
export interface OgImage {
  url: string;
  alt: string;
  width?: number;
  height?: number;
  type?: string;
}

/** Imagen Open Graph por defecto (app/og.png/route.tsx), 1200 × 630. */
export const DEFAULT_OG_IMAGE = {
  url: '/og.png',
  ...OG_SIZE,
  type: OG_TYPE,
  alt: `${profile.name}, desarrollador full-stack: huitzi.xyz`,
} as const;

/**
 * La imagen para redes de un post (app/(es)/blog/[slug]/og.png): su título
 * sobre la tarjeta de la marca, sin la portada (ADR-029; #278).
 */
export function postSocialImage(slug: string, title: string): OgImage {
  return { url: `/blog/${slug}/og.png`, ...OG_SIZE, type: OG_TYPE, alt: `«${title}», artículo del blog de ${profile.shortName}` };
}

/** La misma imagen con la descripción en inglés (app/(en)/en/og.png/route.tsx). */
export const EN_OG_IMAGE = {
  ...DEFAULT_OG_IMAGE,
  url: '/en/og.png',
  alt: `${profile.name}, full-stack developer: huitzi.xyz`,
} as const;

export interface PageSeo {
  title: string;
  description: string;
  /** Ruta canónica, empezando por `/`. */
  path: string;
  /** Idioma de la página; por defecto, español. */
  locale?: Locale;
  /**
   * La misma página en cada idioma, para `hreflang` (ADR-024, punto 5). Sin
   * esto, la página solo existe en su idioma (el blog).
   */
  languages?: Readonly<Record<Locale, string>>;
  /** Locale de Open Graph; por defecto, `es_MX`. */
  ogLocale?: string;
  type?: 'website' | 'article';
  image?: OgImage;
  publishedTime?: string;
  modifiedTime?: string;
  tags?: readonly string[];
}

/**
 * Metadata completa de una página: canónica, Open Graph y Twitter. Next no
 * fusiona `openGraph` entre layout y página (la página lo reemplaza entero),
 * así que cada página la pide aquí. Las URLs relativas se resuelven con
 * `metadataBase` del layout.
 */
export function pageMetadata(seo: PageSeo): Metadata {
  const image = seo.image ?? (seo.locale === 'en' ? EN_OG_IMAGE : DEFAULT_OG_IMAGE);
  const isArticle = seo.type === 'article';

  return {
    title: seo.title,
    description: seo.description,
    alternates: { canonical: seo.path, languages: hreflang(seo), types: RSS_ALTERNATE },
    openGraph: {
      title: seo.title,
      description: seo.description,
      url: seo.path,
      siteName: profile.shortName,
      locale: seo.ogLocale ?? 'es_MX',
      images: [image],
      ...(isArticle
        ? {
            type: 'article',
            authors: [profile.name],
            ...(seo.publishedTime ? { publishedTime: toSiteIso(seo.publishedTime) } : {}),
            ...(seo.modifiedTime ? { modifiedTime: toSiteIso(seo.modifiedTime) } : {}),
            ...(seo.tags ? { tags: [...seo.tags] } : {}),
          }
        : { type: 'website' }),
    },
    twitter: {
      card: 'summary_large_image',
      title: seo.title,
      description: seo.description,
      images: [{ url: image.url, alt: image.alt }],
    },
  };
}

/**
 * Alternativas `hreflang` de una página: cada idioma en que existe, más
 * `x-default` hacia el español (ADR-024, punto 5).
 */
export function hreflang(seo: Pick<PageSeo, 'path' | 'locale' | 'languages'>): Record<string, string> {
  const languages = seo.languages ?? { [seo.locale ?? 'es']: seo.path };
  const spanish = languages['es'];

  return { ...languages, ...(spanish ? { 'x-default': spanish } : {}) };
}


export interface SitemapEntry {
  url: string;
  lastModified?: string;
  changeFrequency?: 'daily' | 'weekly' | 'monthly' | 'yearly';
  priority?: number;
  /** La misma página en cada idioma (ADR-024, punto 5). */
  alternates?: { languages: Record<string, string> };
}

/**
 * Páginas fijas, trabajos y posts publicados, con URLs absolutas. Las páginas
 * del portafolio van en los dos idiomas, cada una con sus alternativas; el
 * blog solo en español (ADR-024, puntos 1 y 5).
 */
export function sitemapEntries(
  site: string,
  workIds: readonly string[],
  posts: readonly { slug: string; updatedAt: string }[],
  /** Ruta de las reglas de los comentarios; solo con los comentarios encendidos. */
  commentRulesPath?: string,
): SitemapEntry[] {
  const base = site.replace(/\/+$/, '');
  const lastPost = posts.map((post) => post.updatedAt).sort().at(-1);

  const bothLanguages = (
    path: string,
    changeFrequency: NonNullable<SitemapEntry['changeFrequency']>,
    priority: number,
  ): SitemapEntry[] => {
    const spanish = path === '/' ? `${base}/` : `${base}${path}`;
    const english = `${base}${localizedPath('en', path)}`;
    const alternates = { languages: { es: spanish, en: english, 'x-default': spanish } };

    return [
      { url: spanish, changeFrequency, priority, alternates },
      { url: english, changeFrequency, priority, alternates },
    ];
  };

  return [
    ...bothLanguages('/', 'weekly', 1),
    { url: `${base}/blog`, changeFrequency: 'daily', priority: 0.9, ...(lastPost ? { lastModified: toSiteIso(lastPost) } : {}) },
    ...bothLanguages('/works', 'yearly', 0.6),
    ...bothLanguages('/cv', 'monthly', 0.7),
    ...workIds.flatMap((id) => bothLanguages(`/works/${id}`, 'yearly', 0.5)),
    ...posts.map((post) => ({
      url: `${base}/blog/${post.slug}`,
      lastModified: toSiteIso(post.updatedAt),
      changeFrequency: 'monthly' as const,
      priority: 0.8,
    })),
    ...(commentRulesPath ? [{ url: `${base}${commentRulesPath}`, changeFrequency: 'yearly' as const, priority: 0.3 }] : []),
  ];
}

export interface RobotsConfig {
  rules: { userAgent: string; allow?: string; disallow?: string };
  sitemap?: string;
}

/**
 * Producción se indexa; los despliegues de preview de Vercel no, para que no
 * compitan con huitzi.xyz en los buscadores.
 */
export function robotsConfig(site: string, env: Readonly<Record<string, string | undefined>>): RobotsConfig {
  const vercelEnv = env['VERCEL_ENV'];
  if (vercelEnv !== undefined && vercelEnv !== 'production') {
    return { rules: { userAgent: '*', disallow: '/' } };
  }

  return { rules: { userAgent: '*', allow: '/' }, sitemap: `${site.replace(/\/+$/, '')}/sitemap.xml` };
}
