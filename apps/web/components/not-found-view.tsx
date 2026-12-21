import { Button, Heading, Separator, Stack, Text } from '@chakra-ui/react';
import NextLink from 'next/link';

import { PageHero } from '@/components/island/page-hero';
import { glassTeal, palette } from '@/lib/brand';
import { es } from '@/lib/content/es';

/**
 * Ancho de la isla de la 404 desde md: la imagen fija se queda en 360 px
 * (decisión de León en #285: la 404 no se indexa y su LCP no importa).
 */
const NOT_FOUND_ISLAND_WIDTH = 360;

/**
 * 404 del sitio, en español (el idioma por defecto, ADR-024): el título con la
 * isla al lado (BLOG-245) y, debajo, el texto y el botón.
 */
export function NotFoundView() {
  return (
    <Stack gap="4" maxW="3xl" mx="auto">
      <PageHero content={es} desktopWidth={NOT_FOUND_ISLAND_WIDTH}>
        <Heading as="h1" fontSize={{ base: '3xl', md: '4xl' }} fontWeight="800">
          No encontrado
        </Heading>
      </PageHero>
      <Text>La página que has estado buscando no se encuentra disponible :C</Text>
      <Separator my="4" />
      <Button asChild alignSelf="start" bg={glassTeal} color={palette.light.fg} _hover={{ opacity: 0.9 }}>
        <NextLink href="/">Regresar al inicio</NextLink>
      </Button>
    </Stack>
  );
}
