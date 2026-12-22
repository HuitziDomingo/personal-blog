// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';

import { createBrowserRenderer } from './index.ts';
import { createServerRenderer } from './server.ts';

const ID = 'dQw4w9WgXcQ';
const URL_OK = `https://www.youtube.com/watch?v=${ID}`;

const onServer = createServerRenderer({ siteUrl: 'https://huitzi.xyz', newTab: 'external', youtube: true });
const inBrowser = createBrowserRenderer({ newTab: 'external', youtube: true });

function parse(html: string): HTMLElement {
  const container = document.createElement('div');
  container.innerHTML = html;
  return container;
}

describe('videos de YouTube (ADR-042, parte 2)', () => {
  it('un link canónico solo en su párrafo pasa a ser la fachada', () => {
    const root = parse(onServer(`Antes.\n\n[Cómo orquesto agentes](${URL_OK})\n\nDespués.`));

    expect(root.querySelectorAll('p')).toHaveLength(2);
    const figure = root.querySelector('figure.youtube-embed');
    expect(figure).not.toBeNull();

    const link = figure?.querySelector('a.youtube-embed-link');
    expect(link?.getAttribute('href')).toBe(URL_OK);
    expect(link?.getAttribute('data-youtube-id')).toBe(ID);
    expect(link?.getAttribute('target')).toBe('_blank');
    expect(link?.getAttribute('rel')).toBe('noopener noreferrer');

    const img = figure?.querySelector('img');
    expect(img?.getAttribute('src')).toBe(`https://i.ytimg.com/vi/${ID}/hqdefault.jpg`);
    expect(img?.getAttribute('alt')).toBe('');
    expect(img?.getAttribute('loading')).toBe('lazy');
    expect(img?.hasAttribute('fetchpriority')).toBe(false);
    expect(figure?.querySelector('.youtube-embed-title')?.textContent).toBe('Cómo orquesto agentes');
    expect(figure?.querySelector('.youtube-embed-play')?.getAttribute('aria-hidden')).toBe('true');
  });

  it('nunca escribe un iframe: el reproductor lo crea la web al hacer clic', () => {
    expect(onServer(`[Video](${URL_OK})`)).not.toContain('iframe');
  });

  it('una URL suelta en su párrafo también cuenta, con la URL como título', () => {
    const root = parse(onServer(URL_OK));

    expect(root.querySelector('.youtube-embed-title')?.textContent).toBe(URL_OK);
  });

  it('apagada (el admin, el feed), el video sigue siendo un link', () => {
    const plain = createServerRenderer({ siteUrl: 'https://huitzi.xyz', newTab: 'external' });

    const html = plain(`[Video](${URL_OK})`);
    expect(html).not.toContain('youtube-embed');
    expect(parse(html).querySelector('p > a')?.getAttribute('href')).toBe(URL_OK);
  });

  it.each([
    ['otro dominio', `[V](https://www.youtube.com.evil.test/watch?v=${ID})`],
    ['sin www', `[V](https://youtube.com/watch?v=${ID})`],
    ['http', `[V](http://www.youtube.com/watch?v=${ID})`],
    ['forma embed', `[V](https://www.youtube.com/embed/${ID})`],
    ['nocookie', `[V](https://www.youtube-nocookie.com/embed/${ID})`],
    ['youtu.be', `[V](https://youtu.be/${ID})`],
    ['ID de 10', '[V](https://www.youtube.com/watch?v=dQw4w9WgXc)'],
    ['ID de 12', '[V](https://www.youtube.com/watch?v=dQw4w9WgXcQQ)'],
    ['ID con otros caracteres', '[V](https://www.youtube.com/watch?v=dQw4w9WgX.Q)'],
    ['parámetros extra', `[V](https://www.youtube.com/watch?v=${ID}&t=30)`],
    ['fragmento', `[V](https://www.youtube.com/watch?v=${ID}#t=30)`],
    ['dentro de un párrafo con texto', `Mira [este video](${URL_OK}) antes.`],
    ['dos links en el párrafo', `[A](${URL_OK}) [B](${URL_OK})`],
    ['dentro de una lista', `- [V](${URL_OK})`],
  ])('no convierte %s', (_name, source) => {
    expect(onServer(source)).not.toContain('youtube-embed');
  });

  it('el título es texto: el HTML del Markdown no pasa a la fachada', () => {
    const root = parse(onServer(`[Hola <img src=x onerror=alert(1)> **mundo** &lt;b&gt;](${URL_OK})`));

    const title = root.querySelector('.youtube-embed-title');
    expect(title?.textContent).toBe('Hola  mundo <b>');
    expect(title?.children).toHaveLength(0);
    expect(root.querySelectorAll('img')).toHaveLength(1);
    expect(root.innerHTML).not.toContain('onerror');
  });

  it('un link sin texto no se convierte', () => {
    expect(onServer(`[<img src="https://huitzi.xyz/a.png">](${URL_OK})`)).not.toContain('youtube-embed');
  });

  it('el título se corta a 200 caracteres', () => {
    const root = parse(onServer(`[${'a'.repeat(250)}](${URL_OK})`));

    expect(root.querySelector('.youtube-embed-title')?.textContent).toHaveLength(200);
  });

  it.each([
    ['video', `Intro\n\n[Video](${URL_OK})\n\n- uno`],
    ['url suelta', URL_OK],
    ['rechazado', `Mira [este](${URL_OK}).`],
    ['con HTML en el título', `[a <b>b</b> &amp;](${URL_OK})`],
    ['sin videos', '# Título\n\nTexto con [link](https://huitzi.xyz).'],
  ])('el servidor y el navegador dan el mismo HTML (%s)', (_name, source) => {
    expect(onServer(source)).toBe(inBrowser(source));
  });

  it('sin videos, el HTML es el mismo que con la opción apagada', () => {
    const plain = createServerRenderer({ siteUrl: 'https://huitzi.xyz', newTab: 'external' });
    const source = '# Título\n\nTexto con **negrita**, [link](https://huitzi.xyz) y `código`.\n\n```js\nconst a = 1 < 2;\n```';

    expect(onServer(source)).toBe(plain(source));
  });
});
