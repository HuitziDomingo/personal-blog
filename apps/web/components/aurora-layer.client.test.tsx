// @vitest-environment jsdom
import { cleanup, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { devIntensity, shouldPause } from '@/lib/aurora-motion';

import { AuroraLayer } from './aurora-layer';

let observers: { callback: IntersectionObserverCallback; disconnected: boolean }[] = [];

class FakeObserver {
  entry: { callback: IntersectionObserverCallback; disconnected: boolean };
  constructor(callback: IntersectionObserverCallback) {
    this.entry = { callback, disconnected: false };
    observers.push(this.entry);
  }
  observe() {}
  disconnect() {
    this.entry.disconnected = true;
  }
}

function setHidden(hidden: boolean) {
  Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden });
  document.dispatchEvent(new Event('visibilitychange'));
}

function intersect(isIntersecting: boolean) {
  for (const o of observers) o.callback([{ isIntersecting } as IntersectionObserverEntry], {} as IntersectionObserver);
}

function layer(): HTMLElement {
  const el = document.querySelector<HTMLElement>('.aurora');
  if (!el) throw new Error('sin .aurora');
  return el;
}

beforeEach(() => {
  observers = [];
  vi.stubGlobal('IntersectionObserver', FakeObserver);
  Object.defineProperty(document, 'hidden', { configurable: true, get: () => false });
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  window.history.replaceState(null, '', '/');
});

describe('AuroraLayer (BLOG-165)', () => {
  it('es decorativa y envuelve las manchas', () => {
    render(
      <AuroraLayer>
        <span data-testid="mancha" />
      </AuroraLayer>,
    );
    expect(layer().getAttribute('aria-hidden')).toBe('true');
    expect(layer().querySelector('[data-testid="mancha"]')).not.toBeNull();
  });

  it('se pausa con la pestaña oculta y sigue al volver', () => {
    render(<AuroraLayer>{null}</AuroraLayer>);
    expect(layer().hasAttribute('data-pausa')).toBe(false);
    setHidden(true);
    expect(layer().hasAttribute('data-pausa')).toBe(true);
    setHidden(false);
    expect(layer().hasAttribute('data-pausa')).toBe(false);
  });

  it('se pausa fuera de la pantalla', () => {
    render(<AuroraLayer>{null}</AuroraLayer>);
    intersect(false);
    expect(layer().hasAttribute('data-pausa')).toBe(true);
    intersect(true);
    expect(layer().hasAttribute('data-pausa')).toBe(false);
  });

  it('al desmontarse deja de escuchar', () => {
    const { unmount } = render(<AuroraLayer>{null}</AuroraLayer>);
    unmount();
    expect(observers.every((o) => o.disconnected)).toBe(true);
  });

  it('en desarrollo, ?aurora=viva marca la intensidad', () => {
    vi.stubEnv('NODE_ENV', 'development');
    window.history.replaceState(null, '', '/?aurora=viva');
    render(<AuroraLayer>{null}</AuroraLayer>);
    expect(layer().dataset.intensidad).toBe('viva');
  });

  it('en producción, ?aurora=viva no hace nada', () => {
    vi.stubEnv('NODE_ENV', 'production');
    window.history.replaceState(null, '', '/?aurora=viva');
    render(<AuroraLayer>{null}</AuroraLayer>);
    expect(layer().hasAttribute('data-intensidad')).toBe(false);
  });
});

describe('devIntensity y shouldPause', () => {
  it('solo acepta intensidades conocidas y nunca en producción', () => {
    expect(devIntensity('?aurora=viva', 'development')).toBe('viva');
    expect(devIntensity('?aurora=tranquila', 'test')).toBe('tranquila');
    expect(devIntensity('?aurora=viva', 'production')).toBeNull();
    expect(devIntensity('?aurora=loca', 'development')).toBeNull();
    expect(devIntensity('?aurora=toString', 'development')).toBeNull();
    expect(devIntensity('', 'development')).toBeNull();
  });

  it('se pausa si la pestaña está oculta o la capa no se ve', () => {
    expect(shouldPause({ hidden: false, onScreen: true })).toBe(false);
    expect(shouldPause({ hidden: true, onScreen: true })).toBe(true);
    expect(shouldPause({ hidden: false, onScreen: false })).toBe(true);
  });
});
