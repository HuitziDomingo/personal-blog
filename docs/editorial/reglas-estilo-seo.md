# Reglas de estilo y SEO (`review_style_seo`)

La herramienta MCP `review_style_seo` revisa el estilo y el SEO de un post sin ningún modelo ([ADR-035](../adr/035-orquestador-del-agente-editorial.md), punto 5). Es determinista: el mismo texto da siempre los mismos hallazgos. El agente editorial decide qué hallazgos convierte en sugerencias y cómo las redacta; las reglas viven aquí y en el código, no en el prompt.

- **Código:** las reglas están en `services/api/internal/service/style_review.go` y la lectura del Markdown en `style_markdown.go`. El adaptador MCP (`internal/mcp/review_style_seo.go`) solo traduce la entrada y la salida.
- **Umbrales:** cada uno es una constante con nombre en `style_review.go`. Si cambias uno, cambia también esta página.
- **Red:** ninguna. La única lectura es a MongoDB, para comprobar los enlaces a otros posts, con el mismo puerto que `get_post`.

## Entrada

Una de las dos formas, nunca las dos:

| Forma | Argumentos | Para qué |
| --- | --- | --- |
| Post publicado | `slug` | Revisar un post que ya está en la web, igual que `get_post`. Útil con el Inspector o con un cliente MCP local. |
| Borrador | `title` y `content` obligatorios; `excerpt` opcional | Lo que usará el agente (ADR-035): revisa el borrador que León está editando, que todavía no está publicado o que difiere de la versión publicada. |

Límites del borrador: título hasta 200 caracteres y extracto hasta 500, como en el contrato (`docs/api/openapi.yaml`). Contenido hasta 100 000 caracteres: el contrato no tiene tope y sin uno un cliente podría mandar un texto enorme. Los errores son `invalid input: …` o `post not found`, en inglés como el resto del MCP.

## Salida

```json
{
  "findings": [
    { "rule": "heading-h1", "severity": "error", "message": "Heading \"Intro\" is an H1; …", "field": "content", "line": 3 }
  ],
  "count": 1,
  "truncated": false
}
```

- **`field`:** `title`, `excerpt` o `content`.
- **`line`:** la línea del contenido, desde 1. No aparece en el título ni en el extracto, ni en un hallazgo del contenido sin línea.
- **Orden:** título, extracto y contenido por línea.
- **Tope:** como mucho 50 hallazgos (`MaxStyleFindings`); con más, `truncated` es `true`. ADR-035, punto 4, limita el resultado de cada herramienta.
- **Mensajes:** en inglés, como los errores y las descripciones del resto del servidor MCP.

### Gravedades

| Gravedad | Significado |
| --- | --- |
| `error` | Rompe algo: un enlace, la accesibilidad o el esquema de la página. |
| `warning` | Conviene corregirlo. |
| `info` | Sugerencia o aviso. |

## Reglas

| Regla | Gravedad | Umbral (constante) | Qué revisa |
| --- | --- | --- | --- |
| `title-length` | warning | 30 a 60 caracteres (`TitleMinRunes`, `TitleMaxRunes`) | El largo del título. |
| `excerpt-length` | warning; info si está vacío | 70 a 160 caracteres (`ExcerptMinRunes`, `ExcerptMaxRunes`) | El largo del extracto. |
| `heading-h1` | error | — | Un H1 (`#` o subrayado con `===`) en el contenido. |
| `heading-skip` | warning | — | Un encabezado que salta niveles (H2 → H4, o H3 como primero). |
| `image-alt` | error | — | Una imagen sin texto alternativo. |
| `internal-link-broken` | error; info si no se comprobaron todos | 50 slugs distintos por revisión (`MaxCheckedInternalSlugs`) | Un enlace a `/blog/<slug>` que no es de un post publicado. |
| `paragraph-length` | warning | 150 palabras (`ParagraphMaxWords`) | Un párrafo demasiado largo. |
| `title-keywords-first-paragraph` | warning | la mitad de las palabras clave del título (`TitleKeywordMinShare`) | Las palabras clave del título en el primer párrafo. |

### `title-length`

El título es el `<title>` de la página y el H1 del post en la web (salvo que el post tenga un título SEO propio). Google corta el título de un resultado cerca de los 600 px, unos 60 caracteres. Con menos de 30 suele no describir el post. Cuenta caracteres, no bytes: «ó» cuenta uno.

### `excerpt-length`

El extracto es la meta description y la descripción de Open Graph (salvo que el post tenga una descripción SEO propia). Google corta el fragmento cerca de los 155 a 160 caracteres; el máximo es `ExcerptLength`, el largo del extracto que genera la API. Con menos de 70 se desaprovecha el fragmento. Un extracto vacío es `info`: la API lo genera con los primeros 160 caracteres del contenido, pero uno escrito controla el fragmento.

### `heading-h1` y `heading-skip`

La web pinta el título del post como el único `<h1>` de la página (`apps/web/app/(es)/blog/[slug]/page.tsx`) y el Markdown se renderiza sin bajar niveles. Por eso:

- Un `#` en el contenido es un segundo H1: rompe el esquema del documento para lectores de pantalla y buscadores.
- El contenido empieza en H2 y cada encabezado baja como mucho un nivel respecto del anterior. Subir de nivel (H4 → H2) siempre está bien.
- Tras un H1 en el contenido (que ya es un error), el siguiente se compara con ese H1.

### `image-alt`

Revisa `![alt](url)`, `![alt][ref]`, `![alt]` y `<img>` en HTML. Un alt vacío o solo con espacios cuenta como ausente. En HTML, `alt=""` marca una imagen decorativa, pero en el cuerpo de un post toda imagen tiene contenido, así que también se señala.

### `internal-link-broken`

- **Enlaces internos:** `/blog/<slug>` relativo al sitio, o con el host `huitzi.xyz` o `www.huitzi.xyz`. Se ignoran la query, el fragmento y la `/` final.
- **No son posts:** `/blog`, `/blog/page/N`, rutas relativas (`blog/x`) y otros hosts.
- **Formas:** `[texto](url)`, las definiciones `[ref]: url`, `<https://…>` y `<a href="…">`.
- **Comprobación:** un slug que no cumple el patrón de los slugs es roto sin consultar la base. Los demás se leen con `GetPublished`, una vez por slug distinto, como mucho 50 por revisión. Los enlaces que pasen de ese tope se avisan con un `info`. Un error de la base que no sea «no existe» termina la revisión con `internal error`.

### `paragraph-length`

Cuenta las palabras de cada párrafo, separadas por espacios, sin las URLs de los enlaces, las imágenes ni las etiquetas HTML. 150 palabras es el umbral habitual de las guías de legibilidad web (Yoast, por ejemplo): en pantalla, un párrafo más largo se lee como un muro. Las listas, las citas, las tablas, el HTML y el código no cuentan.

### `title-keywords-first-paragraph`

El primer párrafo es el primer bloque de párrafo con texto; una imagen sola no cuenta. Buscadores y lectores esperan que confirme de qué trata el post.

- **Tokenización:** minúsculas, sin acentos (`removeMarks`, la misma función que genera los slugs, así que «ñ» queda «n») y cortado en todo lo que no sea letra ni número.
- **Palabras clave:** los tokens del título de al menos 2 caracteres (`KeywordMinRunes`; «IA» y «Go» cuentan) que no estén en la lista de stopwords, sin repetir.
- **Stopwords:** 72 palabras en código (`keywordStopwords`): artículos, preposiciones, conjunciones y pronombres comunes del español, más unas pocas del inglés («the», «of», «how»…). Es corta a propósito: una palabra de más en la lista oculta una clave real.
- **Singular y plural:** sin stemmer. Se quita una «es» final a las palabras de más de 4 letras, una «s» a las de más de 3 y luego una «e» final, así que «agentes», «agente» y «agent» coinciden, y «redes» coincide con «red». Puede unir palabras distintas que comparten raíz; el riesgo es aceptable para una sugerencia.
- **Umbral:** hay hallazgo si aparecen menos de la mitad de las palabras clave, redondeando hacia arriba (con 3 claves hacen falta 2). El mensaje lista las que faltan.
- **Sin párrafo de texto:** si el contenido no tiene ninguno, la regla lo avisa sin línea.

## Cómo se lee el Markdown

La API no tiene un parser de Markdown como dependencia: el RAG ya lee el Markdown línea por línea (`chunker.go`), y esta revisión sigue el mismo enfoque y reutiliza sus funciones de bloques de código. Reconoce lo que las reglas necesitan y es una aproximación a CommonMark, no un parser completo:

- **Se ignora el código:** los bloques cercados (```` ``` ```` y `~~~`), los sangrados con 4 espacios o un tabulador (salvo tras una lista, donde son la continuación de un elemento) y el código en línea.
- **Encabezados:** ATX (`#` a `######`, con `#` de cierre opcionales) y setext (`===` y `---` bajo un párrafo).
- **Bloques:** un bloque son líneas seguidas sin línea en blanco. Se clasifica por su primera línea: lista, cita (`>`), tabla (`|`), HTML (`<`) o párrafo. Una lista o una cita interrumpen un párrafo.

Limitaciones conocidas:

- Un enlace o una imagen partidos en dos líneas no se detectan.
- En una imagen enlazada, `[![alt](img)](url)`, se revisa la imagen pero no el enlace exterior.
- Un párrafo que empieza con HTML en línea (`<abbr>…`) se toma como bloque HTML y no cuenta para las reglas de párrafo.
- Los bloques HTML (`<details>`, `<figure>`…) no se analizan como Markdown, pero sí se buscan sus `<img>` y `<a href>`.
- El título SEO y la descripción SEO del post no se revisan: la regla mira el título y el extracto, que son lo que se ve si no hay SEO propio.
