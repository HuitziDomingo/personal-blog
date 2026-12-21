#!/usr/bin/env node
/**
 * Genera apps/web/assets/img/castillo.webp, el castillo decorativo de la web
 * (BLOG-230), y castillo.png, la misma imagen para las imágenes de redes
 * (BLOG-232: ImageResponse no decodifica WebP), a partir del nodo `building_castle_red` de la isla del hero
 * (apps/web/public/models/isla/isla.gltf, KayKit, CC0). Lo renderiza con el
 * three de apps/web en el Chromium de Playwright, que ya instala el paquete
 * e2e: sin dependencias nuevas.
 *
 * Uso: node scripts/build-castle-image.mjs
 * (con CHROMIUM_PATH=<ejecutable> si el Chromium de esta versión de
 * Playwright no está descargado).
 *
 * - Solo el castillo, con la textura de la isla, las mismas luces de
 *   components/island/island-scene.tsx (ambiente 1.4, sol 2.2 y relleno 0.6),
 *   el mismo FOV (30°), la misma elevación de cámara (25°) y el mismo giro
 *   inicial (45°).
 * - Se renderiza a 4× y se reduce en un canvas 2D (antialiasing), recortado a
 *   la silueta con un margen pequeño y fondo transparente.
 * - El lado mayor mide HEIGHT px: el doble del mayor uso (la 404, 128 px de
 *   alto), para pantallas 2×. next/image genera los tamaños menores.
 */
import { readFileSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { basename, dirname, extname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..');
const WEB = join(ROOT, 'apps/web');
const OUT = join(WEB, 'assets/img/castillo.webp');
const OUT_PNG = join(WEB, 'assets/img/castillo.png');
const UTILS = join(WEB, 'node_modules/three/examples/jsm/utils');
const HEIGHT = 256;
const SUPERSAMPLE = 4;
const MARGIN = 0.03;
const QUALITY = 0.82;
const ORIGIN = 'http://castle.local';

// Playwright vive en el paquete e2e; se resuelve desde ahí.
const { chromium } = createRequire(join(ROOT, 'e2e/package.json'))('@playwright/test');

/** Archivos que pide la página: three, su GLTFLoader (y sus utils) y el modelo de la isla. */
const FILES = {
  '/three.module.js': join(WEB, 'node_modules/three/build/three.module.js'),
  '/three.core.js': join(WEB, 'node_modules/three/build/three.core.js'),
  '/GLTFLoader.js': join(WEB, 'node_modules/three/examples/jsm/loaders/GLTFLoader.js'),
  '/isla/isla.gltf': join(WEB, 'public/models/isla/isla.gltf'),
  '/isla/isla.bin': join(WEB, 'public/models/isla/isla.bin'),
  '/isla/baseColor.png': join(WEB, 'public/models/isla/baseColor.png'),
};
const TYPES = { '.js': 'text/javascript', '.gltf': 'model/gltf+json', '.bin': 'application/octet-stream', '.png': 'image/png' };

const PAGE = `<!doctype html><html><body style="margin:0">
<script type="importmap">{"imports":{"three":"/three.module.js"}}</script>
<script type="module">
import { AmbientLight, Box3, DirectionalLight, Group, PerspectiveCamera, Scene, Vector3, WebGLRenderer } from 'three';
import { GLTFLoader } from '/GLTFLoader.js';

const FOV = 30, ELEVATION = (25 * Math.PI) / 180, START_ANGLE = Math.PI / 4;
const gltf = await new GLTFLoader().loadAsync('/isla/isla.gltf');
const castle = gltf.scene.getObjectByName('building_castle_red');
castle.removeFromParent();
castle.position.set(0, 0, 0);

const scene = new Scene();
scene.add(new AmbientLight(0xffffff, 1.4));
const sun = new DirectionalLight(0xffffff, 2.2);
sun.position.set(5, 10, 7);
scene.add(sun);
const fill = new DirectionalLight(0xffffff, 0.6);
fill.position.set(-4, -6, -3);
scene.add(fill);

const pivot = new Group();
pivot.rotation.y = START_ANGLE;
pivot.add(castle);
scene.add(pivot);
pivot.updateMatrixWorld(true);
const box = new Box3().setFromObject(pivot);
const center = box.getCenter(new Vector3());
pivot.position.sub(center);
const radius = box.getSize(new Vector3()).length() / 2;

const size = ${String(HEIGHT * SUPERSAMPLE)};
const renderer = new WebGLRenderer({ antialias: true, alpha: true, preserveDrawingBuffer: true });
renderer.setPixelRatio(1);
renderer.setSize(size, size);
renderer.setClearColor(0x000000, 0);
const camera = new PerspectiveCamera(FOV, 1, 0.1, 1000);
const distance = radius / Math.sin((FOV * Math.PI) / 360);
camera.position.set(0, Math.sin(ELEVATION), Math.cos(ELEVATION)).multiplyScalar(distance);
camera.lookAt(0, 0, 0);
renderer.render(scene, camera);

// Recorte a la silueta: la caja de los píxeles con alfa.
const big = document.createElement('canvas');
big.width = big.height = size;
const bctx = big.getContext('2d');
bctx.drawImage(renderer.domElement, 0, 0);
const { data } = bctx.getImageData(0, 0, size, size);
let x0 = size, y0 = size, x1 = -1, y1 = -1;
for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) {
  if (data[(y * size + x) * 4 + 3] > 8) { x0 = Math.min(x0, x); x1 = Math.max(x1, x); y0 = Math.min(y0, y); y1 = Math.max(y1, y); }
}
const w = x1 - x0 + 1, h = y1 - y0 + 1, pad = Math.round(Math.max(w, h) * ${String(MARGIN)});
const scale = ${String(HEIGHT)} / (Math.max(w, h) + 2 * pad);
const out = document.createElement('canvas');
out.width = Math.round((w + 2 * pad) * scale);
out.height = Math.round((h + 2 * pad) * scale);
const ctx = out.getContext('2d');
ctx.imageSmoothingQuality = 'high';
ctx.drawImage(big, x0 - pad, y0 - pad, w + 2 * pad, h + 2 * pad, 0, 0, out.width, out.height);
window.result = { url: out.toDataURL('image/webp', ${String(QUALITY)}), png: out.toDataURL('image/png'), width: out.width, height: out.height };
</script></body></html>`;

const browser = await chromium.launch(process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {});
try {
  const page = await browser.newPage();
  page.on('pageerror', (error) => {
    console.error(error);
  });
  await page.route(`${ORIGIN}/**`, (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname === '/') {
      return route.fulfill({ contentType: 'text/html', body: PAGE });
    }
    const file = pathname.startsWith('/utils/') ? join(UTILS, basename(pathname)) : FILES[pathname];
    return file
      ? route.fulfill({ contentType: TYPES[extname(file)], body: readFileSync(file) })
      : route.fulfill({ status: 404, body: '' });
  });
  await page.goto(`${ORIGIN}/`);
  const { url, png, width, height } = await page.waitForFunction(() => window.result, null, { timeout: 60_000 }).then((h) => h.jsonValue());
  const webp = Buffer.from(url.split(',')[1], 'base64');
  writeFileSync(OUT, webp);
  console.log(`castillo.webp: ${String(width)} × ${String(height)}, ${String(webp.length)} bytes`);
  const pngBytes = Buffer.from(png.split(',')[1], 'base64');
  writeFileSync(OUT_PNG, pngBytes);
  console.log(`castillo.png: ${String(width)} × ${String(height)}, ${String(pngBytes.length)} bytes`);
} finally {
  await browser.close();
}
