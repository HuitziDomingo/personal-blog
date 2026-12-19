# ADR-040: Imágenes en línea subidas desde el editor
* Estado: Propuesto
* Fecha: 2026-12-19
* Autor: León Nieves Huitzitzili Domingo (borrador de Claude para su revisión)
* Complementa: ADR-018 (editor Milkdown), ADR-026 y ADR-029 (almacenamiento y validación de imágenes) y ADR-028 (primera subida de archivos)

## Contexto
El editor de posts del admin no puede insertar una imagen dentro del contenido: la barra no tiene botón de imagen, y arrastrar o pegar un archivo no hace nada. Hoy la única forma es escribir a mano `![alt](url)` con una URL que ya exista en algún sitio.

Ningún ADR decide cómo se suben estas imágenes:

* ADR-026 y ADR-029 cubren solo las portadas generadas con IA: se suben al aceptar una vista previa firmada por la API (`acceptCover`), no un archivo del autor.
* ADR-028 cubre el CV en PDF (`uploadCV`): es el precedente de subida de archivos del autor.
* `make api-migrate-inline-images` (BLOG-181, #206) copió una sola vez al bucket las 4 imágenes en línea de la web anterior, con claves `posts/{id}/{hash}.{ext}`. Es un comando de migración, no un flujo del admin.

El Markdown ya admite imágenes: `packages/markdown` permite `<img>` con `src` `https:` (o relativa al mismo origen), y la CSP de la web y la del admin ya aceptan `img-src https:`. Falta la subida.

## Alternativas Consideradas
* Opción A (Seleccionada): Un endpoint de subida en la API que guarda la imagen en el almacén de archivos (`FileStore`, `FILES_*`) y devuelve su URL pública. El admin inserta `![alt](url)` en el editor.
* Opción B: La función `ImageBlock` de Milkdown Crepe con su `onUpload`. Descartada como base: crea un nodo propio con pie de foto y proporción que se serializa con extras, y ADR-018, punto 6, pide no activar funciones de Crepe que inserten contenido fuera de lo que `packages/markdown` admite. Se puede reconsiderar con su propio ADR.
* Opción C: Imágenes en base64 (`data:`) dentro del Markdown. Descartada: `packages/markdown` borra `data:` en `src` (ADR-010) e inflaría cada post en Mongo.
* Opción D: Subida directa del navegador al bucket con una URL firmada de GCS. Descartada: exige permisos nuevos en la cuenta de servicio y CORS en el bucket (fuera del repo, ADR-025, punto 14), y no funciona igual con el almacén en disco de desarrollo.

## Decisión
1. **Endpoint.** `POST /api/v1/admin/images`, solo para un admin autenticado, con la protección de origen de ADR-010. No depende de un post: sirve también en un post nuevo que aún no se ha guardado. El cuerpo es la imagen tal cual (`image/jpeg`, `image/png` o `image/webp`), como `uploadCV`, sin base64 ni multipart. Responde `201` con `{ url, contentType, width, height, size }`.
2. **Validación.** La API comprueba el tipo por la firma del archivo y no por la extensión ni por el `Content-Type` declarado (ADR-010, ADR-029, punto 2): solo JPEG, PNG y WebP. Tamaño máximo de 2 MiB, el mismo de las portadas y el CV. Dimensiones legibles y de no más de 4096 px por lado. Sin mínimo de tamaño, a diferencia de las portadas: una captura pequeña es válida. GIF y SVG no se aceptan (SVG puede llevar scripts).
3. **Sin recodificar.** La imagen se guarda tal como llega, como en ADR-029: la librería estándar de Go no codifica WebP y recodificar exigiría una dependencia nueva. La web la sirve como cualquier imagen del contenido.
4. **Metadatos.** Antes de guardarla, la API quita los bloques de metadatos (EXIF y XMP; en PNG los fragmentos `eXIf`, `tEXt`, `iTXt` y `zTXt`) sin tocar los píxeles. Una foto del celular puede llevar la ubicación GPS, y el post es público. Si el archivo no se puede limpiar con seguridad, se rechaza con `400`.
5. **Almacenamiento.** El mismo `FileStore` del CV y las portadas (GCS en producción y disco en desarrollo), con la clave `images/{hash}.{ext}`: los primeros 24 caracteres hexadecimales del SHA-256 de los bytes guardados y la extensión del tipo detectado. El nombre lo genera la API. La misma imagen subida dos veces da la misma URL. Se guarda con el `Content-Type` del tipo detectado y `Content-Disposition: inline`, como las portadas, y se sirve desde el dominio del almacén y no desde `huitzi.xyz` ni `admin.huitzi.xyz` (ADR-028, punto 6). No se guardan metadatos en Mongo.
6. **Límites.** Un límite de peticiones propio por usuario (por defecto 30 por hora, configurable), además de los de ADR-016. El límite de cuerpo de la ruta se fija a 2 MiB más margen aunque `MAX_BODY_BYTES` sea menor.
7. **Sin almacén.** Si `FILES_STORE` no está configurado, la API responde `503` (`FileStorageUnavailable`, el de `uploadCV`) y el admin muestra el error. No hay un interruptor propio.
8. **Admin.** Un botón de imagen en la barra del editor abre el selector de archivos. Pegar o soltar una imagen en el editor sigue el mismo camino. Antes de subir, el admin comprueba tipo y tamaño para avisar pronto, pero la validación que cuenta es la de la API. Tras subirla, un diálogo pide el texto alternativo (obligatorio, de 1 a 200 caracteres, con la opción explícita de marcarla como decorativa con `alt` vacío) y el editor inserta `![alt](url)` donde estaba el cursor. Cancelar el diálogo no inserta nada.
9. **Borrado.** Quitar la imagen del Markdown no la borra del almacén, igual que las portadas (ADR-026). Las imágenes huérfanas se aceptan en el MVP.
10. **Web y CSP.** Sin cambios: las imágenes las sirve el dominio del almacén y ya entran en `img-src https:` de las dos CSP. `packages/markdown` no cambia.
11. **Tests.** Servicio con fakes del `FileStore` (ADR-015): tipos aceptados y rechazados por firma, tamaño, dimensiones, limpieza de metadatos y clave por hash. Handler: `201`, `400`, `401`, `403`, `413`, `429` y `503`. Admin: botón, pegar y soltar, diálogo del texto alternativo e inserción del Markdown, con Vitest. Un flujo de Bruno para la subida.

## Consecuencias
* **Positivas**: El autor inserta imágenes sin salir del editor. El Markdown guardado sigue siendo `![alt](url)`, sin HTML ni nodos propios. Se reutilizan el almacén, la validación por firma y el modelo de seguridad de ADR-026, ADR-028 y ADR-029. Ninguna CSP cambia.
* **Negativas**: Una ruta más de subida de archivos amplía la superficie de ataque de la API. Quitar metadatos sin recodificar exige un parser propio de los contenedores JPEG, PNG y WebP, con sus tests. Las imágenes huérfanas se acumulan en el bucket. Sin recodificar, una imagen grande (hasta 2 MiB) se sirve en el contenido sin optimizar, salvo que la web la pase por `next/image`.
