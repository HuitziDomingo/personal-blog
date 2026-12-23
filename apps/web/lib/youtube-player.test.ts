// @vitest-environment jsdom
import { createServerRenderer } from '@personal-blog/markdown/server';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';

import { playYouTube } from './youtube-player';

const ID = 'dQw4w9WgXcQ';
const render = createServerRenderer({ siteUrl: 'https://huitzi.xyz', newTab: 'external', youtube: true });

/** El elemento del selector; falla el test si no está. */
function find(selector: string): Element {
  const element = document.querySelector(selector);
  if (element === null) {
    throw new Error(`missing ${selector}`);
  }
  return element;
}

function click(target: Element, init: MouseEventInit = {}): MouseEvent {
  const event = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0, ...init });
  target.dispatchEvent(event);
  return event;
}

describe('playYouTube (ADR-042, punto 17)', () => {
  let created: (HTMLIFrameElement | null)[] = [];
  const listener = (event: MouseEvent) => created.push(playYouTube(event));

  beforeEach(() => {
    created = [];
    document.body.innerHTML = render(`[Cómo orquesto agentes](https://www.youtube.com/watch?v=${ID})`);
    document.addEventListener('click', listener);
  });

  afterEach(() => {
    document.removeEventListener('click', listener);
  });

  it('sin clic no hay iframe', () => {
    expect(document.querySelector('iframe')).toBeNull();
  });

  it('al hacer clic en la miniatura, cambia el link por el reproductor sin cookies', () => {
    const event = click(find('.youtube-embed-thumbnail'));

    expect(event.defaultPrevented).toBe(true);
    const iframe = document.querySelector('figure.youtube-embed > iframe') as HTMLIFrameElement;
    expect(iframe.src).toBe(`https://www.youtube-nocookie.com/embed/${ID}?autoplay=1`);
    expect(iframe.title).toBe('Cómo orquesto agentes');
    expect(iframe.getAttribute('allow')).toBe('autoplay; encrypted-media; picture-in-picture; fullscreen');
    expect(iframe.hasAttribute('allowfullscreen')).toBe(true);
    expect(iframe.hasAttribute('referrerpolicy')).toBe(false);
    expect(document.querySelector('a.youtube-embed-link')).toBeNull();
    expect(document.activeElement).toBe(iframe);
  });

  it.each([
    ['Ctrl', { ctrlKey: true }],
    ['Cmd', { metaKey: true }],
    ['Mayús', { shiftKey: true }],
    ['el botón del medio', { button: 1 }],
  ])('con %s deja que el navegador abra el link', (_name, init) => {
    const event = click(find('.youtube-embed-link'), init);

    expect(event.defaultPrevented).toBe(false);
    expect(document.querySelector('iframe')).toBeNull();
  });

  it('ignora un data-youtube-id manipulado', () => {
    const link = find('.youtube-embed-link');
    link.setAttribute('data-youtube-id', '"><script>x</script>');

    click(link);

    expect(document.querySelector('iframe')).toBeNull();
  });

  it('ignora los clics fuera de una fachada', () => {
    document.body.insertAdjacentHTML('beforeend', '<a href="https://www.youtube.com/watch?v=dQw4w9WgXcQ" data-youtube-id="dQw4w9WgXcQ">otro</a>');

    click(find('body > a:last-child'));

    expect(created.at(-1)).toBeNull();
    expect(document.querySelector('iframe')).toBeNull();
  });
});
