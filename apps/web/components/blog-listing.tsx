import { Box, Flex, Grid, Heading, LinkBox, LinkOverlay, Stack, Text } from '@chakra-ui/react';

import youtube from '@/assets/img/works/youtube.webp';
import type { PostSummary } from '@/lib/api';
import { es } from '@/lib/content/es';
import { featuredVideo, blogDescription } from '@/lib/site';

import { BlurImage } from './blur-image';
import { CastleMark } from './castle-mark';
import { ExternalLinkIcon } from './icons';
import { PageIsland } from './island/page-island';
import { Pagination } from './pagination';
import { PostCard } from './post-card';
import { SectionHeading } from './section-heading';

/**
 * `sizes` de la portada en la rejilla: una columna hasta md y dos desde md, con
 * el ancho de `main` (4xl, 56rem) menos su padding, el hueco y el de la card.
 */
const GRID_COVER_SIZES = '(min-width: 768px) 25rem, calc(100vw - 2rem)';

/**
 * El listado de /blog y de /blog/page/N: título, los posts de la página y la
 * paginación. El video destacado solo va en la primera página.
 *
 * Los posts van en una rejilla de una columna en móvil y dos desde md (768
 * px). Se llena por filas, así que el orden visual de lectura (izquierda a
 * derecha, arriba abajo) es el del DOM. Cada `li` es una rejilla de una celda
 * para que la card ocupe el alto de su fila y las dos de una fila alineen.
 *
 * La isla de la portada cierra el listado (BLOG-235): al final, fuera de la
 * primera pantalla, no empuja los posts ni compite con su portada por el LCP.
 */
export function BlogListing({ posts, current, total }: { posts: readonly PostSummary[]; current: number; total: number }) {
  return (
    <Stack gap="12" maxW="4xl" mx="auto">
      <Stack gap="3">
        <Heading as="h1" fontSize={{ base: '3xl', md: '4xl' }} fontWeight="800">
          Blog
        </Heading>
        <Text color="fg.muted">{blogDescription}</Text>
        {current > 1 && (
          <Text color="fg.muted" fontSize="sm">
            Página {current} de {total}
          </Text>
        )}
      </Stack>

      {posts.length === 0 ? (
        <Flex align="center" gap="4">
          <CastleMark height={64} />
          <Text color="fg.muted">{es.ui.home.noPosts}</Text>
        </Flex>
      ) : (
        <Grid as="ul" listStyleType="none" gap="5" templateColumns={{ base: 'minmax(0, 1fr)', md: 'repeat(2, minmax(0, 1fr))' }}>
          {posts.map((post, index) => (
            <Box as="li" key={post.id} display="grid">
              <PostCard post={post} index={index} coverSizes={GRID_COVER_SIZES} />
            </Box>
          ))}
        </Grid>
      )}

      <Pagination current={current} total={total} />

      {current === 1 && (
        <Box as="section" aria-labelledby="en-video">
          <SectionHeading id="en-video">{featuredVideo.heading}</SectionHeading>
          <LinkBox
            as="article"
            display="flex"
            flexDirection={{ base: 'column', sm: 'row' }}
            gap="4"
            alignItems={{ sm: 'center' }}
            borderWidth="1px"
            borderRadius="xl"
            overflow="hidden"
            className="glass"
            _hover={{ borderColor: 'brand.accent' }}
          >
            <Box flexShrink={0} w={{ base: 'full', sm: '56' }}>
              <BlurImage
                src={youtube}
                alt=""
                sizes="(min-width: 480px) 224px, 100vw"
                style={{ width: '100%', height: 'auto' }}
              />
            </Box>
            <Box p={{ base: '4', sm: '0' }} pe={{ sm: '4' }}>
              <Heading as="h3" fontSize="lg">
                <LinkOverlay href={featuredVideo.href} target="_blank" rel="noopener noreferrer">
                  {featuredVideo.title}
                  <ExternalLinkIcon style={{ display: 'inline', marginInlineStart: '0.35em' }} />
                  <span className="sr-only"> (abre en otra pestaña)</span>
                </LinkOverlay>
              </Heading>
            </Box>
          </LinkBox>
        </Box>
      )}

      <PageIsland content={es} />
    </Stack>
  );
}
