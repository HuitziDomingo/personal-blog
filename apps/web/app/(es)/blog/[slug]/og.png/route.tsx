import { postsApi } from '@/lib/api';
import { postOgImage } from '@/lib/og-image';

// ISR como la página del post (ADR-017), pero sin pregenerar nada: cada imagen
// se genera en su primera petición (la de la red social) y queda en caché.
// Así el build no hace peticiones de más a la API (ADR-020).
export const revalidate = 60;
export const dynamicParams = true;

export function generateStaticParams(): { slug: string }[] {
  return [];
}

/**
 * Imagen para redes de un post (BLOG-232): 1200 × 630 con su título. Un post
 * que no existe o no está publicado da 404, como su página.
 */
export async function GET(_request: Request, { params }: { params: Promise<{ slug: string }> }): Promise<Response> {
  const post = await postsApi.getPublished((await params).slug);
  if (!post) {
    return new Response('Not Found', { status: 404 });
  }

  return postOgImage(post.title);
}
