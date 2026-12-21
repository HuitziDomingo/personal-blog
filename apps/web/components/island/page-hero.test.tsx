// @vitest-environment jsdom
import { ChakraProvider } from '@chakra-ui/react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';

import { NotFoundView } from '@/components/not-found-view';
import { WorkView } from '@/components/portfolio/work-view';
import { WorksView } from '@/components/portfolio/works-view';
import { en } from '@/lib/content/en';
import { es } from '@/lib/content/es';
import { works } from '@/lib/site';

import { system } from '../theme/system';
import { PageHero, pageHeroSizes } from './page-hero';

// Vitest no da medidas a las imágenes estáticas: las de assets/img/*.webp.
vi.mock('@/assets/img/isla.webp', () => ({ default: { src: '/isla.webp', width: 1440, height: 1080 } }));
vi.mock('next/image', () => ({
  default: ({ alt }: { alt: string }) => <img alt={alt} />,
  getImageProps: ({ src, alt, sizes, loading }: { src: { src: string }; alt: string; sizes: string; loading?: 'lazy' }) => ({
    props: { src: src.src, alt, sizes, loading },
  }),
}));

function html(node: React.ReactNode): string {
  return renderToStaticMarkup(<ChakraProvider value={system}>{node}</ChakraProvider>);
}

function doc(node: React.ReactNode): Document {
  return new DOMParser().parseFromString(html(node), 'text/html');
}

/** La isla del hero y el h1 comparten el mismo contenedor `[data-page-hero]`. */
function expectHeroBesideTitle(page: Document) {
  const islands = page.querySelectorAll('[data-island-phase]');
  expect(islands).toHaveLength(1);
  const hero = islands[0]?.closest('[data-page-hero]');
  expect(hero).not.toBeNull();
  expect(hero?.querySelector('h1')).not.toBeNull();
}

describe('PageHero (BLOG-245)', () => {
  it('pone el título antes que la isla, sin prioridad y con su `sizes` por breakpoint', () => {
    const out = html(
      <PageHero content={es}>
        <h1>Título</h1>
      </PageHero>,
    );

    expect(out.indexOf('<h1>')).toBeLessThan(out.indexOf('data-island-phase="waiting"'));
    expect(out).toContain(`sizes="${pageHeroSizes(240)}"`);
    expect(out).toMatch(/<img[^>]*loading="lazy"/);
    expect(out).not.toMatch(/fetchpriority/i);
    expect(out).toContain(`alt="${es.ui.home.island.alt}"`);
  });

  it('calcula `sizes` con el ancho de escritorio', () => {
    expect(pageHeroSizes(240)).toBe('(min-width: 768px) 240px, (min-width: 480px) 176px, 120px');
    expect(pageHeroSizes(360)).toBe('(min-width: 768px) 360px, (min-width: 480px) 176px, 120px');
  });

  it('va junto al título en /works y en cada trabajo, en los dos idiomas', () => {
    const work = works[0];
    if (!work) throw new Error('sin trabajos');
    for (const content of [es, en]) {
      expectHeroBesideTitle(doc(<WorksView content={content} />));
      expectHeroBesideTitle(doc(<WorkView content={content} work={work} />));
    }
  });

  it('va junto al título en la 404, con la imagen fija de 360 px en escritorio', () => {
    const page = doc(<NotFoundView />);

    expectHeroBesideTitle(page);
    expect(page.querySelector('img')?.getAttribute('sizes')).toBe(pageHeroSizes(360));
  });
});
