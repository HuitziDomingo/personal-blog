import { existsSync } from 'node:fs';
import { join } from 'node:path';

import { describe, expect, it } from 'vitest';

import manifest from '@/app/manifest';

describe('manifest.webmanifest (BLOG-164)', () => {
  it('trae los íconos de 192 y 512 y uno maskable, y todos existen en public/', () => {
    const { icons = [] } = manifest();

    expect(icons.map(({ sizes, purpose }) => `${String(sizes)} ${String(purpose)}`)).toEqual(['192x192 any', '512x512 any', '512x512 maskable']);
    for (const { src } of icons) {
      expect(existsSync(join(__dirname, '..', 'public', src))).toBe(true);
    }
  });
});
