# Marca

## Logo

El logo del primer sitio web de León. Escudo = tradición europea, león = León, estrella del norte = el rumbo.

La fuente es `apps/web/assets/img/escudo.svg` (viewBox 64 × 64). Se usa tal cual, sin redibujar: la cabecera de la web (`components/brand-shield.tsx`) y la del admin (`admin-shell.ts`) lo llevan inline, y unos tests comprueban que sus formas son las del archivo.

## Paleta

| Color | Uso |
| --- | --- |
| `#14233f` | Azul marino: campo del escudo y facciones del león |
| `#e9b24c` | Oro: borde del escudo, melena y estrella del norte |
| `#f3d6a2` | Arena: cara del león |

El fondo de los íconos opacos (apple-icon y maskable) es `#f0e7db`, el crema del modo claro de la web.

## Tamaños

| Archivo | Tamaño | Notas |
| --- | --- | --- |
| Cabecera de la web | 28 × 28 px | Inline, `aria-hidden`; el link se nombra con su `aria-label`. Por debajo de 360 px solo se ve el escudo. |
| Cabecera del admin | 24 × 24 px | Inline, `aria-hidden`; el link se nombra con su texto. |
| `apps/web/app/icon.svg` | Vectorial | Copia exacta de `escudo.svg`. |
| `apps/web/app/favicon.ico` y `apps/admin/public/favicon.ico` | 16 y 32 px | Fondo transparente; el mismo archivo en los dos. A 16 px se reconocen el escudo y la melena; la estrella y las facciones se pierden. |
| `apps/web/app/apple-icon.png` | 180 × 180 px | Opaco sobre `#f0e7db`, escudo al 80 %. |
| `apps/web/public/icons/icon-192.png` e `icon-512.png` | 192 y 512 px | Manifiesto (`purpose: any`), fondo transparente. |
| `apps/web/public/icons/icon-maskable-512.png` | 512 px | Manifiesto (`purpose: maskable`), opaco sobre `#f0e7db`, escudo al 66 % para quedar dentro de la zona segura. |
| Imágenes para redes (`/og.png`, `/en/og.png`, `/blog/<slug>/og.png`) | 72 px dentro de 1200 × 630 | Sobre el fondo oscuro de la web, con el castillo de la isla a la derecha (BLOG-232). |

Los rasterizados los genera `node scripts/build-icons.mjs` desde la raíz, con el Chromium de Playwright del paquete `e2e`.
