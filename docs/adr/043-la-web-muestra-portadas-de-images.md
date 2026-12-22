# ADR-043: La web muestra las portadas guardadas en images/
* Estado: Aceptado
* Fecha: 2026-12-21
* Autor: León Nieves Huitzitzili Domingo (borrador de Claude para su revisión)
* Reemplaza en parte: ADR-042, punto 3 (la frase «`next/image` la sirve sin cambiar `remotePatterns`»)
* Complementa: ADR-026, punto 9, y ADR-040, punto 5 (dónde se guardan las imágenes), y ADR-041 (portadas de los trabajos)

## Contexto
ADR-042, punto 3, dice que una portada subida por el autor, guardada en `images/{hash}.{jpg|png}` (ADR-040, punto 5), la sirve `next/image` sin cambiar `remotePatterns`. Esa premisa es falsa, y se encontró al implementar BLOG-248:

* En producción, `COVER_IMAGES_BASE_URL` es `https://storage.googleapis.com/<bucket>/covers/` (`docs/deploy/variables.md`, runbook de despliegue). En desarrollo, `http://localhost:8080/media/covers/`.
* `next.config.ts` solo agrega ese prefijo a `images.remotePatterns`, y `displayableCover` (`apps/web/lib/cover.ts`) descarta cualquier portada fuera de él.
* Así, una portada en `images/` no se mostraría en la web: el post saldría sin portada.

Las portadas de los trabajos (ADR-041) también se suben a `images/` con el endpoint de ADR-040, y chocarán con lo mismo cuando la web las lea de la API (BLOG-243).

## Alternativas Consideradas
* Opción A (Seleccionada): la web acepta un segundo prefijo, `images/`, hermano de `covers/` en el mismo bucket, sin variable nueva.
* Opción B: cambiar `COVER_IMAGES_BASE_URL` en Vercel a la raíz del bucket. Descartada: `next/image` aceptaría cualquier objeto del bucket, `cv/` incluido.
* Opción C: que la API copie la imagen a `covers/{postId}/{hash}` al asignarla. Descartada: cada portada se guardaría dos veces, y no resuelve las portadas de los trabajos.

## Decisión
1. **Prefijo derivado.** Si la ruta de `COVER_IMAGES_BASE_URL` termina en `/covers/`, la web acepta además el prefijo hermano: la misma URL con `/images/` en lugar de `/covers/` (por ejemplo `https://storage.googleapis.com/<bucket>/images/`). Si no termina en `/covers/`, solo acepta `COVER_IMAGES_BASE_URL`, como hasta ahora. No hay variable nueva ni cambios en Vercel ni en el almacén.
2. **Solo las claves de ADR-040.** Bajo `images/`, `displayableCover` acepta solo un nombre de archivo de 24 caracteres hexadecimales con extensión `jpg` o `png` (`^[0-9a-f]{24}\.(jpg|png)$`), sin subcarpetas, consulta ni fragmento. `remotePatterns` agrega `images/**` con el mismo origen.
3. **Nada más cambia.** La CSP no cambia: el navegador pide las portadas a `/_next/image`. Las imágenes en línea del contenido siguen siendo `<img>` del Markdown, sin `next/image`. El resto de ADR-042, punto 3 (qué URLs acepta la API), sigue vigente.
4. **Tests.** `coverRemotePatterns` con y sin `/covers/` al final, y `displayableCover` con una portada en `images/` válida y con claves que no son de ADR-040 (otra carpeta, otro largo, otra extensión, consulta).

## Consecuencias
* **Positivas**: Las portadas subidas, y después las de los trabajos, se ven en la web sin tocar Vercel. `next/image` sigue sin aceptar `cv/` ni otros objetos del bucket.
* **Negativas**: La web supone que `images/` es hermano de `covers/`: si el almacén cambia sus carpetas, hay que ajustarlo aquí. Cualquier imagen en línea en `images/` se podría pedir a `/_next/image`, y cada portada en `images/` gasta cuota de optimización de imágenes de Vercel, como las de `covers/`.
