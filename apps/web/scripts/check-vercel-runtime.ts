// Comprueba que el render de un post funciona en un runtime como el de Vercel
// (BLOG-179). Las funciones de Vercel arrancan Node con
// --no-experimental-require-module: un paquete CommonJS externo que hace
// require() de un módulo ESM falla ahí, aunque en local y en el build funcione.
// Así se rompió la regeneración ISR de /blog/[slug] con jsdom.
//
// Sobre el build ya hecho (`next build`), arranca `next start` con ese flag y
// con la configuración ya serializada en .next/required-server-files.json, como
// en Vercel, donde next.config.ts no se vuelve a cargar. Una API falsa sirve un
// post que no se pregeneró, así que la página se renderiza en el servidor en
// esta petición: el mismo camino que una regeneración ISR. Falla si la página
// no responde 200, si el HTML no sale sanitizado o si no muestra el comentario.
//
// Uso: node scripts/check-vercel-runtime.ts (después de `next build`)

import { spawn } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { fileURLToPath } from 'node:url';

const WEB_DIR = fileURLToPath(new URL('..', import.meta.url));
const SLUG = 'runtime-check';
const NOW = '2026-12-01T10:00:00Z';
const TIMEOUT_MS = 60_000;

const summary = {
  id: 'p1',
  authorId: 'a1',
  title: 'Runtime check',
  slug: SLUG,
  excerpt: 'Post de la comprobación del runtime',
  tags: ['ci'],
  status: 'published',
  publishedAt: NOW,
  createdAt: NOW,
  updatedAt: NOW,
};

// Vectores de XSS que el sanitizador debe quitar, un link externo y un bloque
// de código (el resaltado también corre en el servidor).
const content = [
  '# Encabezado del check',
  '',
  'Un [link externo](https://example.com).',
  '',
  '<script>alert(1)</script>',
  '',
  '<img src="https://example.com/a.png" onerror="alert(2)">',
  '',
  '[js](javascript:alert(3))',
  '',
  '```ts',
  'const answer = 42;',
  '```',
].join('\n');

const comment = { id: 'c1', name: 'Ana', content: 'Hola', byAuthor: false, createdAt: NOW };

function json(body: unknown): string {
  return JSON.stringify(body);
}

function startFakeApi(): Promise<Server> {
  const server = createServer((req, res) => {
    const { pathname } = new URL(req.url ?? '/', 'http://localhost');
    const routes: Record<string, unknown> = {
      '/api/v1/posts': { items: [summary], total: 1, limit: 100, offset: 0 },
      [`/api/v1/posts/${SLUG}`]: { ...summary, content },
      [`/api/v1/posts/${SLUG}/comments`]: { items: [comment], total: 1, limit: 100, offset: 0, aiModeration: true },
    };
    const body = routes[pathname];
    res.writeHead(body === undefined ? 404 : 200, { 'content-type': 'application/json' });
    res.end(json(body ?? { error: 'not found' }));
  });

  return new Promise((resolve) => server.listen(0, '127.0.0.1', () => { resolve(server); }));
}

function freePort(): Promise<number> {
  const server = createServer();

  return new Promise((resolve) => {
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address() as AddressInfo;
      server.close(() => { resolve(port); });
    });
  });
}

async function fetchUntilUp(url: string, deadline: number): Promise<Response> {
  for (;;) {
    try {
      return await fetch(url);
    } catch (error) {
      if (Date.now() > deadline) {
        throw new Error(`next start did not answer at ${url}`, { cause: error });
      }
      await new Promise((resolve) => setTimeout(resolve, 500));
    }
  }
}

/** Lo que el HTML del post debe cumplir; cada entrada es [descripción, ok]. */
function checks(html: string): [string, boolean][] {
  return [
    ['renders the post body', html.includes('Encabezado del check')],
    ['removes <script>', !html.includes('alert(1)')],
    ['removes event handlers', !/onerror/i.test(html)],
    ['removes javascript: URLs', !html.includes('javascript:')],
    ['external link opens in a new tab', /href="https:\/\/example\.com" target="_blank" rel="noopener noreferrer"/.test(html)],
    ['highlights code', html.includes('--shiki-')],
    ['shows the approved comment', /Comentarios(?:<!-- -->)?\s*<span[^>]*>\((?:<!-- -->)?1(?:<!-- -->)?\)/.test(html)],
  ];
}

async function main(): Promise<void> {
  const required = JSON.parse(readFileSync(new URL('../.next/required-server-files.json', import.meta.url), 'utf8')) as {
    config: unknown;
  };
  const api = await startFakeApi();
  const apiUrl = `http://127.0.0.1:${String((api.address() as AddressInfo).port)}`;
  const port = await freePort();

  let log = '';
  const next = spawn(process.execPath, ['node_modules/next/dist/bin/next', 'start', '--port', String(port)], {
    cwd: WEB_DIR,
    env: {
      ...process.env,
      NODE_OPTIONS: '--no-experimental-require-module',
      __NEXT_PRIVATE_STANDALONE_CONFIG: JSON.stringify(required.config),
      API_BASE_URL: apiUrl,
      COMMENTS_ENABLED: 'true',
      SITE_URL: `http://localhost:${String(port)}`,
      NEXT_TELEMETRY_DISABLED: '1',
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  next.stdout.on('data', (chunk: Buffer) => (log += chunk.toString()));
  next.stderr.on('data', (chunk: Buffer) => (log += chunk.toString()));

  try {
    const response = await fetchUntilUp(`http://localhost:${String(port)}/blog/${SLUG}`, Date.now() + TIMEOUT_MS);
    const html = await response.text();
    const results: [string, boolean][] = [['responds 200', response.status === 200], ...checks(html)];
    for (const [name, ok] of results) {
      console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}`);
    }
    if (results.some(([, ok]) => !ok)) {
      console.error(`\nnext start log:\n${log}`);
      process.exitCode = 1;
    }
  } finally {
    // Solo el proceso que arrancó este script, por su referencia.
    next.kill('SIGTERM');
    api.close();
  }
}

await main();
