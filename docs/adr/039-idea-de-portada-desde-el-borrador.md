# ADR-039: Idea de portada desde el borrador
* Estado: Propuesto
* Fecha: 2026-12-10
* Autor: León Nieves Huitzitzili Domingo (borrador de Claude para su revisión)
* Reemplaza: ADR-035, punto 5, solo la entrada de `propose_cover_idea`; ADR-026, punto 1, solo de dónde sale el tema cuando León elige la idea del agente (issue #240)

## Contexto
ADR-035, punto 5, define `propose_cover_idea` como la reutilización de la idea de portada de ADR-026 (tema y texto alternativo validados). La herramienta recibe un `slug` y lee el post con `GetPublished`. Eso tiene tres efectos:

* **Borrador no publicado:** en producción la llamada falla con «post not found», y es el caso más común, porque León revisa antes de publicar.
* **Post publicado en edición:** la idea sale de la versión guardada, no de lo que hay en el formulario.
* **Eval:** no lo ve, porque registra el borrador de cada caso como publicado (`evalPosts`) para que la herramienta lo encuentre. Así se parece menos a producción.

`review_style_seo` ya resolvió lo mismo: acepta un post publicado (`slug`) o un borrador (`title` y `content`), nunca los dos (BLOG-218).

Aparte, el issue #240 (BLOG-208) pide que el tema de la idea del agente guíe la imagen. Hoy `generateCoverPreview` le pide a Gemini una idea nueva del post **guardado** y la usa (ADR-026, punto 1). La idea del agente solo se muestra como referencia, con un botón para usar su texto alternativo. Para que su tema guíe la imagen, el tema tiene que llegar a la generación, y ADR-026, punto 7, exige que la imagen salga solo de posts del autor y que el tema propuesto por Gemini se valide antes de usarse.

## Alternativas consideradas
### Entrada de `propose_cover_idea`
* **Solo borrador.** Rompe a los clientes MCP que la usan con un slug (`cmd/mcp`). Descartada.
* **`slug` o borrador, como `review_style_seo` (seleccionada).** Un solo patrón para las dos herramientas, que ya funcionó con el agente.
* **Aceptar los dos y preferir el borrador.** Es ambiguo para otros clientes: no queda claro qué se usó. Descartada por lo mismo que en BLOG-218.

### Cómo llega el tema del agente a la generación (#240)
* **El cliente envía el tema en `generateCoverPreview`.** Es la más simple, pero convierte la generación en una entrada de texto libre del cliente: el tema ya no saldría necesariamente del texto del autor, y eso choca con ADR-026, punto 7. Descartada.
* **El cliente envía la referencia a la sugerencia del agente (seleccionada).** `generateCoverPreview` recibe opcionalmente el id de una ejecución del agente y el índice de su sugerencia `cover_idea`. La API lee el tema de `agent_runs`, donde lo guardó el orquestador después de validarlo, y no del cliente. El tema sigue saliendo de Gemini a partir del texto del autor, y la API lo vuelve a validar.
* **Dejar #240 fuera.** No resuelve lo que pide el issue. Descartada.

## Decisión
1. **Entrada.** `propose_cover_idea` acepta **o** un post publicado (`slug` solo) **o** un borrador (`title` y `content`, sin `slug`), nunca los dos, con el mismo patrón y los mismos mensajes de error que `review_style_seo`. Con borrador:
   * El título tiene como mucho 200 caracteres y el contenido 50 000, el tope del asistente (ADR-021).
   * La idea sale del texto recibido, sin leer nada de la base.
   * La salida no cambia: tema y texto alternativo validados como en ADR-026, punto 7, y sin URL (BLOG-199). La herramienta sigue siendo de solo lectura y no genera ninguna imagen.
2. **Agente.** El agente pide la idea con el **borrador** (título y contenido), no con el slug. Sigue limitado a una llamada por ejecución (BLOG-214), y sus tokens cuentan en el presupuesto (BLOG-210). El prompt lo dice en la regla de la idea de portada (BLOG-219), que se ajusta en la implementación.
3. **El tema del agente guía la imagen (#240).** `generateCoverPreview` acepta, opcional, `agentRunId` y `suggestionIndex`:
   * **Validación previa:** la API carga la ejecución, que tiene que ser del mismo post y no haber vencido (30 días, ADR-035, punto 8). La sugerencia de ese índice tiene que ser una `cover_idea` válida. Con cualquier otra cosa, la respuesta es `404` o `400`, sin llamar a Gemini ni a Cloudflare.
   * **Validación del tema:** la API vuelve a validar el tema con las reglas de ADR-026, punto 7, y sin URL, y lo usa en la plantilla cerrada **en lugar de pedirle a Gemini una idea nueva**. Así ahorra una llamada.
   * **Sin referencia:** todo sigue como en ADR-026, punto 1.
   * **El tema nunca viaja desde el cliente:** solo viaja la referencia.
   * **Sin cambios:** la revisión humana (vista previa, aceptar o descartar), los límites (punto 8) y la leyenda «Imagen generada con IA».
4. **Eval.** El eval del agente ya no registra el borrador de cada caso como publicado: el corpus son solo los posts publicados, como en producción. Los dos lados piden la idea con el borrador (título y contenido).

## Consecuencias
* **Positivas:**
  * La idea de portada funciona con borradores sin publicar y refleja lo que León está editando.
  * El eval se parece a producción.
  * La imagen puede seguir la idea que León eligió del agente, sin abrir una entrada de texto libre a la generación.
  * Con la referencia, la generación gasta una llamada menos a Gemini.
* **Negativas:**
  * `generateCoverPreview` cambia de contrato (dos campos opcionales) y queda acoplado a `agent_runs`: una referencia a una ejecución vencida o borrada ya no sirve.
  * Con borrador, `propose_cover_idea` en `cmd/mcp` envía a Gemini el texto que mande el cliente MCP local. Es el mismo canal del asistente (ADR-021), del lado de León, y la salida sigue siendo solo texto.
* **Al aceptarse este ADR**, la línea Estado de ADR-035 indica que su punto 5 queda modificado por ADR-039 en la entrada de `propose_cover_idea`, y la de ADR-026 que su punto 1 queda modificado por ADR-039 cuando la vista previa usa la idea del agente.
* **Implementación, en PRs aparte:**
  * La herramienta, el agente y el eval (BLOG-221).
  * `generateCoverPreview` con la referencia y el admin (BLOG-208, issue #240). Empieza por `docs/api/openapi.yaml` y cumple ADR-010.
