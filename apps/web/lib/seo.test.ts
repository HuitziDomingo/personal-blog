import { describe, expect, it } from 'vitest';

import {
  DEFAULT_OG_IMAGE,
  EN_OG_IMAGE,
  hreflang,
  pageMetadata,
  postSocialImage,
  robotsConfig,
  RSS_ALTERNATE,
  sitemapEntries,
} from './seo';

const SITE = 'https://huitzi.xyz';

describe('social images (BLOG-232)', () => {
  it('gives the site images their size, type and alt text', () => {
    for (const image of [DEFAULT_OG_IMAGE, EN_OG_IMAGE]) {
      expect(image).toMatchObject({ width: 1200, height: 630, type: 'image/png' });
      expect(image.alt).not.toBe('');
    }
    expect(EN_OG_IMAGE.url).toBe('/en/og.png');
    expect(EN_OG_IMAGE.alt).toContain('full-stack developer');
  });

  it('points a post to its own 1200 × 630 image, not its cover', () => {
    expect(postSocialImage('mi-post', 'Mi post')).toEqual({
      url: '/blog/mi-post/og.png',
      width: 1200,
      height: 630,
      type: 'image/png',
      alt: '«Mi post», artículo del blog de Huitzitzili León',
    });
  });

  it('emits og:image:width, height, type and alt for a post', () => {
    const meta = pageMetadata({
      title: 'Mi post',
      description: 'D',
      path: '/blog/mi-post',
      type: 'article',
      image: postSocialImage('mi-post', 'Mi post'),
    });
    expect(meta.openGraph?.images).toEqual([postSocialImage('mi-post', 'Mi post')]);
    expect(meta.twitter).toMatchObject({
      images: [{ url: '/blog/mi-post/og.png', alt: '«Mi post», artículo del blog de Huitzitzili León' }],
    });
  });
});

describe('pageMetadata', () => {
  it('sets canonical, Open Graph and Twitter with the default image', () => {
    const meta = pageMetadata({ title: 'Blog', description: 'Posts', path: '/blog' });
    expect(meta.alternates?.canonical).toBe('/blog');
    expect(meta.alternates?.types).toEqual(RSS_ALTERNATE);
    expect(meta.openGraph).toMatchObject({ url: '/blog', type: 'website', images: [DEFAULT_OG_IMAGE] });
    expect(meta.twitter).toMatchObject({
      card: 'summary_large_image',
      images: [{ url: DEFAULT_OG_IMAGE.url, alt: DEFAULT_OG_IMAGE.alt }],
    });
  });

  it('describes an article with its own image, dates and tags', () => {
    const meta = pageMetadata({
      title: 'Post',
      description: 'Resumen',
      path: '/blog/post',
      type: 'article',
      image: { url: 'https://huitzi.xyz/img/a.webp', alt: 'A' },
      publishedTime: '2026-12-21T04:30:00Z',
      modifiedTime: '2026-12-22T05:00:00Z',
      tags: ['go'],
    });
    expect(meta.openGraph).toMatchObject({
      type: 'article',
      publishedTime: '2026-12-20T22:30:00-06:00',
      modifiedTime: '2026-12-21T23:00:00-06:00',
      tags: ['go'],
      images: [{ url: 'https://huitzi.xyz/img/a.webp', alt: 'A' }],
    });
    expect(meta.twitter).toMatchObject({ images: [{ url: 'https://huitzi.xyz/img/a.webp', alt: 'A' }] });
  });
});

describe('hreflang', () => {
  it('lists both languages and x-default in Spanish for a portfolio page', () => {
    expect(hreflang({ path: '/en/works', locale: 'en', languages: { es: '/works', en: '/en/works' } })).toEqual({
      es: '/works',
      en: '/en/works',
      'x-default': '/works',
    });
  });

  it('declares only Spanish for a page that exists only in Spanish', () => {
    expect(hreflang({ path: '/blog' })).toEqual({ es: '/blog', 'x-default': '/blog' });
  });
});

describe('pageMetadata by language', () => {
  it('uses the English Open Graph locale and image for an English page', () => {
    const meta = pageMetadata({
      title: 'Works',
      description: 'd',
      path: '/en/works',
      locale: 'en',
      ogLocale: 'en_US',
      languages: { es: '/works', en: '/en/works' },
    });
    expect(meta.alternates?.canonical).toBe('/en/works');
    expect(meta.alternates?.languages).toEqual({ es: '/works', en: '/en/works', 'x-default': '/works' });
    expect(meta.openGraph).toMatchObject({ locale: 'en_US', images: [EN_OG_IMAGE] });
  });
});

describe('sitemapEntries', () => {
  it('lists the comment rules only when a path is given, outside /blog', () => {
    expect(sitemapEntries(SITE, [], []).some((entry) => entry.url.includes('comentarios'))).toBe(false);
    const entries = sitemapEntries(SITE, [], [], '/comentarios/reglas');
    expect(entries.at(-1)?.url).toBe('https://huitzi.xyz/comentarios/reglas');
  });

  it('lists the portfolio in both languages, the blog and its posts', () => {
    const entries = sitemapEntries('https://huitzi.xyz/', ['debred'], [
      { slug: 'b', updatedAt: '2026-11-02T00:00:00Z' },
      { slug: 'a', updatedAt: '2026-11-05T00:00:00Z' },
    ]);
    expect(entries.map((entry) => entry.url)).toEqual([
      'https://huitzi.xyz/',
      'https://huitzi.xyz/en',
      'https://huitzi.xyz/blog',
      'https://huitzi.xyz/works',
      'https://huitzi.xyz/en/works',
      'https://huitzi.xyz/cv',
      'https://huitzi.xyz/en/resume',
      'https://huitzi.xyz/works/debred',
      'https://huitzi.xyz/en/works/debred',
      'https://huitzi.xyz/blog/b',
      'https://huitzi.xyz/blog/a',
    ]);
    const blog = entries.find((entry) => entry.url === 'https://huitzi.xyz/blog');
    expect(blog?.lastModified).toBe('2026-11-04T18:00:00-06:00');
    expect(blog).not.toHaveProperty('alternates');
    expect(entries.at(-1)?.lastModified).toBe('2026-11-04T18:00:00-06:00');
  });

  it('gives each portfolio page its alternates, with x-default in Spanish', () => {
    const entries = sitemapEntries(SITE, ['debred'], []);
    const languages = {
      es: 'https://huitzi.xyz/works/debred',
      en: 'https://huitzi.xyz/en/works/debred',
      'x-default': 'https://huitzi.xyz/works/debred',
    };
    expect(entries.find((entry) => entry.url === languages.es)?.alternates).toEqual({ languages });
    expect(entries.find((entry) => entry.url === languages.en)?.alternates).toEqual({ languages });
    expect(entries[0]?.alternates?.languages).toEqual({
      es: 'https://huitzi.xyz/',
      en: 'https://huitzi.xyz/en',
      'x-default': 'https://huitzi.xyz/',
    });
  });

  it('omits the blog date without posts', () => {
    const blog = sitemapEntries(SITE, [], []).find((entry) => entry.url === `${SITE}/blog`);
    expect(blog).not.toHaveProperty('lastModified');
  });
});

describe('robotsConfig', () => {
  it('allows crawling and points to the sitemap in production and locally', () => {
    const expected = { rules: { userAgent: '*', allow: '/' }, sitemap: 'https://huitzi.xyz/sitemap.xml' };
    expect(robotsConfig(SITE, { VERCEL_ENV: 'production' })).toEqual(expected);
    expect(robotsConfig(SITE, {})).toEqual(expected);
  });

  it('blocks crawling of Vercel previews', () => {
    expect(robotsConfig(SITE, { VERCEL_ENV: 'preview' })).toEqual({ rules: { userAgent: '*', disallow: '/' } });
  });
});
