# Orquestador de agentes: estado actual

Foto del código en `main` a 2026-11-30 (commit `23ba3d6`, BLOG-167). Describe lo que hay, no lo que se quiere. Las referencias `archivo:línea` son de ese commit; si el código cambia, este documento puede quedar viejo.

## Resumen

**Hoy no hay un orquestador de agentes.** Ningún componente decide en tiempo de ejecución qué herramienta llamar, encadena pasos según la respuesta de un modelo ni le da herramientas a un LLM. Lo que existe son dos piezas separadas que no se tocan:

1. **Cuatro workflows de IA dentro de la API** (Go), todos sobre Gemini y todos con orden fijo decidido por el código. Cada ADR lo dice explícitamente: «workflow, no agente» ([ADR-021](../adr/021-asistente-de-escritura-con-ia-v1.md), [ADR-026](../adr/026-portadas-generadas-con-ia.md) punto 1, [ADR-027](../adr/027-rag-sobre-los-posts-del-autor.md) punto 1) o «clasificador» ([ADR-022](../adr/022-comentarios-con-moderacion-asistida-por-ia.md) punto 4). El modelo recibe el texto como dato, devuelve JSON con esquema, sin herramientas y sin reintentos (`services/api/internal/assistant/gemini/gemini.go:35-36`).
2. **Un servidor MCP de solo lectura por stdio** (`services/api/cmd/mcp`), con 3 herramientas y 2 recursos sobre los posts publicados. No está conectado a ningún cliente ni LLM ([ADR-019](../adr/019-servidor-mcp-como-adaptador.md) punto 6), no se despliega (el `Dockerfile` solo compila `./cmd/api`, `services/api/Dockerfile:9`) y ningún workflow de la API lo usa.

Ni la especificación de Obsidian ni el roadmap definen todavía un orquestador: la única tarea abierta con «agente» en el nombre es BLOG-026 (`AgentSummary` en los posts), sin especificación. ADR-019 punto 6 exige un ADR nuevo para escritura por MCP, transporte HTTP y autenticación de agentes.

## Diagrama

```mermaid
flowchart LR
  subgraph BO["Back office: apps/admin (Angular)"]
    ED["Editor: panel «Asistente»<br/>(solo build development)"]
    AJ["Ajustes: estado RAG<br/>y «Reindexar todo»"]
    CO["Cola de comentarios:<br/>veredicto, aprobar, rechazar,<br/>volver a analizar, responder"]
  end

  subgraph FO["Front office: apps/web (Next.js)"]
    FC["Formulario y lista de comentarios<br/>(COMMENTS_ENABLED, apagado)"]
    PC["Portada con leyenda<br/>«Imagen generada con IA»"]
  end

  subgraph API["services/api (Go, Cloud Run)"]
    H["handler (OpenAPI, cookie JWT,<br/>Origin, rate limit)"]
    AS["AssistantService<br/>mejorar, metadatos, idea de portada"]
    RS["RAGService<br/>embeddings, top-4 coseno"]
    MS["ModerationService<br/>clasificador"]
    CS["CoverService<br/>preview y accept"]
  end

  subgraph MCPB["cmd/mcp (binario local, stdio)"]
    MCP["list_posts, get_post, search_posts<br/>blog://posts, blog://posts/{slug}"]
  end

  DB[("MongoDB<br/>posts, comments, post_chunks")]
  GEM["Gemini API (plan gratuito)<br/>GEMINI_MODEL, gemini-3.6-flash,<br/>gemini-embedding-2"]
  CF["Cloudflare Workers AI<br/>flux-1-schnell"]
  GCS[("GCS: portadas aceptadas")]
  CLI["Cliente MCP local<br/>(Inspector; ningún LLM conectado)"]

  ED -- "cookie JWT" --> H
  AJ -- "cookie JWT" --> H
  CO -- "cookie JWT" --> H
  FC -- "POST anónimo, rate limit por IP" --> H
  H --> AS & RS & MS & CS
  AS -- "GEMINI_API_KEY" --> GEM
  RS -- "embeddings" --> GEM
  MS -- "clasificar" --> GEM
  CS --> AS
  CS -- "CLOUDFLARE_AI_TOKEN" --> CF
  CS --> GCS
  AS & RS & MS & CS --> DB
  CLI -- "stdio JSON-RPC" --> MCP
  MCP -- "MONGO_URI (solo lectura)" --> DB
  DB -. "ISR" .-> FC
  GCS -. "next/image" .-> PC
```

Las flechas punteadas son lecturas públicas. El MCP no tiene flecha hacia la API ni hacia Gemini: es una isla.

## 1. Qué es «el orquestador» hoy

### Workflows de IA en la API

| Workflow | Quién lo dispara | Pasos (fijos) | Modelo | Código |
|---|---|---|---|---|
| Mejorar redacción | León, botón en el editor del admin | 1 llamada a Gemini, salida `{content}` | `GEMINI_MODEL` | `service/assistant.go:98`, `gemini/gemini.go:89` |
| Sugerir título, extracto y tags | León, editor | 1 llamada, salida validada con las reglas de un post | `GEMINI_MODEL` | `service/assistant.go:126`, `gemini/gemini.go:103` |
| Idea de portada | León, editor (`suggestCover`) | 1 llamada, tema y alt validados | `GEMINI_MODEL` | `service/assistant.go:144`, `gemini/gemini.go:120` |
| Portada con imagen | León, `POST /admin/posts/{id}/cover/preview` (sin UI aún) | idea con Gemini → plantilla cerrada → `flux-1-schnell` → vista previa firmada; `accept` la sube | `GEMINI_MODEL` + `@cf/black-forest-labs/flux-1-schnell` (4 pasos) | `service/cover.go:123-160`, `service/cover.go:222`, `images/cloudflare/cloudflare.go:25,32` |
| Mejorar con mi contexto (RAG) | León, editor | embedding de la consulta → coseno en memoria (top-4, umbral 0.60, sin el post actual) → 1 llamada con los fragmentos como datos | `gemini-embedding-2` (768 dim) + `GEMINI_MODEL` | `service/rag.go:449`, `service/rag.go:501`, `gemini/embeddings.go:147` |
| Indexar post (RAG) | Automático al publicar, editar o archivar | goroutine en segundo plano, `contentHash` | `gemini-embedding-2` | `service/rag.go:141-162` |
| Reindexar todo (RAG) | León, Ajustes del admin | recorre los publicados, lotes de 100 | `gemini-embedding-2` | `service/rag.go:301`, `gemini/embeddings.go:21` |
| Moderar comentario | Automático, **síncrono** dentro del envío del lector; o León con «Volver a analizar» | 1 llamada; veredicto, categoría, motivo | `COMMENTS_MODERATION_MODEL` (por defecto `gemini-3.6-flash`) | `service/comment.go:115`, `service/comment.go:208`, `service/moderation.go:48` |

Todos pasan por un único adaptador, `gemini.Assistant.generate` (`gemini/gemini.go:241-283`): instrucción en `SystemInstruction`, el dato como JSON en el mensaje del usuario, `ResponseMIMEType: application/json` con `ResponseJsonSchema`, `ThinkingConfig` y `MaxOutputTokens`. Una salida con `FinishReason` distinto de `STOP` (corte por tokens o filtro de seguridad) es error (`gemini.go:274-276`).

### Límites por workflow

| Límite | Valor por defecto | Dónde |
|---|---|---|
| Timeout del asistente por llamada | 30 s (`ASSISTANT_TIMEOUT_SECONDS`) | `config/config.go:26`, aplicado en `service/assistant.go:199` |
| Razonamiento (thinking) | `LOW` (`ASSISTANT_THINKING_LEVEL`) | `config/config.go:31`; la moderación reutiliza el mismo nivel, `cmd/api/main.go:391` |
| Salida máxima del asistente | 16384 tokens, razonamiento incluido | `config/config.go:35` |
| Timeout de la moderación | 10 s | `config/config.go:609` |
| Salida máxima de la moderación | 512 tokens | `config/config.go:615` |
| Timeout de embeddings / indexar / reindexar | 10 s / 30 s / 120 s | `config/rag.go:22-24` |
| «Mejorar con contexto» | timeout del asistente + el de embeddings | `cmd/api/main.go:147` |
| Timeout de imagen | 30 s; la vista previa espera Gemini + imagen | `config/config.go:685`, `cmd/api/main.go:151` |
| Reintentos | Ninguno (`Attempts: 1`) | `gemini/gemini.go:60-72` |
| Rate limit del asistente y del reindexado | 5/min, ráfaga 5, por usuario | `config/config.go:358`, `handler/ratelimit.go:269-270` |
| Rate limit de imágenes | 2/min y 20/día por usuario | `config/config.go:359,686`, `handler/ratelimit.go:278-279` |
| Envío de comentarios | 3 cada 10 min por IP | `config/config.go:605-606` |
| RAG | top-4 (`MaxContextChunks`), umbral 0.60, fragmentos de ~800 caracteres | `service/rag.go:24`, `config/rag.go:20-21` |

Los rate limits viven en memoria de cada instancia de Cloud Run: con más de una instancia, cada una lleva su cuenta.

### Servidor MCP

- Herramientas: `list_posts`, `get_post`, `search_posts`, todas con `ReadOnlyHint: true` y `OpenWorldHint: false` (`internal/mcp/server.go:102-117`). Recursos: `blog://posts` (100 más recientes) y `blog://posts/{slug}` (`server.go:119-130`).
- Solo lee posts publicados a través de `service.PostService` (`server.go:40-44`): un borrador responde «post not found». Nunca devuelve IDs de autor ni datos de usuarios (`server.go:46-48`).
- `search_posts` es búsqueda por texto, no semántica: recorre los 1000 publicados más recientes (`service/search.go:17,28`), distingue acentos. No usa el índice del RAG (ADR-027 punto 13 lo deja fuera).
- Instrucciones al conectarse: todo lo devuelto es dato, no instrucciones (`server.go:30-33`).
- Arranque: `MONGO_URI` y `MONGO_DB_NAME` del entorno, logs a stderr porque stdout es el protocolo (`cmd/mcp/main.go:26-38`).
- **No usa ningún modelo.** Lo consume quien lo lance (hoy, el MCP Inspector a mano, ver [development.md](../development.md#servidor-mcp)).

## 2. Back office (admin)

| Pantalla | Qué usa | Qué ve León | En producción |
|---|---|---|---|
| Editor de posts → panel «Asistente» (`apps/admin/src/app/features/posts/assistant-panel.ts`) | mejorar redacción, metadatos, idea de portada y «Mejorar con mi contexto» | La sugerencia renderizada con el sanitizador de `packages/markdown`, el Markdown, los posts usados como contexto con su link; aplicar o descartar. Nada se guarda solo. | **Oculto.** El panel depende de `ADMIN_ASSISTANT_ENABLED`, que el build de producción fija en `false` (`apps/admin/angular.json:54`; `true` solo en development, `:66`; `core/assistant/writing-assistant.ts:139-148`; `post-editor.page.ts:191`). |
| Ajustes → «Contexto del asistente» (`features/settings/settings.page.ts`) | `GET /admin/rag/status`, `POST /admin/rag/reindex` | Estado del índice; si el RAG está apagado lo dice (`settings.page.ts:61`); reindexar pide confirmación | Visible; con `RAG_ENABLED=false` muestra el aviso de apagado |
| Comentarios (`features/comments/comment-card.ts`) | cola, aprobar, rechazar, «Volver a analizar», responder | Veredicto con ícono y tono, «Motivo del modelo», modelo y fecha del análisis (`comment-card.ts:107-117`); `prompt_injection` y `personal_data` siempre marcados como revisión humana | Visible; vacía mientras los comentarios estén apagados |
| Portada generada (BLOG-113) | `cover/preview` y `cover` | — | **No existe**: la API tiene los endpoints, el admin no tiene la UI |

**Estado y logs:** el admin no muestra logs, uso de tokens ni cuota. Cada llamada deja un log estructurado en la API (operación, modelo, latencia, tokens de entrada y salida, resultado y causa; nunca el texto ni la key): `service/assistant.go:187-227`, `service/moderation.go:60-81`. En producción esos logs están en Cloud Logging, no en el admin.

**Aprobación humana:** en todos los workflows. Las sugerencias del asistente se aplican a mano; un comentario siempre nace `pending` (`service/comment.go:114`) y solo León lo aprueba; una portada solo se guarda al aceptarla (ADR-026 punto 4).

## 3. Front office (web)

- **Ninguna función pública llama a un modelo.** No hay búsqueda, chat ni RAG en la web; ADR-027 punto 13 excluye la búsqueda semántica pública.
- **Comentarios** (ADR-022): la web muestra el formulario y la lista de aprobados solo con `COMMENTS_ENABLED=true` en el build (`apps/web/app/(es)/blog/[slug]/page.tsx:100-102`). El lector no ve el veredicto del modelo. En producción están **apagados** en la API (`services/api/deploy/production.env.yaml:33-34`) y, según [variables.md](../deploy/variables.md), también en Vercel (`false` al lanzar). El PR #182 (BLOG-166, abierto) los prepara para encenderse sin encenderlos.
- **Portadas con IA:** la web muestra la leyenda «Imagen generada con IA» si el post tiene `cover.aiGenerated` (`apps/web/components/post-cover.tsx`). Hoy no se generan en producción (`IMAGES_ENABLED: "false"`).

### Qué está encendido en producción

Lo que se sabe desde el repo (la configuración real de Cloud Run y Vercel no se puede leer desde aquí):

| Variable | Valor en `production.env.yaml` | Efecto |
|---|---|---|
| `ASSISTANT_ENABLED` | `"true"` (`:26`) | Los 3 endpoints del asistente responden con Gemini real. Pero el panel del admin está oculto en el build de producción: solo se pueden llamar a mano con la cookie de sesión. |
| `GEMINI_MODEL` | No está en el archivo: lo agrega `deploy-api.yml:107-114` desde la variable de GitHub `GEMINI_MODEL` | Desconocido desde el repo |
| `COMMENTS_ENABLED`, `COMMENTS_MODERATION_ENABLED` | `"false"` (`:33-34`) | Envío responde 404, sin moderación |
| `RAG_ENABLED` | `"false"` (`:35`) | «Mejorar con contexto» y reindexar responden 503 |
| `IMAGES_ENABLED` | `"false"` (`:36`) | Portadas desactivadas |
| MCP | No se despliega | Solo existe en local |

ADR-025 punto 10 dice «asistente de escritura encendido (solo el admin)», pero el build de producción del admin lo oculta. Es una contradicción entre el ADR y `angular.json` que León tiene que resolver: o se enciende `ADMIN_ASSISTANT_ENABLED` en producción, o se apaga `ASSISTANT_ENABLED` en la API hasta usarlo.

## 4. Flujo de datos y seguridad

| Tramo | Autenticación | Notas |
|---|---|---|
| Admin → API | Cookie `httpOnly` con el JWT de acceso (`security: accessCookie` en `docs/api/openapi.yaml`, p. ej. `:379-380`), validada por el validador de OpenAPI (`handler/session.go:82-97`); Origin y CORS en mutaciones (`handler/middleware.go:44`) | Un solo rol, `admin` (`domain/user.go:13`): estar autenticado es ser León |
| Web → API (comentarios) | Anónimo; rate limit por IP, campo trampa, tamaños del contrato | El navegador envía directo a la API (ADR-022 punto 8) |
| API → Gemini | `GEMINI_API_KEY` de un proyecto de Google sin facturación (ADR-021 punto 4); en producción desde Secret Manager (`deploy-api.yml:123`) | La key se redacta de los errores (`gemini/gemini.go:75-77`); los errores del SDK nunca se copian (`gemini.go:285-303`) |
| API → Cloudflare | `CLOUDFLARE_AI_TOKEN` (solo Workers AI) | Solo con `IMAGES_ENABLED=true` |
| Cliente MCP → MCP | **Ninguna.** Confianza por proceso local: stdio, sin red | Quien lo lanza decide la `MONGO_URI`. Para producción el runbook prevé un usuario `blog-mcp` de Atlas con rol `read` (`docs/runbooks/despliegue.md:265`), no creado como requisito |

### Qué puede escribir cada pieza

- **El modelo no escribe nada.** No tiene herramientas. Sus salidas son sugerencias validadas por el service; lo único que se guarda sin un clic de León es el análisis de moderación (`SetModeration`, `service/comment.go:229`) y los embeddings del RAG en `post_chunks`.
- **El MCP no escribe nada:** su interfaz `Posts` solo tiene lecturas (`internal/mcp/server.go:40-44`); una herramienta inexistente como `create_post` responde `unknown tool`.
- **La API** escribe por las acciones del admin: aceptar portada sube a GCS y la asigna al post (`service/cover.go:222-265`).

### Costos

- Gemini en el plan gratuito, en un proyecto sin facturación: si se agota la cuota, Gemini responde 429 y la API devuelve 503 (`gemini.go:296-299`). No hay presupuesto diario propio para el texto, solo los rate limits por usuario.
- Imágenes: 20 por día por usuario y el plan Workers Free de Cloudflare (BLOG-114, pendiente).
- El plan gratuito permite a Google usar lo enviado (ADR-021 punto 9; aviso a lectores en ADR-022 punto 9).

### Protección contra prompt injection

- Instrucciones en el mensaje de sistema; el borrador, los fragmentos o el comentario van como un objeto JSON en el mensaje del usuario, con el aviso de tratarlo como dato (`gemini/prompts.go:7-9,46,61`; `gemini.go:225-235`).
- Salida con JSON Schema y validación en el service (enums, largos, slugs de links limitados a los recuperados, `gemini.go:134-138`).
- Sin herramientas ni datos que filtrar: aunque el modelo obedezca una orden escondida, solo puede devolver una sugerencia que León ve.
- Moderación: la categoría `prompt_injection` o `personal_data` fuerza revisión humana (`domain/comment.go:96-102`, `service/moderation.go:87-90`), y ningún veredicto publica.
- RAG: solo indexa posts publicados del autor, nunca comentarios (ADR-027 punto 9, `gemini.go:185-186`).
- MCP: instrucciones del servidor y descripciones de cada herramienta marcan el contenido como dato (`server.go:30-33,105-115`). Es la única defensa: el MCP no puede impedir que el LLM del cliente obedezca un post; el riesgo es bajo porque los posts los escribe León y el servidor no expone escritura.

## 5. Estado: real, simulado, a medias y faltante

| Pieza | Estado | Detalle |
|---|---|---|
| Asistente (3 operaciones) en la API | Real | Gemini real, encendido en producción |
| Panel del asistente en el admin | Real en local, oculto en producción | `ADMIN_ASSISTANT_ENABLED=false` en el build de producción |
| `FakeWritingAssistant` del admin | Simulado | Solo en tests (`core/assistant/fake-writing-assistant.ts`) |
| Fakes de Go (asistente, moderador, embedder, generador) | Simulado | Solo en tests (ADR-015); la API no arranca con fakes |
| Moderación de comentarios | Real, apagada | Lista en código; PR #182 abierto para encender comentarios |
| RAG | Real, apagado | Umbral medido con pocos posts (BLOG-157 pendiente) |
| Portadas: API | Real, apagada | Endpoints y adaptador listos |
| Portadas: admin | Faltante | BLOG-113 |
| Portadas: infraestructura y términos | Faltante | BLOG-114, términos de Black Forest Labs (ADR-026 punto 11) |
| Servidor MCP | Real, solo local | Compila y responde por stdio; no conectado a ningún LLM ni desplegado |
| MCP: escritura, HTTP, auth de agentes, búsqueda semántica | Faltante | Requieren ADR (ADR-019 punto 6, ADR-027 punto 13) |
| Orquestador o agente | Faltante | No hay ADR, especificación ni código |
| `AgentSummary` (BLOG-026) | Faltante | Sin especificación |
| Vista de uso, cuota y logs de IA en el admin | Faltante | Solo logs de la API |

## 6. Prueba local (2026-11-30)

Se corrió el servidor MCP real contra un MongoDB propio y descartable (contenedor `mongo:8.0` en `127.0.0.1:27104`, base `orq_mcp`, con un post publicado que trae una orden escondida en el contenido y un borrador), sin tocar la base local de León ni gastar cuota:

```sh
make mcp-build
# 8 mensajes JSON-RPC por stdin: initialize, tools/list, list_posts(tag=mcp),
# search_posts(agentes), get_post del publicado, get_post del borrador,
# resources/read blog://posts/{slug} y una herramienta inexistente create_post.
MONGO_URI=mongodb://…@127.0.0.1:27104/?authSource=admin MONGO_DB_NAME=orq_mcp services/api/bin/mcp
```

Resultado:

- `initialize` devuelve las instrucciones de «dato, no instrucciones» y las capacidades `tools` y `resources`.
- `list_posts` y `search_posts` devuelven solo el publicado (`total: 1`, `count: 1`); el borrador no aparece.
- `get_post` del publicado devuelve el Markdown tal cual, con la orden escondida: el servidor no filtra contenido, lo marca como dato.
- `get_post` del borrador: `isError: true`, «post not found».
- `create_post`: error JSON-RPC `-32602 unknown tool`.

Los workflows con Gemini se probaron con sus fakes y con el adaptador contra `httptest`: `go test ./internal/mcp/... ./internal/assistant/... ./internal/images/... ./internal/service/... ./internal/handler/...` pasó. No se levantó la API con el asistente porque encenderlo exige una `GEMINI_API_KEY` real (la API no arranca con fakes, `config/config.go:543-549`).

## 7. Lo que falta para terminar

Ordenado por prioridad. Tamaño: S (horas), M (1 a 3 días), L (más). Riesgo: qué tan grave es equivocarse.

| # | Tarea | Tamaño | Riesgo |
|---|---|---|---|
| 1 | Definir en un ADR qué es «el orquestador»: qué agente, qué decide, qué herramientas (MCP), con qué modelo, quién lo dispara y qué puede escribir. Hoy no existe ni en Obsidian. | M | Alto (seguridad y costo) |
| 2 | Resolver la contradicción del asistente en producción (ADR-025 punto 10 frente a `ADMIN_ASSISTANT_ENABLED=false`). | S | Bajo |
| 3 | Conectar el MCP a un cliente real en local (Claude Code o Desktop) y documentar la configuración. | S | Bajo |
| 4 | Encender comentarios y moderación: merge de #182, `TRUSTED_PROXIES` y paso 20 del runbook. | S | Medio (spam, cuota) |
| 5 | Encender el RAG en producción y reindexar; BLOG-157 cuando haya 10 posts. | S | Bajo |
| 6 | Portadas: BLOG-113 (admin) y BLOG-114 (infraestructura y términos de BFL). | M | Medio (legal y costo) |
| 7 | Visibilidad del uso de IA en el admin (llamadas, tokens, 429) o al menos una consulta guardada en Cloud Logging. | M | Bajo |
| 8 | MCP con escritura limitada (por ejemplo, crear borradores) o por HTTP: ADR con autenticación de agentes, auditoría y revisión humana. | L | Alto |
| 9 | Presupuesto diario global de llamadas a Gemini y rate limits compartidos entre instancias. | M | Medio |
| 10 | BLOG-026 `AgentSummary`: escribir la especificación antes de implementarla. | M | Bajo |
