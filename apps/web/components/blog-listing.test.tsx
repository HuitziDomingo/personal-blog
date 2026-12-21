import { ChakraProvider } from '@chakra-ui/react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';

import type { PostSummary } from '@/lib/api';
import { es } from '@/lib/content/es';

import { BlogListing } from './blog-listing';
import { system } from './theme/system';

// Vitest no da medidas a las imágenes estáticas: las de assets/img/isla.webp.
vi.mock('@/assets/img/isla.webp', () => ({ default: { src: '/isla.webp', width: 1440, height: 1080 } }));

function post(n: number): PostSummary {
  return {
    id: `p${String(n)}`,
    authorId: 'a1',
    title: `Post ${String(n)}`,
    slug: `post-${String(n)}`,
    tags: [],
    status: 'published',
    createdAt: '2026-11-01T00:00:00Z',
    updatedAt: '2026-11-01T00:00:00Z',
  };
}

function html(posts: PostSummary[]): string {
  return renderToStaticMarkup(
    <ChakraProvider value={system}>
      {/* Página 2: sin el video destacado, cuya imagen estática no tiene medidas en Vitest. */}
      <BlogListing posts={posts} current={2} total={2} />
    </ChakraProvider>,
  );
}

describe('BlogListing en dos columnas (BLOG-187)', () => {
  it('pone los posts en una rejilla de una columna que pasa a dos desde md', () => {
    const out = html([post(1), post(2), post(3)]);

    expect(out).toMatch(/grid-template-columns:minmax\(0, 1fr\)/);
    expect(out).toMatch(/@media screen and \(min-width: 48rem\)\{[^}]*grid-template-columns:repeat\(2, minmax\(0, 1fr\)\)/);
  });

  it('mantiene el orden del DOM: el de lectura, por filas', () => {
    const out = html([post(1), post(2), post(3)]);
    const titles = [...out.matchAll(/>(Post \d)</g)].map((m) => m[1]);

    expect(titles).toEqual(['Post 1', 'Post 2', 'Post 3']);
  });
});

describe('BlogListing, subtítulo (BLOG-202)', () => {
  it('describe el blog, no el portafolio', () => {
    const out = html([post(1)]);

    expect(out).toContain('Blog técnico de León Nieves sobre desarrollo de software, arquitectura y orquestación de agentes de IA.');
    expect(out).not.toContain('Portafolio');
  });
});

describe('BlogListing sin posts (BLOG-230)', () => {
  it('muestra el texto de lib/content y el castillo decorativo', () => {
    const out = html([]);

    expect(out).toContain('Todavía no hay posts publicados.');
    expect(out).toMatch(/<img alt="" aria-hidden="true"[^>]*castillo/);
  });

  it('con posts no muestra el castillo', () => {
    expect(html([post(1)])).not.toMatch(/<img alt="" aria-hidden="true"[^>]*castillo/);
  });
});

describe('BlogListing, isla (BLOG-235)', () => {
  it('cierra el listado con la isla, después de los posts y sin prioridad', () => {
    const out = html([post(1)]);
    const island = out.indexOf('data-island-phase="waiting"');

    expect(island).toBeGreaterThan(out.indexOf('>Post 1<'));
    expect(out).toContain(`alt="${es.ui.home.island.alt}"`);
    expect(out).toMatch(/<img[^>]*loading="lazy"[^>]*src="[^"]*isla/);
    expect(out).not.toContain('fetchPriority');
    expect(out).not.toMatch(/fetchpriority/i);
  });
});
