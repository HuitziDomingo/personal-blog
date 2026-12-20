import { Button, Flex, Heading, Separator, Stack, Text } from '@chakra-ui/react';
import NextLink from 'next/link';

import { CastleMark } from '@/components/castle-mark';
import { glassTeal, palette } from '@/lib/brand';

/** 404 del sitio, en español (el idioma por defecto, ADR-024). */
export function NotFoundView() {
  return (
    <Stack gap="4" maxW="3xl" mx="auto">
      {/* El castillo a un lado (arriba en móvil). Mide menos que el título y el
          párrafo para que no sea el LCP (BLOG-230). */}
      <Flex direction={{ base: 'column-reverse', sm: 'row' }} align={{ base: 'start', sm: 'center' }} gap="6">
        <Stack gap="4" flex="1">
          <Heading as="h1" fontSize={{ base: '3xl', md: '4xl' }} fontWeight="800">
            No encontrado
          </Heading>
          <Text>La página que has estado buscando no se encuentra disponible :C</Text>
        </Stack>
        <CastleMark height={128} />
      </Flex>
      <Separator my="4" />
      <Button asChild alignSelf="start" bg={glassTeal} color={palette.light.fg} _hover={{ opacity: 0.9 }}>
        <NextLink href="/">Regresar al inicio</NextLink>
      </Button>
    </Stack>
  );
}
