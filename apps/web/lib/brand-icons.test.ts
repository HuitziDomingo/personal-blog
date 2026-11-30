import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { inflateSync } from 'node:zlib';

import { describe, expect, it } from 'vitest';

// Íconos de la marca (BLOG-158, escudo desde BLOG-164): los genera
// `node scripts/build-icons.mjs` desde assets/img/escudo.svg.
const web = (path: string) => join(__dirname, '..', path);
const admin = (path: string) => join(__dirname, '..', '..', 'admin', path);

/** Tamaños y formato de las imágenes de un ICO. */
function icoEntries(ico: Buffer) {
  expect(ico.readUInt16LE(2)).toBe(1);
  return Array.from({ length: ico.readUInt16LE(4) }, (_, i) => {
    const at = 6 + 16 * i;
    const offset = ico.readUInt32LE(at + 12);
    const png = ico.subarray(offset, offset + ico.readUInt32LE(at + 8));
    return { size: ico[at] ?? -1, png: png.subarray(1, 4).toString('ascii') === 'PNG', width: png.readUInt32BE(16) };
  });
}

/** Ancho, alto, tipo de color y primer píxel (RGB) de un PNG. */
function pngInfo(png: Buffer) {
  const idat: Buffer[] = [];
  for (let at = 8; at < png.length; at += 12 + png.readUInt32BE(at)) {
    if (png.toString('ascii', at + 4, at + 8) === 'IDAT') {
      idat.push(png.subarray(at + 8, at + 8 + png.readUInt32BE(at)));
    }
  }
  const raw = inflateSync(Buffer.concat(idat));

  // El primer píxel de la primera fila no depende del filtro.
  return { width: png.readUInt32BE(16), height: png.readUInt32BE(20), colorType: png[25], first: [...raw.subarray(1, 4)] };
}

describe('íconos de la marca (BLOG-164)', () => {
  it('icon.svg es el escudo tal cual', () => {
    expect(readFileSync(web('app/icon.svg'), 'utf8')).toBe(readFileSync(web('assets/img/escudo.svg'), 'utf8'));
  });

  it('favicon.ico trae el escudo en 16 y 32 px, y el admin usa el mismo', () => {
    const ico = readFileSync(web('app/favicon.ico'));
    expect(icoEntries(ico)).toEqual([
      { size: 16, png: true, width: 16 },
      { size: 32, png: true, width: 32 },
    ]);
    expect(readFileSync(admin('public/favicon.ico')).equals(ico)).toBe(true);
  });

  it('apple-icon.png es de 180 × 180, opaco, sobre #f0e7db', () => {
    // Tipo de color 2: RGB sin canal alfa (iOS pinta de negro la transparencia).
    expect(pngInfo(readFileSync(web('app/apple-icon.png')))).toEqual({ width: 180, height: 180, colorType: 2, first: [0xf0, 0xe7, 0xdb] });
  });

  it('los íconos del manifiesto existen con su tamaño; el maskable es opaco', () => {
    for (const size of [192, 512]) {
      const info = pngInfo(readFileSync(web(`public/icons/icon-${String(size)}.png`)));
      expect([info.width, info.height]).toEqual([size, size]);
    }
    expect(pngInfo(readFileSync(web('public/icons/icon-maskable-512.png')))).toEqual({
      width: 512,
      height: 512,
      colorType: 2,
      first: [0xf0, 0xe7, 0xdb],
    });
  });

  it('no quedan los íconos viejos', () => {
    expect(existsSync(web('app/icon.png'))).toBe(false);
    expect(existsSync(web('assets/img/logo.png'))).toBe(false);
    expect(existsSync(web('assets/img/leon.svg'))).toBe(false);
  });
});
