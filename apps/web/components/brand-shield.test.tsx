// @vitest-environment jsdom
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { BrandShield } from './brand-shield';

/** Cada forma del SVG con sus atributos, en orden. */
function shapes(svg: Element) {
  return [...svg.children].map((el) => [el.tagName.toLowerCase(), Object.fromEntries([...el.attributes].map((a) => [a.name, a.value]))]);
}

describe('BrandShield (BLOG-164)', () => {
  it('dibuja las mismas formas que assets/img/escudo.svg', () => {
    const file = new DOMParser().parseFromString(readFileSync(join(__dirname, '..', 'assets/img/escudo.svg'), 'utf8'), 'image/svg+xml');
    const { container } = render(<BrandShield />);
    const svg = container.querySelector('svg');

    expect(svg?.getAttribute('viewBox')).toBe(file.documentElement.getAttribute('viewBox'));
    expect(shapes(svg as Element)).toEqual(shapes(file.documentElement));
  });

  it('es decorativo', () => {
    const { container } = render(<BrandShield />);
    const svg = container.querySelector('svg');

    expect(svg?.getAttribute('aria-hidden')).toBe('true');
    expect(svg?.getAttribute('focusable')).toBe('false');
  });
});
