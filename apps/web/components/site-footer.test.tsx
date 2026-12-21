// @vitest-environment jsdom
import { ChakraProvider } from '@chakra-ui/react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { es } from '@/lib/content/es';

import { SiteFooter } from './site-footer';
import { system } from './theme/system';

function html(): string {
  return renderToStaticMarkup(
    <ChakraProvider value={system}>
      <SiteFooter ui={es.ui.footer} />
    </ChakraProvider>,
  );
}

describe('SiteFooter', () => {
  it('signs with the small, decorative shield instead of the castle (BLOG-236)', () => {
    const doc = new DOMParser().parseFromString(html(), 'text/html');
    const shield = doc.querySelector('[data-testid="footer-shield"]');

    expect(shield?.tagName.toLowerCase()).toBe('svg');
    expect(shield?.getAttribute('aria-hidden')).toBe('true');
    expect(shield?.getAttribute('focusable')).toBe('false');
    expect(shield?.getAttribute('width')).toBe('28');
    expect(shield?.getAttribute('height')).toBe('28');
    expect(doc.querySelector('footer img')).toBeNull();
  });
});
