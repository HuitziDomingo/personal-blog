// @vitest-environment jsdom
import { ChakraProvider } from '@chakra-ui/react';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

import { renderPost } from '@/lib/markdown';

import { ImageLightbox } from './image-lightbox';
import { system } from './theme/system';

const VIDEO = '[Un video](https://www.youtube.com/watch?v=dQw4w9WgXcQ)';

// jsdom no trae showModal ni close de <dialog>, ni PointerEvent.
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function showModal() {
    this.setAttribute('open', '');
  };
  HTMLDialogElement.prototype.close = function close() {
    this.removeAttribute('open');
  };
  class TestPointerEvent extends MouseEvent {
    readonly pointerId: number;
    readonly pointerType: string;

    constructor(type: string, init: PointerEventInit = {}) {
      super(type, init);
      this.pointerId = init.pointerId ?? 1;
      this.pointerType = init.pointerType ?? 'touch';
    }
  }
  vi.stubGlobal('PointerEvent', TestPointerEvent);
  HTMLElement.prototype.setPointerCapture = () => undefined;
});

function setup(markdown: string) {
  render(
    <ChakraProvider value={system}>
      <article dangerouslySetInnerHTML={{ __html: renderPost(markdown).html }} />
      <ImageLightbox />
    </ChakraProvider>,
  );
}

const THREE = '![Uno](/img/a.webp)\n\n![Dos](/img/b.webp)\n\n![Tres](/img/c.webp)';
const trigger = (name: string) => screen.getByRole('button', { name: `Ampliar imagen: ${name}` });
const dialog = () => screen.getByRole('dialog', { name: 'Imagen ampliada' });
const shown = () => within(dialog()).getByRole('img').getAttribute('alt');

function open(name: string) {
  fireEvent.click(trigger(name));
}

beforeEach(() => {
  document.documentElement.removeAttribute('style');
});
afterEach(cleanup);

describe('ImageLightbox (BLOG-254)', () => {
  it('cerrado no pinta nada; al abrir muestra la imagen con su texto alternativo como pie', () => {
    setup(THREE);
    expect(screen.queryByRole('dialog')).toBeNull();

    open('Dos');

    expect(shown()).toBe('Dos');
    expect(dialog().querySelector('figcaption')?.textContent).toBe('Dos');
    expect(within(dialog()).getByRole('img').getAttribute('src')).toContain('/img/b.webp');
    expect(document.activeElement).toBe(within(dialog()).getByRole('button', { name: 'Cerrar' }));
  });

  it.each([
    ['el botón «Cerrar»', () => fireEvent.click(within(dialog()).getByRole('button', { name: 'Cerrar' }))],
    ['Esc', () => fireEvent.keyDown(dialog(), { key: 'Escape' })],
    ['el cancel nativo (atrás en Android)', () => fireEvent(dialog(), new Event('cancel', { cancelable: true }))],
    ['un clic fuera', () => fireEvent.click(dialog().querySelector('figure') as HTMLElement)],
  ])('se cierra con %s y el foco vuelve a la imagen', (_name, close) => {
    setup(THREE);
    open('Dos');
    expect(document.documentElement.style.overflow).toBe('hidden');

    close();

    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(trigger('Dos'));
    expect(document.documentElement.style.overflow).toBe('');
  });

  it('un clic en la imagen o en su pie no cierra', () => {
    setup(THREE);
    open('Uno');

    fireEvent.click(within(dialog()).getByRole('img'));
    fireEvent.click(dialog().querySelector('figcaption') as HTMLElement);

    expect(shown()).toBe('Uno');
  });

  it('las flechas y sus botones pasan de imagen, y dan la vuelta', () => {
    setup(THREE);
    open('Uno');

    fireEvent.keyDown(dialog(), { key: 'ArrowRight' });
    expect(shown()).toBe('Dos');
    fireEvent.click(within(dialog()).getByRole('button', { name: 'Imagen siguiente' }));
    expect(shown()).toBe('Tres');
    expect(dialog().textContent).toContain('3 de 3');
    fireEvent.keyDown(dialog(), { key: 'ArrowRight' });
    expect(shown()).toBe('Uno');
    fireEvent.click(within(dialog()).getByRole('button', { name: 'Imagen anterior' }));
    expect(shown()).toBe('Tres');
  });

  it('Alt + flecha es del navegador', () => {
    setup(THREE);
    open('Uno');

    fireEvent.keyDown(dialog(), { key: 'ArrowRight', altKey: true });

    expect(shown()).toBe('Uno');
  });

  it('con una sola imagen no hay flechas ni contador', () => {
    setup('![Sola](/img/a.webp)');
    open('Sola');

    expect(within(dialog()).getAllByRole('button')).toHaveLength(1);
    expect(dialog().textContent).not.toContain('1 de 1');
  });

  it('Tab no sale del diálogo', () => {
    setup(THREE);
    open('Uno');
    const buttons = within(dialog()).getAllByRole('button');

    buttons.at(-1)?.focus();
    fireEvent.keyDown(dialog(), { key: 'Tab' });
    expect(document.activeElement).toBe(buttons[0]);
    fireEvent.keyDown(dialog(), { key: 'Tab', shiftKey: true });
    expect(document.activeElement).toBe(buttons.at(-1));
  });

  it('deslizar con el dedo pasa de imagen, y en vertical cierra', () => {
    setup(THREE);
    open('Uno');
    const swipe = (dx: number, dy: number) => {
      const img = within(dialog()).getByRole('img');
      fireEvent.pointerDown(img, { pointerId: 1, clientX: 200, clientY: 200 });
      fireEvent.pointerMove(img, { pointerId: 1, clientX: 200 + dx, clientY: 200 + dy });
      fireEvent.pointerUp(img, { pointerId: 1, clientX: 200 + dx, clientY: 200 + dy });
    };

    swipe(-100, 5);
    expect(shown()).toBe('Dos');
    swipe(5, 120);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('pellizcar amplía la imagen y no cuenta como deslizar', () => {
    setup(THREE);
    open('Uno');
    const img = within(dialog()).getByRole('img');

    fireEvent.pointerDown(img, { pointerId: 1, clientX: 100, clientY: 100 });
    fireEvent.pointerDown(img, { pointerId: 2, clientX: 200, clientY: 100 });
    fireEvent.pointerMove(img, { pointerId: 2, clientX: 300, clientY: 100 });
    fireEvent.pointerUp(img, { pointerId: 2, clientX: 300, clientY: 100 });
    fireEvent.pointerUp(img, { pointerId: 1, clientX: 100, clientY: 100 });

    expect(img.style.transform).toContain('scale(2)');
    expect(shown()).toBe('Uno');
  });

  it('ni la fachada de YouTube ni una imagen con enlace lo abren', () => {
    setup(`${VIDEO}\n\n[![Con enlace](/img/a.webp)](/blog)\n\n![Normal](/img/b.webp)`);

    fireEvent.click(document.querySelector('.youtube-embed-thumbnail') as HTMLElement);
    expect(screen.queryByRole('dialog')).toBeNull();

    open('Normal');
    // Tampoco entran en la serie: sin flechas.
    expect(within(dialog()).getAllByRole('button')).toHaveLength(1);
  });
});
