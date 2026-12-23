import { codeBlocks, createServerRenderer, type MarkdownRenderer } from '@personal-blog/markdown/server';
import { JSDOM } from 'jsdom';

import { siteUrl } from './config';
import { highlightCodeBlocks } from './highlight';
import { LIGHTBOX_ATTR, lightboxLabel } from './lightbox';

let renderer: MarkdownRenderer | undefined;
let dom: JSDOM | undefined;

export interface RenderedPost {
  /** HTML sanitizado, listo para el navegador. */
  html: string;
  /** La primera imagen del post (suele ser la portada), tal como quedó tras sanitizar. */
  cover: { src: string; alt: string } | null;
}

/**
 * Markdown de un post a HTML sanitizado, en el servidor (ADR-017, punto 5).
 * Solo los links a otros sitios abren en otra pestaña, y un link de YouTube
 * solo en su párrafo pasa a ser la fachada del video (ADR-042, parte 2).
 * Primero se sanitiza y después, sobre ese HTML, se resalta el código y se
 * preparan las imágenes, cada una en su botón para el lightbox (BLOG-254).
 * Los DOM de jsdom se crean una vez, en el primer uso.
 */
export function renderPost(source: string): RenderedPost {
  renderer ??= createServerRenderer({ siteUrl: siteUrl(), newTab: 'external', youtube: true });
  const template = parse(renderer(source));
  highlightCodeBlocks(template.content, codeBlocks(source));

  return prepareImagesIn(template);
}

function parse(html: string): HTMLTemplateElement {
  dom ??= new JSDOM('');
  const template = dom.window.document.createElement('template');
  template.innerHTML = html;

  return template;
}

/**
 * Sobre el HTML ya sanitizado: la primera imagen se pide con prioridad alta y
 * las demás en diferido, y se devuelve la primera para Open Graph. Las
 * miniaturas de los videos no cuentan: ya cargan en diferido y nunca deben
 * tener prioridad ni ser la imagen de Open Graph (ADR-042, punto 18). Trabaja
 * sobre el DOM con setAttribute/getAttribute, nunca con texto: un `title` o un
 * `alt` que contenga `<img` sigue siendo el valor de un atributo.
 */
export function prepareImages(html: string): RenderedPost {
  return prepareImagesIn(parse(html));
}

function prepareImagesIn(template: HTMLTemplateElement): RenderedPost {
  const images = [...template.content.querySelectorAll('img')].filter((img) => img.closest('.youtube-embed') === null);
  images.forEach((img, index) => {
    if (index === 0) {
      img.setAttribute('fetchpriority', 'high');
    } else {
      img.setAttribute('loading', 'lazy');
      img.setAttribute('decoding', 'async');
    }
  });

  images.forEach(wrapInLightboxButton);

  const first = images[0];
  const src = first?.getAttribute('src');

  return {
    html: template.innerHTML,
    cover: first && src ? { src, alt: first.getAttribute('alt') ?? '' } : null,
  };
}

/**
 * La imagen dentro del botón que abre el lightbox. El botón se crea sobre el
 * HTML ya sanitizado: la allowlist no admite `button`, así que el Markdown no
 * puede escribir uno. Una imagen con enlace no lo lleva: el clic sigue siendo
 * del enlace, y un botón dentro de un `<a>` no es HTML válido.
 */
function wrapInLightboxButton(img: HTMLImageElement): void {
  if (!img.getAttribute('src') || img.closest('a') !== null) {
    return;
  }

  const button = img.ownerDocument.createElement('button');
  button.setAttribute('type', 'button');
  button.setAttribute(LIGHTBOX_ATTR, '');
  button.setAttribute('aria-haspopup', 'dialog');
  button.setAttribute('aria-label', lightboxLabel(img.getAttribute('alt') ?? ''));
  img.replaceWith(button);
  button.append(img);
}
