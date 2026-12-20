# CLAUDE.md

CMS y blog técnico sobre orquestación de agentes de IA para `huitzi.xyz`. León está aprendiendo Go con este proyecto.

El repo es la fuente de verdad del código, las decisiones y el backlog (`docs/roadmap.md`). Obsidian lo es de la especificación. Las decisiones están en `docs/adr/`: este archivo remite a ellas y no las sustituye.

## Proyecto y estructura

Ver [ADR-001](docs/adr/001-stack-y-monorepo.md).

- `apps/web`: Next.js, desplegado en Vercel.
- `apps/admin`: Angular + Spartan UI + Tailwind.
- `services/api`: Go + Gin.
- `docs/`: documentación técnica, ADRs y contratos de API.

## Comandos

No inventes comandos. Cuando exista uno real, sustituye su TODO.

- Instalar dependencias: `pnpm install`
- Levantar entorno local: `cp .env.example .env` y `make db-up`
- Parar MongoDB local: `make db-down` (conserva los datos)
- Ver logs de MongoDB local: `make db-logs`
- Borrar los datos de MongoDB local: `make db-reset` (pide confirmación)
- Copiar los posts de Atlas al Mongo local: `make db-pull-posts` (solo lee Atlas; simulacro salvo con `DRY_RUN=0`)
- Levantar la API: `make api-run`
- Levantar la API con recarga al guardar: `make api-watch`
- Tests de Go: `make api-test`
- Tests de integración de Go: `make api-test-integration` (levanta MongoDB con docker compose)
- Correr los comentarios de ejemplo de la moderación contra Gemini real: `make api-moderation-samples` (gasta cuota; nunca en CI)
- Generar una portada real y ver su formato y metadatos: `make api-cover-sample` (gasta cuota de Cloudflare; nunca en CI)
- Copiar los posts locales y sus portadas a producción: `make prod-migrate-content` (lo corre León; simulacro salvo con `DRY_RUN=0`)
- Pasar las imágenes en línea de los posts (`/img/...`) al bucket: `make api-migrate-inline-images` (lo corre León; simulacro salvo con `DRY_RUN=0`)
- Importar los 2 posts de la web anterior al Mongo local: `make api-import-old-posts` (simulacro salvo con `DRY_RUN=0`)
- Medir recall@4 del RAG con embeddings reales: `make api-rag-eval` (gasta cuota; nunca en CI)
- Correr una ejecución del agente editorial contra Gemini real e imprimir la traza: `make api-agent-trace` (gasta cuota, hasta 3 peticiones; nunca en CI)
- Evaluar el agente editorial contra el workflow fijo con Gemini real: `make api-agent-eval` (gasta cuota, hasta 102 peticiones con `CONFIRM=102`; León lo corre por partes con `AGENT_EVAL_CASES`; sin `CONFIRM` no llama a Gemini; nunca en CI)
- Tests del admin: `make admin-test`
- E2E: `make e2e` (base temporal, API y admin propios; limpia al terminar)
- Borrar bases de E2E que quedaron de una corrida interrumpida: `make e2e-clean`
- Lint y análisis de Go: `make api-lint`
- Lint y análisis de front: `make admin-lint` y `make web-lint`
- Build de la API: `make api-build`
- Build del servidor MCP (stdio, solo lectura): `make mcp-build`
- Build de la imagen Docker de la API: `make api-docker-build`
- Generar código del contrato y la colección de Bruno: `make generate`
- Regenerar el diagrama de arquitectura: `make docs-architecture`
- Ver el contrato en el navegador: `make api-docs`
- Correr los flujos de Bruno contra la API local: `make api-flows`
- Levantar el admin: `make admin-dev`
- Levantar la web: `make web-dev` (puerto 3000)
- Build de la web y servirlo con ISR: `make web-build` y `make web-start`
- Render de un post con el runtime de Vercel, sobre ese build: `make web-runtime-check`
- Lint y tipos de web: `make web-lint` y `make web-typecheck`
- Tests de web: `make web-test`
- Build del admin: `make admin-build`
- Build del admin servido con las cabeceras de Vercel: `make admin-preview`
- Probar la CSP del admin en un navegador headless: `make admin-csp-test`

## Flujo

- Una rama por PR, creada desde `main`.
- PRs apilados (la base de uno es la rama de otro): antes de que León mergee el de abajo, cambia la base del de arriba a `main` con `gh pr edit N --base main`. El merge borra la rama base, y GitHub cierra el PR de arriba sin dejar reabrirlo.
- PRs chicos.
- Conventional Commits con scope: `api`, `web`, `admin` o `docs`.
- Responde a León en español; los mensajes de commit siguen en inglés con Conventional Commits.
- Nunca hagas push a `main`.
- Si un PR agrega o cambia un comando, actualiza `docs/development.md` en el mismo PR.
- Si un PR cambia algo que README.md describe (estructura, estado, cómo empezar), actualízalo en el mismo PR.
- Si un PR cambia la arquitectura (un componente, un adaptador o una dependencia entre partes), actualiza `docs/architecture.architecture.json` y corre `make docs-architecture` en el mismo PR.
- Merge solo con `ci` en verde sobre el último commit del PR (el head). Los PR [BAJO] los mergea Claude; los demás, León.
- Los PR [ALTO] nunca se mergean sin el OK explícito de León para ese PR. «Avísame cuando esté en verde» o pedir un rebase no es ese OK: deja el PR en verde, avisa y detente. Si dudas, pregunta. León mergea:

  ```sh
  gh pr checks --watch && gh pr merge --squash --delete-branch
  ```

## Go / hexagonal

Ver [ADR-002](docs/adr/002-arquitectura-backend-y-autenticacion.md) y [ADR-006](docs/adr/006-correcciones-a-adr-002-y-003.md).

- Las dependencias apuntan hacia adentro: `handler → service → domain ← repository`.
- `domain` no importa gin ni mongo, ni usa tags de transporte de `encoding/json`.
- Los DTOs HTTP viven en `handler`.
- Envuelve los errores con `%w`.
- Sin `panic` en el servidor.
- `context.Context` es el primer parámetro en toda función con I/O.
- `gofmt`, `go vet`, `golangci-lint` y `govulncheck` deben quedar en verde.
- Driver de Mongo: `go.mongodb.org/mongo-driver/v2`.
- Los índices de Mongo se crean de forma idempotente.
- MVP sin transacciones multi-documento: Mongo local es standalone y Atlas es replica set. Si se necesitan, se cambia a replica set de un nodo con un ADR.

## Contrato de API

Ver [ADR-007](docs/adr/007-contrato-api-spec-first-oapi-codegen.md).

- Usa la skill `contrato-api`.
- Todo cambio de la API empieza en `docs/api/openapi.yaml`.
- El código en `handler/gen/` nunca se edita a mano.
- `domain` no importa `gen`.
- Los mensajes de error de la API van en inglés; la traducción es responsabilidad de los frontends.

## Seguridad

Ver [ADR-010](docs/adr/010-linea-base-de-seguridad-de-la-api.md) y [ADR-011](docs/adr/011-ajustes-a-la-linea-base-de-seguridad.md).

- Todo endpoint nuevo cumple ADR-010; la descripción del PR incluye cómo.

## Testing

Ver [ADR-003](docs/adr/003-estrategia-global-de-testing.md), [ADR-006](docs/adr/006-correcciones-a-adr-002-y-003.md) y [ADR-015](docs/adr/015-dobles-de-prueba-fakes-por-defecto.md).

- Go: `testify` + fakes escritos a mano (ADR-015).
- Front: Vitest + Testing Library.
- Flujo crítico: Playwright.
- Todo endpoint nuevo lleva test.

## Dependencias

- Toda dependencia nueva, de Go o npm, se justifica en el PR.
- Si no está en un ADR, pregunta antes de añadirla.
- Los PR de Dependabot con un major son [ALTO]: no se mergean sin la revisión de León.

## ADRs

- Ruta: `docs/adr/NNN-titulo.md`.
- Secciones: Contexto, Alternativas consideradas, Decisión y Consecuencias.
- ADR para decisiones difíciles de revertir, que afectan a varias partes del sistema o con implicaciones de seguridad. Los detalles de implementación que se revierten fácilmente se documentan en el PR y en docs/. Si dudas, pregunta.
- Los ADRs aprobados en main son inmutables. Solo se edita la línea Estado. Las correcciones van en un ADR nuevo que indica a cuál reemplaza, y el anterior se marca como reemplazado.
- Ante una contradicción con un ADR aceptado, detente y pregunta a León antes de seguir. Vale también si aparece al implementar o probar (por ejemplo, el proveedor rechaza lo que el ADR decide): no elijas una alternativa ni la entregues en un PR. Los agentes que lances siguen la misma regla y te la reportan sin resolverla.

## Backlog

Ubicación: [docs/roadmap.md](docs/roadmap.md).

- Cada PR referencia el ID de la tarea.
- Cada PR marca las tareas que completa, con el link a sí mismo. La marca llega a main solo con el merge.
- Al empezar cada tarea, marca en su rama las tareas cuyo PR ya está mergeado en main, con el link del PR.

## Obsidian

- Consulta la especificación antes de implementar.
- Si Obsidian contradice un ADR mergeado, gana el ADR y avisa a León.

## Límites

- No toques GCP, Vercel, Atlas, DNS, secretos ni producción.
- Nada de credenciales en el código.
- No cargues `.env`, ni en una subshell. Si el E2E u otro comando necesita sus variables, pide a León que lo corra.
- Nunca mates procesos por patrón (`pkill -f`, `killall`). Detén solo los procesos que tú iniciaste, por el PID que guardaste al arrancarlos.

## Modo aprendizaje Go

En la descripción del PR, explica el porqué de los patrones de Go no obvios. Explícalo ahí, no en comentarios del código.
