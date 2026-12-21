import { Box, Button, Flex, Heading, Separator, Stack, Text } from '@chakra-ui/react';
import NextLink from 'next/link';

import { PageIsland } from '@/components/island/page-island';
import { glassTeal, palette } from '@/lib/brand';
import { es } from '@/lib/content/es';

/** Ancho máximo de la isla en la 404: la mitad de la columna en escritorio. */
const NOT_FOUND_ISLAND_WIDTH = 360;

/** 404 del sitio, en español (el idioma por defecto, ADR-024). */
export function NotFoundView() {
  return (
    <Flex direction={{ base: 'column', md: 'row' }} align={{ base: 'stretch', md: 'center' }} gap="8" maxW="3xl" mx="auto">
      {/* El texto primero (también en móvil, donde la isla queda debajo): el
          título y el botón no se mueven aunque la isla tarde (BLOG-235). */}
      <Stack gap="4" flex="1">
        <Heading as="h1" fontSize={{ base: '3xl', md: '4xl' }} fontWeight="800">
          No encontrado
        </Heading>
        <Text>La página que has estado buscando no se encuentra disponible :C</Text>
        <Separator my="4" />
        <Button asChild alignSelf="start" bg={glassTeal} color={palette.light.fg} _hover={{ opacity: 0.9 }}>
          <NextLink href="/">Regresar al inicio</NextLink>
        </Button>
      </Stack>
      <Box flex={{ md: `0 0 ${String(NOT_FOUND_ISLAND_WIDTH)}px` }} w="full">
        <PageIsland content={es} maxWidth={NOT_FOUND_ISLAND_WIDTH} />
      </Box>
    </Flex>
  );
}
