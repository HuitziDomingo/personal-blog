import { JSDOM } from 'jsdom';
import { describe, expect, it } from 'vitest';

import { prepareImages, renderPost } from './markdown';

const VIDEO = '[Un video](https://www.youtube.com/watch?v=dQw4w9WgXcQ)';

it('sanitiza con packages/markdown y solo los links externos abren en otra pestaña', () => {
  const { html } = renderPost('[a](https://otro.example) [b](/posts/x) <img src=x onerror=alert(1)>');

  expect(html).toContain('<a href="https://otro.example" target="_blank" rel="noopener noreferrer">a</a>');
  expect(html).toContain('<a href="/posts/x">b</a>');
  expect(html).not.toContain('onerror');
});

describe('imágenes', () => {
  it('la primera va con prioridad alta y las demás en diferido', () => {
    const { html } = renderPost('![portada](/img/a.webp)\n\ntexto\n\n![b](/img/b.webp)\n\n![c](/img/c.webp)');

    expect(html).toContain('<img src="/img/a.webp" alt="portada" fetchpriority="high">');
    expect(html).toContain('<img src="/img/b.webp" alt="b" loading="lazy" decoding="async">');
    expect(html).toContain('<img src="/img/c.webp" alt="c" loading="lazy" decoding="async">');
  });

  it('devuelve la primera imagen como portada, o null sin imágenes', () => {
    expect(renderPost('![Uno & dos](/img/a.webp) ![b](/img/b.webp)').cover).toEqual({
      src: '/img/a.webp',
      alt: 'Uno & dos',
    });
    expect(renderPost('Sin imágenes').cover).toBeNull();
  });

  it('un title o un alt con «<img» no inyecta atributos', () => {
    const { html } = renderPost(
      '[t](/a "x <img onmouseover=alert(1) b") ![x <img onfocus=alert(1) autofocus z](/img/a.webp)',
    );
    const parsed = prepareImages(html).html;

    for (const out of [html, parsed]) {
      const doc = new JSDOM(out).window.document;
      const attributes = [...doc.querySelectorAll('*')].flatMap((el) => el.getAttributeNames());
      expect(attributes).not.toContain('onmouseover');
      expect(attributes).not.toContain('onfocus');
      expect(attributes).not.toContain('autofocus');
    }
  });

  it('el alt de la portada se lee del DOM, no del texto', () => {
    expect(prepareImages('<p><img src="/a.png" alt="a &gt; b"></p>').cover).toEqual({ src: '/a.png', alt: 'a > b' });
  });
});

describe('botones del lightbox (BLOG-254)', () => {
  const body = (source: string) => new JSDOM(renderPost(source).html).window.document.body;

  it('cada imagen va en un botón con nombre, también las decorativas', () => {
    const buttons = [...body('![Un "diagrama"](/img/a.webp)\n\n![](/img/b.webp)').querySelectorAll('p > button[type="button"][data-lightbox]')];

    expect(buttons.map((button) => button.getAttribute('aria-label'))).toEqual(['Ampliar imagen: Un "diagrama"', 'Ampliar imagen']);
    expect(buttons.every((button) => button.querySelector(':scope > img') !== null)).toBe(true);
  });

  it('una imagen con enlace y la miniatura de un video se quedan como están', () => {
    const root = body(`[![foto](/img/a.webp)](/blog)\n\n${VIDEO}`);

    expect(root.querySelector('button')).toBeNull();
    expect(root.querySelector('a[href="/blog"] > img')).not.toBeNull();
  });

  it('el Markdown no puede escribir el botón ni sus datos', () => {
    const root = body('<button data-lightbox data-lightbox-src="https://otro.example/x.png"><img src="/img/a.webp" data-lightbox-src="x" alt="a"></button>');

    expect(root.querySelectorAll('button')).toHaveLength(1);
    expect(root.innerHTML).not.toContain('data-lightbox-src');
  });

  it('el alt es texto: no agrega elementos ni atributos al botón', () => {
    const button = body('![x" onfocus="alert(1)](/img/a.webp)').querySelector('button');

    expect(button?.getAttributeNames().sort()).toEqual(['aria-haspopup', 'aria-label', 'data-lightbox', 'type']);
  });
});

describe('videos de YouTube (ADR-042, parte 2)', () => {
  it('el post muestra la fachada, sin iframe', () => {
    const { html } = renderPost(`Intro\n\n${VIDEO}`);

    expect(html).toContain('class="youtube-embed"');
    expect(html).toContain('data-youtube-id="dQw4w9WgXcQ"');
    expect(html).not.toContain('<iframe');
  });

  it('la miniatura nunca tiene prioridad ni es la imagen de Open Graph (punto 18)', () => {
    const { html, cover } = renderPost(`${VIDEO}\n\n![foto](/img/a.webp)`);

    expect(html).not.toMatch(/<img[^>]*i\.ytimg\.com[^>]*fetchpriority/);
    expect(html).toMatch(/<img[^>]*fetchpriority="high"[^>]*src="\/img\/a\.webp"|<img[^>]*src="\/img\/a\.webp"[^>]*fetchpriority="high"/);
    expect(cover).toEqual({ src: '/img/a.webp', alt: 'foto' });
  });

  it('un post solo con un video no tiene imagen de Open Graph', () => {
    expect(renderPost(VIDEO).cover).toBeNull();
  });
});
