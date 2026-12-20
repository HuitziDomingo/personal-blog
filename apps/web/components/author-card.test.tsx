import { ChakraProvider } from '@chakra-ui/react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { AuthorCard } from './author-card';
import { system } from './theme/system';

describe('AuthorCard (BLOG-228)', () => {
  it('describe la foto del autor con el mismo texto que la portada', () => {
    const html = renderToStaticMarkup(
      <ChakraProvider value={system}>
        <AuthorCard />
      </ChakraProvider>,
    );

    expect(html).toContain('alt="Foto de Huitzitzili Domingo León Nieves"');
    expect(html).not.toContain('alt=""');
  });
});
