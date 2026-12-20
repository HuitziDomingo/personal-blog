# ADR-041: Trabajos administrados desde el admin
* Estado: Propuesto
* Fecha: 2026-12-20
* Autor: León Nieves Huitzitzili Domingo (borrador de Claude para su revisión)
* Reemplaza en parte: ADR-024, puntos 3 y 8, solo para los trabajos (el resto del portafolio no cambia)
* Complementa: ADR-017 y ADR-020 (ISR de la web), ADR-010 y ADR-016 (seguridad y límites), ADR-018 (editor), ADR-040 (imágenes en línea)

## Contexto
Los trabajos de `/works` (en español) y `/en/works` (en inglés) son código, no datos:

* **`apps/web/lib/site.ts`** define cada trabajo: `id` (que es el segmento de la URL), `title` (el de la rejilla), `heading` (el de la página), `year`, `link` (`label` y `href`) e `images`. Las imágenes son WebP importadas de `apps/web/assets/img/works/`.
* **`apps/web/lib/content/es.ts` y `en.ts`** guardan los textos de cada idioma, con el tipo `WorkText`: `summary` (la tarjeta y la meta description), `sections` (párrafos por sección, una sección por imagen) e `imageAlts`.
* **`WORK_IDS`** fija los seis ids que existen hoy: `santo-sazon`, `huitzi-xyz`, `debred`, `youtube`, `dalyza` y `aum`.
* **Rutas:** `app/(es)/works/[id]` y `app/(en)/en/works/[id]` se pregeneran en el build con `dynamicParams = false`, así que cualquier otro id da 404.
* **El sitemap** incluye las dos versiones de cada trabajo.
* **El orden** es el del arreglo.

Así lo decidió ADR-024, punto 3: un archivo de textos por idioma. El punto 8 añade que León aprueba cada texto antes del merge.

Agregar o corregir un trabajo exige un PR, un build y un despliegue de la web. León quiere administrarlos desde el admin, con un editor muy parecido al de posts. Ningún ADR decide dónde viven los trabajos como datos, cómo se editan ni cómo los lee la web.

Restricciones:

* No se pueden romper las URLs actuales: `/works/<id>` y `/en/works/<id>`, que ya están en el sitemap y en buscadores.
* Los trabajos son bilingües (ADR-024); los posts no.
* Nada de teléfono ni de otros datos personales en las páginas públicas.

## Alternativas consideradas
1. **Seguir en código y editar los archivos con un PR.** Es lo de hoy. Es simple y revisado, pero no cumple lo que se pide: cada cambio pasa por un PR y un despliegue.
2. **Archivos JSON o Markdown en el repo, editados desde el admin con la API de GitHub.** Mantiene el contenido versionado en git, pero el admin necesitaría un token de GitHub con permiso de escritura (otro secreto y otra superficie de ataque, ADR-010), y cada cambio seguiría costando un despliegue de Vercel.
3. **Una colección `works` en MongoDB, servida por la API y leída por la web con ISR, igual que los posts.** Reutiliza lo que ya existe: dominio y repositorio hexagonal, contrato spec-first (ADR-007), editor Milkdown (ADR-018), imágenes en línea (ADR-040), ISR y manejo de errores de la web (ADR-017 y ADR-020). El contenido deja de estar en git; Atlas ya tiene copias de seguridad, como para los posts.
4. **Un CMS externo (headless).** Sería otra cuenta, otro proveedor y otra dependencia para seis documentos. No se justifica.

Para los dos idiomas:

* **(a) Campos por idioma en el mismo documento** (`es` y `en`), con los dos idiomas obligatorios para publicar.
* **(b) Un documento por idioma, enlazados entre sí.** Complica el orden, el estado y el slug, que son comunes a los dos idiomas.
* **(c) Solo español y la versión en inglés opcional.** Las páginas `/en/works` quedarían incompletas o tendrían que mezclar idiomas, en contra de ADR-024.

## Decisión
Se elige la alternativa 3 con los idiomas de la opción (a).

1. **Modelo.** Un trabajo es un documento de la colección `works`:
   * Comunes a los dos idiomas:
     * `slug`: el segmento de la URL;
     * `client`: empresa o cliente;
     * `role`: el rol de León;
     * `startDate` y `endDate` en formato `YYYY-MM`; `endDate` es `null` si el trabajo sigue en curso;
     * `stack`: tags, con las mismas reglas que los tags de los posts;
     * `links`: de 0 a 5 enlaces con `label` y `href`;
     * `cover`: opcional, con `url` y `alt` por idioma;
     * `status`: `draft` o `published`;
     * `order`: un entero;
     * `publishedAt`, `createdAt` y `updatedAt`.
   * Por idioma, en `es` y `en`:
     * `title`: el de la rejilla;
     * `heading`: el de la página, opcional; si falta, se usa `title`;
     * `summary`: la tarjeta y la meta description, de hasta 300 caracteres;
     * `content`: la descripción en Markdown.

   Los campos `client`, `role` y las fechas son nuevos: hoy solo existe `year`. La web muestra el rango de años a partir de las fechas.
2. **Dominio y arquitectura.** Un agregado `Work` en `domain` con su servicio y su repositorio, con las mismas reglas hexagonales que `Post` (ADR-002): `domain` no importa gin, mongo ni `gen`. La colección tiene dos índices, creados de forma idempotente:
   * uno único en `slug`;
   * uno en `(status, order)`.
3. **Validación.**
   * Para guardar un borrador basta el `slug` y el `title` en español.
   * Para publicar hacen falta los dos idiomas completos: `title`, `summary` y `content` en `es` y en `en`. Así ninguna página `/en/works` queda incompleta, como pide ADR-024.
   * El `slug` sigue las reglas de los slugs de los posts.
   * Cada `href` debe ser `https:` (o `http:` solo en desarrollo). Se rechazan `mailto:`, `tel:` y `javascript:`.
   * Los largos máximos los fija el contrato.
4. **Datos personales.** Un trabajo no guarda teléfono, dirección ni correo de nadie:
   * la API rechaza los enlaces `tel:` y `mailto:` (punto 3);
   * el editor muestra un aviso fijo junto a la descripción: «No pongas teléfonos ni datos personales: esta página es pública».

   La API no intenta detectar teléfonos dentro del texto libre (daría falsos positivos con años y cifras). Esa responsabilidad es de León al revisar el contenido, y por eso nada se publica sin que él lo haga desde el admin.
5. **Endpoints admin.** Requieren sesión de admin y la protección de origen de ADR-010, con los límites de ADR-016:
   * `GET /api/v1/admin/works`: todos los trabajos, por `order`.
   * `POST /api/v1/admin/works`: crea un borrador.
   * `GET /api/v1/admin/works/{id}`: un trabajo en cualquier estado.
   * `PUT /api/v1/admin/works/{id}`: reemplaza los datos editables, incluido `status`. Publicar es pasar `status` a `published`.
   * `DELETE /api/v1/admin/works/{id}`: lo despublica y lo devuelve a borrador. No hay borrado físico, igual que los posts, que se archivan.
   * `PUT /api/v1/admin/works/order`: recibe la lista de ids en el nuevo orden.

   Los errores son `application/problem+json` con mensajes en inglés, como el resto de la API.
6. **Endpoints públicos.**
   * `GET /api/v1/works`: los trabajos publicados, por `order`, con los campos de la tarjeta en los dos idiomas.
   * `GET /api/v1/works/{slug}`: el detalle de un trabajo publicado. Un borrador o un slug que no existe da `404`.

   Los dos responden en los dos idiomas: la web elige el que corresponde a la página. No exponen `createdAt`, el id interno ni nada del admin.
7. **Slug y URLs.**
   * El `slug` se puede cambiar mientras el trabajo no se ha publicado nunca, es decir, mientras `publishedAt` sea `null`. Después la API rechaza el cambio con `409`. Así una URL pública no se rompe y no hacen falta redirecciones.
   * Las rutas de la web no cambian: `/works/<slug>` y `/en/works/<slug>`.
   * La migración (punto 11) conserva los seis ids actuales como slugs.
8. **Imágenes.**
   * La portada y las imágenes en línea se suben con el endpoint de ADR-040, `POST /api/v1/admin/images`, sin cambios: JPEG o PNG, recodificados sin metadatos.
   * La portada es una imagen que sube el autor, no generada con IA, así que no aplica el flujo de ADR-026 ni ADR-029.
   * El texto alternativo es obligatorio por idioma: en `cover.alt` para la portada y en el Markdown para las imágenes en línea.
   * Las imágenes que ya no se usan se quedan en el almacén, como acepta ADR-040, punto 9.
9. **Admin.**
   * Una sección «Trabajos» en el menú, con una lista ordenable (botones subir y bajar, accesibles con teclado) y un editor muy parecido al de posts:
     * los campos comunes;
     * dos pestañas, Español e Inglés, con `title`, `heading`, `summary` y `content` (el editor Milkdown de ADR-018 con su botón de imagen);
     * la portada;
     * los enlaces;
     * el estado.
   * Usa los mismos toasts, guardas de cambios sin guardar y mensajes de error que el editor de posts.
   * No tiene el asistente ni el agente editorial: quedan fuera de alcance.
10. **Web.**
    * Las páginas de trabajos leen la API pública con ISR de 60 s, como el blog (ADR-017).
    * `generateStaticParams` pregenera todos los trabajos publicados, porque son pocos y caben en el límite de ADR-020.
    * `dynamicParams` pasa a `true`, para que un trabajo publicado después del build se genere en su primera visita.
    * Un `429` o `5xx` de la API nunca se convierte en `404` (ADR-020, punto 3).
    * El Markdown se sanitiza en el servidor con `packages/markdown`, igual que los posts (ADR-017, punto 5).
    * El sitemap y los `hreflang` salen de la API.
    * La imagen para redes de cada trabajo sigue el patrón de BLOG-232: su título sobre la tarjeta de la marca.
    * Si la API no responde durante el build, el índice muestra un estado vacío con el mismo manejo de errores que `/blog`, no un error de build.
11. **Migración.**
    * Un comando `make api-import-works` crea en Mongo los seis trabajos actuales a partir de un JSON generado desde `lib/site.ts` y `lib/content/{es,en}.ts`, con los mismos slugs, textos y orden. Es un simulacro salvo con `DRY_RUN=0`, como los demás comandos de importación.
    * Cada sección de hoy pasa a ser un párrafo del Markdown, con su imagen en línea y su `imageAlt` en cada idioma.
    * `year` pasa a `startDate`, con el mes en `01`. `client` y `role` quedan vacíos hasta que León los complete: no se inventan.
    * Las imágenes WebP actuales se suben al almacén con la clave `works/{hash}.webp`. Antes, el comando quita los fragmentos `EXIF` y `XMP ` del contenedor RIFF, sin decodificar la imagen y sin dependencias nuevas.
    * Después se migra a producción como los posts (`make prod-migrate-content` o un comando equivalente), y eso lo corre León.
    * Mientras tanto, la web sigue usando `lib/site.ts`. El PR que cambia la web a la API solo se mergea cuando producción ya tenga los seis trabajos. Después se borran los textos y las imágenes de los trabajos del repo.
12. **Seguridad.** Todo endpoint nuevo cumple ADR-010, y cada PR lo explica:
    * autenticación y origen en los endpoints admin;
    * límite de cuerpo;
    * validación de largos y de URLs;
    * Markdown sanitizado al mostrarse;
    * sin datos internos en las respuestas públicas.

    La CSP de la web y la del admin no cambian.
13. **Tests.** Siguen ADR-003 y ADR-015:
    * **Dominio:** validación de borrador y de publicado, el slug que no cambia tras publicar y el orden.
    * **Servicio:** con fakes del repositorio.
    * **Handlers:** los códigos `200`, `201`, `400`, `401`, `403`, `404`, `409` y `429`.
    * **Repositorio:** tests de integración con Mongo.
    * **Admin:** Vitest con Testing Library.
    * **Web:** páginas e ISR contra una API falsa.
    * **E2E:** crear un trabajo, publicarlo y verlo en la API pública.
14. **Orden de implementación.** Un PR por paso:
    1. contrato y API;
    2. admin;
    3. comando de migración;
    4. la web, que lee de la API;
    5. limpieza del código estático.

    Ningún código se escribe hasta que este ADR esté aceptado.

## Consecuencias
* **Positivas:** León agrega o corrige un trabajo sin PR ni despliegue, con el mismo editor que conoce. La web y el admin reutilizan lo de los posts: ISR, Markdown sanitizado, imágenes de ADR-040 y toasts. Las URLs públicas no cambian.
* **Negativas:**
  * El contenido de los trabajos sale de git: pierde el historial de cambios y la revisión en PR que pedía ADR-024, punto 8. A cambio, nada se publica sin que León lo haga desde el admin, y Atlas guarda copias de seguridad.
  * Las páginas de trabajos dependen de la API como el blog: si la API cae, se sirve lo que ya está en caché.
  * Hay que mantener los dos idiomas en el admin.
* **ADR-024:** los puntos 3 (un archivo de textos por idioma) y 8 (León aprueba los textos antes del merge) dejan de aplicar a los trabajos. Siguen vigentes para el resto del portafolio. Al aceptar este ADR, la línea Estado de ADR-024 se actualiza para indicar ese reemplazo parcial.
* **Arquitectura:** el PR de la API añade la colección y los endpoints a `docs/architecture.architecture.json`, y se corre `make docs-architecture`.
* **Pendiente de decidir al implementar, sin ADR:** los largos máximos exactos de cada campo, en el contrato; y si `client` y `role` se muestran en la tarjeta o solo en la página.
