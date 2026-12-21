import { readFile } from 'node:fs/promises';
import { join } from 'node:path';

import { ImageResponse } from 'next/og';

import { glassTeal, palette } from '@/lib/brand';
import { OG_SIZE } from '@/lib/og';
import { profile } from '@/lib/site';

/** El castillo en la imagen (castillo.png mide 135 × 256): marca discreta a la derecha. */
const CASTLE = { width: 158, height: 300 } as const;

async function dataUrl(file: string, mime: string): Promise<string> {
  const bytes = await readFile(join(process.cwd(), 'assets/img', file));
  return `data:${mime};base64,${bytes.toString('base64')}`;
}

/**
 * Tamaño del título según su largo: los títulos largos bajan de tamaño para
 * caber en tres líneas.
 */
export function titleFontSize(title: string): number {
  if (title.length <= 40) return 72;
  if (title.length <= 70) return 60;
  return 50;
}

interface OgCard {
  /** Texto pequeño arriba, en turquesa. */
  eyebrow: string;
  /** Texto principal. */
  title: string;
  /** Línea de abajo, en gris. */
  footer: string;
  titleSize: number;
}

/**
 * Tarjeta común de las imágenes para redes (BLOG-232): fondo oscuro de la
 * marca, el escudo, el texto a la izquierda y el castillo de la isla
 * (BLOG-230) como marca a la derecha. No usa la portada del post: ADR-029
 * guarda las portadas sin recodificar ni recortar, y una versión derivada
 * para redes queda para un ADR propio (#278).
 *
 * Es PNG (lo que produce `ImageResponse`): con colores planos pesa menos que
 * un JPEG equivalente y el texto no tiene artefactos.
 */
async function ogCard({ eyebrow, title, footer, titleSize }: OgCard): Promise<ImageResponse> {
  const [logo, castle] = await Promise.all([
    dataUrl('escudo.svg', 'image/svg+xml'),
    // ImageResponse no decodifica WebP: castillo.png es la misma imagen que castillo.webp.
    dataUrl('castillo.png', 'image/png'),
  ]);

  return new ImageResponse(
    (
      <div
        style={{
          width: '100%',
          height: '100%',
          display: 'flex',
          alignItems: 'center',
          gap: '48px',
          padding: '72px 80px',
          background: palette.dark.bg,
          color: palette.dark.fg,
        }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', flex: 1, height: '100%', justifyContent: 'space-between' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: '20px' }}>
            <img src={logo} width={72} height={72} alt="" />
            <div style={{ fontSize: 30, color: glassTeal }}>{eyebrow}</div>
          </div>
          <div style={{ display: 'block', fontSize: titleSize, fontWeight: 800, lineHeight: 1.15, lineClamp: 3 }}>{title}</div>
          <div style={{ display: 'block', fontSize: 28, lineHeight: 1.3, color: palette.dark.muted, lineClamp: 2 }}>{footer}</div>
        </div>
        <img src={castle} width={CASTLE.width} height={CASTLE.height} alt="" />
      </div>
    ),
    OG_SIZE,
  );
}

/**
 * Imagen del sitio (1200 × 630) con el nombre y la descripción en el idioma de
 * la página (ADR-024, punto 5). La usan la portada, /blog y las demás páginas.
 */
export function ogImage(description: string): Promise<ImageResponse> {
  return ogCard({ eyebrow: 'huitzi.xyz', title: profile.name, footer: description, titleSize: 64 });
}

/** Imagen de un post: su título, con el blog y el autor. */
export function postOgImage(title: string): Promise<ImageResponse> {
  return ogCard({ eyebrow: 'huitzi.xyz · Blog', title, footer: profile.name, titleSize: titleFontSize(title) });
}
