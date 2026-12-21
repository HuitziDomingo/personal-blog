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
  it('goes without the shield or the castle: the header shield already links home (BLOG-245)', () => {
    const doc = new DOMParser().parseFromString(html(), 'text/html');

    expect(doc.querySelector('[data-testid="footer-shield"]')).toBeNull();
    expect(doc.querySelector('footer img')).toBeNull();
    expect(doc.querySelector('footer svg[viewBox="0 0 64 64"]')).toBeNull();
    expect(doc.querySelector('footer')?.textContent).toContain(`© ${String(new Date().getFullYear())}`);
  });
});
