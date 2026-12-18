# ADR-038: Búsqueda por términos en `find_related_posts`
* Estado: Propuesto
* Fecha: 2026-12-10
* Autor: León Nieves Huitzitzili Domingo (borrador de Claude para su revisión)
* Reemplaza: ADR-035, punto 5, solo cómo busca `find_related_posts` cuando el RAG está apagado

## Contexto
ADR-035, punto 5, dice que `find_related_posts`, con el RAG apagado, «usa la búsqueda por texto de `search_posts`». Esa búsqueda devuelve los posts publicados que contienen la consulta **entera y tal cual** en el título, el extracto, el contenido o las etiquetas, sin distinguir mayúsculas. El contrato MCP lo describe así en el campo `mode`: «text: the post contains the exact query».

Para `search_posts` es lo correcto: quien busca escribe lo que quiere encontrar. Para `find_related_posts` no sirve. El agente editorial (y cualquier cliente) le pasa una descripción del borrador, de varias palabras. En el eval real (BLOG-199, BLOG-216), la consulta larga del agente devolvió 0 posts. Con «mcp» devolvía 1. Sin posts relacionados no hay enlaces internos, que son la sugerencia principal de un post bueno.

El RAG (ADR-027) no tiene este problema, pero está apagado por defecto (`RAG_ENABLED=false`) y gasta cuota de embeddings. La búsqueda por texto es el modo con que el agente corre hoy.

## Alternativas consideradas
* **Cambiar también `search_posts` a términos.** Cumple la letra de ADR-035, pero cambia lo que `search_posts` promete a cualquier cliente MCP (una coincidencia exacta), sin que nadie lo haya pedido. Descartada.
* **Pedirle al modelo consultas cortas en el prompt.** No arregla la herramienta para otros clientes, depende de que el modelo obedezca, y gasta el único ajuste de prompt de esta ronda del eval. Descartada.
* **Índice de texto de MongoDB (`$text`).** ADR-010 lo permite, pero agrega un índice y diferencias entre Mongo local y Atlas para un blog de decenas de posts. La búsqueda de hoy ya recorre los publicados en memoria. Descartada por ahora.
* **Búsqueda por términos propia de `find_related_posts` (seleccionada).** Es sencilla, determinista, no gasta cuota y deja `search_posts` como está.

## Decisión
1. **Con el RAG apagado (o como respaldo del RAG), `find_related_posts` busca por términos**, no por la consulta entera. `search_posts` sigue con la coincidencia exacta.
2. **Términos.** La consulta se pasa a minúsculas y se parte en palabras (letras y dígitos). Se quitan las palabras vacías de una lista cerrada en español y en inglés (artículos, preposiciones, conjunciones y similares) y las de menos de 3 caracteres. Los términos repetidos cuentan una vez. Se usan como mucho los primeros 10. Si no queda ninguno, se busca la consulta entera, como hoy.
3. **Coincidencia y orden.** Un post coincide con un término si el término aparece en su título, extracto, contenido o etiquetas, sin distinguir mayúsculas, como en `search_posts`. Los posts se ordenan por cuántos términos distintos coinciden, de más a menos; en un empate, el publicado más recientemente va primero. Un post sin ningún término no se devuelve. Se siguen respetando `limit` y `excludeSlug`, y el tope de posts que se recorren.
4. **Contrato MCP.** La forma de la entrada y de la salida no cambia. Cambia la descripción de `mode`: «text: posts that contain the query's terms, those matching more terms first». El `score` del modo texto pasa a ser la fracción de términos que coinciden (de 0 a 1, y 1 si coinciden todos), en lugar de 1 siempre, y la descripción de `score` lo dice. Con `embeddings` no cambia nada.
5. **Sin dependencias nuevas** y sin consultas de MongoDB construidas con texto del usuario (ADR-010, punto 1): la búsqueda sigue en memoria sobre los publicados.

## Consecuencias
* **Positivas:**
  * El agente encuentra posts relacionados con una consulta descriptiva, sin RAG.
  * `search_posts` no cambia.
  * El `score` del modo texto ahora ordena.
* **Negativas:**
  * La coincidencia es por subcadena. Un término corto puede coincidir dentro de otra palabra (por ejemplo, «red» en «redacción»), y un post largo coincide con más términos que uno corto. Se acepta para el volumen del blog. El orden, la revisión de León y la validación de los enlaces (ADR-035, punto 3.5) acotan el efecto.
  * La lista de palabras vacías es cerrada y vive en el código.
  * Un cliente que leía `score: 1` en el modo texto ahora ve otros valores.
* Al aceptarse este ADR, la línea Estado de ADR-035 indica que su punto 5 queda modificado por ADR-038 en la búsqueda por texto de `find_related_posts`.
* La implementación va en un PR aparte (BLOG-217), con tests de la búsqueda, del orden y de la descripción del contrato.
