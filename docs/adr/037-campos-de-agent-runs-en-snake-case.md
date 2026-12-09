# ADR-037: Campos de `agent_runs` en snake_case
* Estado: Propuesto
* Fecha: 2026-12-09
* Autor: León Nieves Huitzitzili Domingo (borrador de Claude para su revisión)
* Reemplaza: ADR-035, punto 8, solo el nombre del campo del índice TTL (`expiresAt` → `expires_at`)

## Contexto
ADR-035, punto 8, nombra `expiresAt` el campo del índice TTL de `agent_runs`. BLOG-195 (#231) siguió ese nombre y guardó todos los campos de la colección en camelCase (`postId`, `startedAt`, `budget.maxTurns`…). Las demás colecciones (`posts`, `comments`, `users`, `refresh_tokens`, `cv_versions`, `post_chunks`) usan snake_case (`post_id`, `created_at`, `expires_at`). Que `agent_runs` sea la única distinta obliga a recordar la excepción en cada consulta a mano y en cada índice.

## Alternativas consideradas
* **Dejar `agent_runs` en camelCase.** Coincide con el texto de ADR-035, pero deja una colección con otra convención. Descartada.
* **snake_case en `agent_runs`.** Es la convención del resto. Producción no tiene ninguna ejecución (`AGENT_ENABLED` sigue apagado), así que no hace falta migrar datos.

## Decisión
`agent_runs` sigue la convención snake_case del resto de colecciones: todos sus campos, también los anidados (`budget`, `usage`, `steps`, `suggestions`), y sus índices (`post_id` + `started_at`, `user_id` + `started_at` y el TTL sobre `expires_at`). Corrige solo el nombre del campo del punto 8 de ADR-035. No cambia ninguna otra decisión: la retención sigue siendo de 30 días y el resto del punto 8 queda igual. La API sigue devolviendo camelCase, porque eso es el contrato HTTP (ADR-007) y no el almacenamiento.

## Consecuencias
* Las ejecuciones que ya existan en un Mongo local, en camelCase, no se leen bien con el código nuevo: se borra la colección local (`docs/development.md`). En producción no hay ninguna.
* Al aceptarse este ADR, la línea Estado de ADR-035 indica que su punto 8 queda modificado por ADR-037 en el nombre del campo.
