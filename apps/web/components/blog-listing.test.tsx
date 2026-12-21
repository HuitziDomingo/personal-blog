import { ChakraProvider } from '@chakra-ui/react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import type { PostSummary } from '@/lib/api';

import { BlogListing } from './blog-listing';
import { system } from './theme/system';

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

describe('BlogListing sin isla ni castillo (BLOG-245)', () => {
  it('sin posts muestra solo el texto de lib/content, sin el castillo', () => {
    const out = html([]);

    expect(out).toContain('Todavía no hay posts publicados.');
    expect(out).not.toContain('castillo');
    expect(out).not.toMatch(/<img/);
  });

  it('con posts no lleva la isla ni el castillo', () => {
    const out = html([post(1)]);

    expect(out).not.toContain('data-island-phase');
    expect(out).not.toContain('isla');
    expect(out).not.toContain('castillo');
  });
});
