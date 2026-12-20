// @vitest-environment node
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { describe, expect, it } from 'vitest';

import { CASTLE_IMAGE } from '@/components/castle-mark';

import { OG_SIZE } from './og';
import { ogImage, postOgImage, titleFontSize } from './og-image';

function pngSize(png: Buffer) {
  expect(png.subarray(1, 4).toString('ascii')).toBe('PNG');
  return { width: png.readUInt32BE(16), height: png.readUInt32BE(20) };
}

describe('og images (BLOG-232)', () => {
  it('renders a post image at 1200 × 630, well under the 300 KB WhatsApp keeps', async () => {
    const response = await postOgImage('Cómo orquesto agentes de IA con Claude Code y un blog en Go');
    expect(response.headers.get('content-type')).toBe('image/png');
    const png = Buffer.from(await response.arrayBuffer());
    expect(pngSize(png)).toEqual(OG_SIZE);
    expect(png.length).toBeLessThan(300 * 1024);
  });

  it('renders the site image at the same size', async () => {
    const png = Buffer.from(await (await ogImage('Descripción del sitio')).arrayBuffer());
    expect(pngSize(png)).toEqual(OG_SIZE);
  });

  it('shrinks long titles', () => {
    expect(titleFontSize('Corto')).toBe(72);
    expect(titleFontSize('x'.repeat(60))).toBe(60);
    expect(titleFontSize('x'.repeat(120))).toBe(50);
  });

  it('castillo.png is the same image size as castillo.webp (ImageResponse does not read WebP)', () => {
    const png = readFileSync(join(process.cwd(), 'assets/img/castillo.png'));
    expect(pngSize(png)).toEqual(CASTLE_IMAGE);
    expect(png.length).toBeLessThan(60 * 1024);
  });
});
