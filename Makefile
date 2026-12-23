API_DIR := services/api
# Swagger UI para ver el contrato en local; fijada por tag y digest.
SWAGGER_UI_IMAGE := swaggerapi/swagger-ui:v5.33.3@sha256:b26661cd754a7efbb2e1aab419ffb5603320d8f35f0bd086d1d7506e23934d23

.PHONY: web-dev web-lint web-typecheck web-test web-build web-start web-runtime-check e2e e2e-clean admin-dev admin-lint admin-test admin-build admin-preview admin-csp-test api-run api-watch api-test api-test-integration api-moderation-samples api-rag-eval api-agent-trace api-agent-eval api-cover-sample api-migrate-covers api-migrate-inline-images prod-migrate-content reset-admin-password api-import-old-posts api-lint api-build mcp-build api-docker-build api-docs api-flows generate db-up db-down db-logs db-reset docs-architecture
.PHONY: web-dev web-lint web-typecheck web-test web-build web-start web-runtime-check e2e e2e-clean admin-dev admin-lint admin-test admin-build admin-preview admin-csp-test api-run api-watch api-test api-test-integration api-moderation-samples api-rag-eval api-agent-eval api-cover-sample api-migrate-covers api-migrate-inline-images prod-migrate-content reset-admin-password api-import-old-posts api-lint api-build mcp-build api-docker-build api-docs api-flows generate db-up db-down db-logs db-reset db-pull-posts docs-architecture

api-run:
	@test -f .env || { echo "Falta .env: copia .env.example a .env"; exit 1; }
	@set -a && . ./.env && set +a && cd $(API_DIR) && go run ./cmd/api

# Como api-run, pero recompila y reinicia la API al guardar un .go (Air).
api-watch:
	@test -f .env || { echo "Falta .env: copia .env.example a .env"; exit 1; }
	@set -a && . ./.env && set +a && cd $(API_DIR) && go tool air

# La segunda línea prueba el modelo con guion de los E2E, que solo compila
# con -tags e2e (BLOG-207).
api-test:
	cd $(API_DIR) && go test -race ./...
	cd $(API_DIR) && go test -race -tags e2e ./cmd/api/ ./internal/agent/...

api-test-integration: db-up
	@test -f .env || { echo "Falta .env: copia .env.example a .env"; exit 1; }
	@set -a && . ./.env && set +a && cd $(API_DIR) && MONGO_TEST_URI="$$MONGO_URI" go test -race -count=1 -p 1 ./internal/repository/... ./cmd/reset-admin-password/...

# Corre los comentarios de ejemplo (testdata/moderation_samples.json) contra
# Gemini real con gemini-3.6-flash (ADR-022, punto 11). Gasta cuota del plan
# gratuito: nunca en CI. Carga .env sin imprimirlo; uno cada 6 s y se detiene
# en el primer 429.
api-moderation-samples:
	@test -f .env || { echo "Falta .env: copia .env.example a .env y pon GEMINI_API_KEY"; exit 1; }
	@set -a && . ./.env && set +a && cd $(API_DIR) && MODERATION_LIVE_MODEL=gemini-3.6-flash go test -tags gemini_live -run TestModerationSamplesAgainstGemini -count=1 -v ./internal/assistant/gemini/

# Genera UNA portada real con FLUX.1 [schnell] (gasta cuota de Cloudflare) y
# describe formato, resolución, tamaño y metadatos de IA. Nunca en CI.
api-cover-sample:
	@test -f .env || { echo "Falta .env: copia .env.example a .env y pon CLOUDFLARE_ACCOUNT_ID y CLOUDFLARE_AI_TOKEN"; exit 1; }
	@set -a && . ./.env && set +a && cd $(API_DIR) && go run ./cmd/cover-sample -out "../../Claude outputs/portadas"

# Asigna la portada a los 2 posts migrados (docs/web/posts-migrados/), sin
# pisar una portada distinta. Sin valores por defecto: la URI llega en
# MIGRATE_MONGO_URI (nunca la de .env) y la base y la web como variables de
# make. DRY_RUN=1 solo informa. Nunca en CI.
api-migrate-covers:
	@test -n "$$MIGRATE_MONGO_URI" || { echo "Falta MIGRATE_MONGO_URI (no se toma de .env)"; exit 1; }
	@test -n "$(MIGRATE_DB)" || { echo "Falta MIGRATE_DB=<base>"; exit 1; }
	@test -n "$(SITE_URL)" || { echo "Falta SITE_URL=<url de la web>, por ejemplo http://localhost:3000"; exit 1; }
	cd $(API_DIR) && go run ./cmd/migrate-covers -db "$(MIGRATE_DB)" -site-url "$(SITE_URL)" $(if $(DRY_RUN),-dry-run,)

# Copia al bucket las imágenes en línea de los posts que apuntan a /img/... de
# la web (apps/web/public) y reescribe sus URLs a las del bucket (BLOG-181).
# La URI llega en MIGRATE_MONGO_URI (nunca la de .env); sube con la sesión de
# gcloud de quien lo corre. Simulacro salvo con DRY_RUN=0. Nunca en CI.
api-migrate-inline-images:
	@test -n "$$MIGRATE_MONGO_URI" || { echo "Falta MIGRATE_MONGO_URI (no se toma de .env)"; exit 1; }
	@test -n "$(MIGRATE_DB)" || { echo "Falta MIGRATE_DB=<base>"; exit 1; }
	@test -n "$(BUCKET)" || { echo "Falta BUCKET=<bucket de archivos>"; exit 1; }
	cd $(API_DIR) && go run ./cmd/migrate-inline-images -db "$(MIGRATE_DB)" -bucket "$(BUCKET)" \
		-dry-run=$(if $(filter 0,$(DRY_RUN)),false,true)
# Copia los posts de Mongo local a otra base y sus portadas de FILES_LOCAL_DIR
# al bucket, con las URLs reescritas (BLOG-159). El origen es MONGO_URI de
# .env; el destino, TARGET_MONGO_URI, nunca de .env, más TARGET_DB y
# TARGET_BUCKET. Simulacro salvo con DRY_RUN=0. SLUGS y STATUSES (por defecto
# published,draft) eligen los posts; TARGET_FILES_DIR copia a un directorio en
# lugar del bucket, solo para probar. Nunca en CI.
prod-migrate-content:
	@test -f .env || { echo "Falta .env: copia .env.example a .env"; exit 1; }
	@test -n "$$TARGET_MONGO_URI" || { echo "Falta TARGET_MONGO_URI (no se toma de .env)"; exit 1; }
	@test -n "$(TARGET_DB)" || { echo "Falta TARGET_DB=<base de destino>, por ejemplo personal_blog"; exit 1; }
	@test -n "$(TARGET_BUCKET)" || { echo "Falta TARGET_BUCKET=<bucket de archivos>"; exit 1; }
	@set -a && . ./.env && set +a && cd $(API_DIR) && go run ./cmd/migrate-content \
		-source-db "$$MONGO_DB_NAME" -target-db "$(TARGET_DB)" -bucket "$(TARGET_BUCKET)" \
		-files-dir "$$FILES_LOCAL_DIR" -source-base-url "$$FILES_LOCAL_BASE_URL" \
		-dry-run=$(if $(filter 0,$(DRY_RUN)),false,true) \
		$(if $(SLUGS),-slugs "$(SLUGS)") $(if $(STATUSES),-statuses "$(STATUSES)") \
		$(if $(TARGET_FILES_DIR),-target-files-dir "$(TARGET_FILES_DIR)")

# Restablece la contraseña de un admin cuando ya no se puede entrar al admin
# (ADR-032, BLOG-163). El email y la contraseña se escriben en la terminal sin
# eco; nunca por argumento ni variable de entorno. TARGET_MONGO_URI viene del
# entorno (no de .env) y TARGET_DB es la base. Simulacro salvo con DRY_RUN=0.
reset-admin-password:
	@test -n "$$TARGET_MONGO_URI" || { echo "Falta TARGET_MONGO_URI (no se toma de .env)"; exit 1; }
	@test -n "$(TARGET_DB)" || { echo "Falta TARGET_DB=<base de la API>, por ejemplo personal_blog"; exit 1; }
	@cd $(API_DIR) && go run ./cmd/reset-admin-password -db "$(TARGET_DB)" \
		-dry-run=$(if $(filter 0,$(DRY_RUN)),false,true)

# Importa los 2 posts de la web anterior (docs/web/posts-migrados/) al Mongo
# LOCAL de .env, con su portada en FILES_LOCAL_DIR (BLOG-076). El autor es
# INITIAL_ADMIN_EMAIL de .env, o AUTHOR_ID. Simulacro salvo con DRY_RUN=0.
# Rechaza una URI que no sea de esta máquina. Nunca en CI.
api-import-old-posts:
	@test -f .env || { echo "Falta .env: copia .env.example a .env"; exit 1; }
	@set -a && . ./.env && set +a && cd $(API_DIR) && go run ./cmd/import-old-posts \
		-db "$$MONGO_DB_NAME" -files-dir "$$FILES_LOCAL_DIR" -base-url "$$FILES_LOCAL_BASE_URL" \
		$(if $(AUTHOR_ID),-author-id "$(AUTHOR_ID)",-author-email "$$INITIAL_ADMIN_EMAIL") \
		-dry-run=$(if $(filter 0,$(DRY_RUN)),false,true)

# Mide recall@4 del RAG (ADR-027, punto 12) con embeddings reales sobre el set
# de testdata/rag_eval.json. Gasta cuota del plan gratuito: nunca en CI. Carga
# .env sin imprimirlo; RAG_EVAL_MODEL y RAG_MIN_SCORE cambian modelo y umbral.
api-rag-eval:
	@test -f .env || { echo "Falta .env: copia .env.example a .env y pon GEMINI_API_KEY"; exit 1; }
	@set -a && . ./.env && set +a && cd $(API_DIR) && go test -tags gemini_live -run TestRAGEvalAgainstGemini -count=1 -v ./internal/assistant/gemini/

# Corre UNA ejecución del agente editorial (ADR-035) contra Gemini real e
# imprime la traza paso a paso. Gasta como mucho 3 peticiones (tope en el
# transporte, reintentos incluidos): nunca en CI. Carga .env sin imprimirlo;
# AGENT_LIVE_MODEL cambia el modelo (por defecto GEMINI_MODEL).
api-agent-trace:
	@test -f .env || { echo "Falta .env: copia .env.example a .env y pon GEMINI_API_KEY"; exit 1; }
	@set -a && . ./.env && set +a && cd $(API_DIR) && go test -tags gemini_live -run TestAgentTraceAgainstGemini -count=1 -v ./internal/agent/

# Corre el set de evaluación del agente editorial (BLOG-199) contra Gemini
# real: cada caso con el agente y con el workflow fijo, e imprime la tabla de
# resumen. Gasta cuota: nunca en CI. Sin CONFIRM solo dice cuántas peticiones
# gastaría como máximo (tope en el transporte, reintentos incluidos) y no
# llama a Gemini. Carga .env sin imprimirlo. AGENT_EVAL_MODEL,
# AGENT_EVAL_CASES y AGENT_EVAL_SPACING_SECONDS la ajustan.
api-agent-eval:
	@test -f .env || { echo "Falta .env: copia .env.example a .env y pon GEMINI_API_KEY"; exit 1; }
	@set -a && . ./.env && set +a && cd $(API_DIR) && AGENT_EVAL_CONFIRM="$(CONFIRM)" go test -tags gemini_live -run TestAgentEvalAgainstGemini -count=1 -timeout 60m -v ./internal/agent/

api-lint:
	cd $(API_DIR) && golangci-lint run ./...

api-build:
	cd $(API_DIR) && go build -o bin/api ./cmd/api

# Servidor MCP de solo lectura (ADR-019), en services/api/bin/mcp.
mcp-build:
	cd $(API_DIR) && go build -o bin/mcp ./cmd/mcp

api-docker-build:
	docker build -t personal-blog-api $(API_DIR)

api-docs:
	@echo "Contrato en http://localhost:8081 (Ctrl+C para salir)"
	docker run --rm -p 127.0.0.1:8081:8080 -v "$(CURDIR)/docs/api:/spec:ro" -e SWAGGER_JSON=/spec/openapi.yaml $(SWAGGER_UI_IMAGE)

# Corre los flujos de Bruno contra la API local, con el administrador de .env.
# Pasa los flags de IA de .env: los pasos «desactivado» se saltan con el suyo
# encendido, para no fallar ni gastar cuota (BLOG-253).
api-flows:
	@test -f .env || { echo "Falta .env: copia .env.example a .env"; exit 1; }
	@set -a && . ./.env && set +a && \
		test -n "$$INITIAL_ADMIN_EMAIL" && test -n "$$INITIAL_ADMIN_PASSWORD" || { echo "Faltan INITIAL_ADMIN_EMAIL e INITIAL_ADMIN_PASSWORD en .env"; exit 1; }; \
		cd docs/api/bruno && "$(CURDIR)/node_modules/.bin/bru" run flows -r --env local \
		--env-var "adminEmail=$$INITIAL_ADMIN_EMAIL" --env-var "adminPassword=$$INITIAL_ADMIN_PASSWORD" \
		--env-var "assistantEnabled=$${ASSISTANT_ENABLED:-false}" --env-var "ragEnabled=$${RAG_ENABLED:-false}" \
		--env-var "agentEnabled=$${AGENT_ENABLED:-false}" --env-var "imagesEnabled=$${IMAGES_ENABLED:-false}"

# Web pública (ADR-017) contra la API local; con WEB_API_BASE_URL=<origen> usa
# otra. web-build y web-start reproducen el ISR de producción en local.
web-dev:
	$(if $(WEB_API_BASE_URL),API_BASE_URL=$(WEB_API_BASE_URL)) pnpm --filter @personal-blog/web dev

web-lint:
	pnpm --filter @personal-blog/web lint

web-typecheck:
	pnpm --filter @personal-blog/web typecheck

web-test:
	pnpm --filter @personal-blog/web test

web-build:
	API_BASE_URL=$(or $(WEB_API_BASE_URL),http://localhost:8080) pnpm --filter @personal-blog/web build

web-start:
	API_BASE_URL=$(or $(WEB_API_BASE_URL),http://localhost:8080) pnpm --filter @personal-blog/web start

# Sobre el build de web-build: renderiza un post con el runtime de Vercel
# (require de ESM desactivado) contra una API falsa. Lo corre el CI.
web-runtime-check:
	pnpm --filter @personal-blog/web check:runtime

# Con ADMIN_API_BASE_URL=<origen> apunta el admin a otra API; sin ella usa el
# define de development en angular.json.
admin-dev:
	pnpm --filter @personal-blog/admin start $(if $(ADMIN_API_BASE_URL),--define "ADMIN_API_BASE_URL='$(ADMIN_API_BASE_URL)'")

admin-lint:
	pnpm --filter @personal-blog/admin lint

admin-test:
	pnpm --filter @personal-blog/admin test

admin-build:
	pnpm --filter @personal-blog/admin build

# Hace el build de producción y lo sirve con las cabeceras de apps/admin/vercel.json.
# Siempre reconstruye: un dist/ viejo puede no traer el <meta> de autoCsp.
admin-preview: admin-build
	cd apps/admin && node scripts/serve-dist.mjs

# Hace el build de producción y prueba su CSP en Chrome o Chromium headless.
admin-csp-test: admin-build
	cd apps/admin && node scripts/check-csp-browser.mjs

# E2E con Playwright contra el stack local: base temporal, API y admin en
# puertos libres, y un admin de prueba con credenciales generadas por la
# corrida. Limpia todo al terminar. E2E_ARGS va a playwright test.
e2e: db-up
	@test -f .env || { echo "Falta .env: copia .env.example a .env"; exit 1; }
	pnpm --filter @personal-blog/e2e exec playwright install chromium
	@set -a && . ./.env && set +a && cd e2e && node scripts/run.mjs $(E2E_ARGS)

# Borra las bases e2e_* que haya dejado una corrida interrumpida a la fuerza.
e2e-clean:
	docker compose exec -T mongo sh -c 'mongosh -u "$$MONGO_INITDB_ROOT_USERNAME" -p "$$MONGO_INITDB_ROOT_PASSWORD" --authenticationDatabase admin --quiet --eval "db.adminCommand({listDatabases: 1}).databases.map((d) => d.name).filter((n) => /^e2e_[0-9a-f]{12}$$/.test(n)).forEach((n) => { db.getSiblingDB(n).dropDatabase(); print(\"borrada \" + n) })"'

generate:
	cd $(API_DIR) && go tool oapi-codegen -config oapi-codegen.yaml ../../docs/api/openapi.yaml
	pnpm --filter @personal-blog/api-types generate
	./scripts/generate-bruno.sh

db-up:
	docker compose up -d --wait

db-down:
	docker compose down

db-logs:
	docker compose logs -f mongo

db-reset:
	@printf "Esto borra los datos de MongoDB local. Escribe 'borrar' para continuar: "; \
	read answer; \
	[ "$$answer" = "borrar" ] || { echo "Cancelado."; exit 1; }
	docker compose down -v

# Copia la colección posts de Atlas al Mongo LOCAL de .env (BLOG-203). En Atlas
# solo lee; la URI sale de Secret Manager con el gcloud de quien lo corre y no
# se imprime. Reemplaza los posts locales con el mismo _id; no toca usuarios,
# sesiones ni comentarios. SOURCE_DB es la base de Atlas (por defecto, la de
# .env). Con SOURCE_MONGO_URI ya en el entorno no llama a gcloud: solo para
# probar contra otro Mongo local. Simulacro salvo con DRY_RUN=0. Nunca en CI.
db-pull-posts:
	@test -f .env || { echo "Falta .env: copia .env.example a .env"; exit 1; }
	@set -a && . ./.env && set +a && \
		if [ -z "$$SOURCE_MONGO_URI" ]; then \
			SOURCE_MONGO_URI="$$(gcloud secrets versions access latest --secret=mongo-uri)" || { echo "No se pudo leer el secreto mongo-uri con gcloud"; exit 1; }; \
		fi && export SOURCE_MONGO_URI && cd $(API_DIR) && go run ./cmd/pull-posts \
		-source-db "$(if $(SOURCE_DB),$(SOURCE_DB),$$MONGO_DB_NAME)" -target-db "$$MONGO_DB_NAME" \
		-dry-run=$(if $(filter 0,$(DRY_RUN)),false,true)

# Diagrama de arquitectura con archify (.claude/skills/archify, sin dependencias
# npm). Valida el JSON y regenera el HTML. Sin consulta de actualizaciones.
ARCHIFY := ARCHIFY_UPDATE_CHECK_DISABLED=1 node .claude/skills/archify/bin/archify.mjs
docs-architecture:
	$(ARCHIFY) validate architecture docs/architecture.architecture.json --repo-root . --quality showcase
	$(ARCHIFY) deliver architecture docs/architecture.architecture.json docs/architecture-diagram.html --repo-root . --quality showcase
	$(ARCHIFY) check docs/architecture-diagram.html --require-provenance
