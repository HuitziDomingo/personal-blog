// El escudo de la cabecera del admin (BLOG-164) es el de la web,
// apps/web/assets/img/escudo.svg, tal cual: mismas formas y atributos.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

/** Las formas dentro del primer <svg> del texto, sin espacios de sobra. */
function shapes(text) {
  const match = /<svg[^>]*>([\s\S]*?)<\/svg>/.exec(text);
  assert.ok(match, 'no hay <svg>');

  return match[1].replace(/\s+/g, ' ').replace(/> </g, '><').trim();
}

test('el escudo de admin-shell.ts es el de la web (BLOG-164)', () => {
  const web = readFileSync(new URL('../../web/assets/img/escudo.svg', import.meta.url), 'utf8');
  const shell = readFileSync(new URL('../src/app/core/layout/admin-shell.ts', import.meta.url), 'utf8');

  assert.equal(shapes(shell), shapes(web));
});
