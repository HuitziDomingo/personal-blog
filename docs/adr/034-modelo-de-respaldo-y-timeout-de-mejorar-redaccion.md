# ADR-034: Modelo de Respaldo para Gemini y Timeout Propio de «Mejorar Redacción»
* Estado: Propuesto
* Fecha: 2026-12-03
* Autor: León Nieves Huitzitzili Domingo (borrador de Claude para su revisión)
* Reemplaza: ADR-021, punto 7, solo el timeout de «mejorar redacción» (30 s por defecto)
* Complementa: ADR-033 (reintentos acotados), ADR-021 (punto 3, el modelo por configuración) y ADR-022 (punto 4, el timeout corto de la moderación)

## Contexto
ADR-033 reintenta un `503` hasta 2 veces con el mismo modelo. En producción no bastó. En el plan gratuito, `gemini-3.5-flash`, `gemini-3.6-flash`, `gemini-3.7-flash` y `gemini-3.8-flash` respondieron `503 UNAVAILABLE` («high demand») de forma sostenida: los reintentos llegan al mismo modelo saturado. «Mejorar redacción» terminó en `504 DEADLINE_EXCEEDED` a los 29 s. Las sugerencias de título, extracto y etiquetas sí respondían, porque su salida es corta.

`gemini-3.1-flash-lite` respondió `200` en 0,9 s, y `GEMINI_MODEL` pasa a ser ese. Un solo modelo sigue siendo un punto único de fallo: la saturación depende de cada modelo, y lo que hoy falla en uno puede fallar mañana en otro.

«Mejorar redacción» es distinta de las otras operaciones: devuelve el post completo. Un borrador del tamaño máximo (50 000 caracteres) son unos 15 000 tokens de salida (el cálculo de `ASSISTANT_MAX_OUTPUT_TOKENS`). Las demás devuelven unas decenas o cientos de tokens. Las cinco comparten el mismo timeout de 30 s.

Las llamadas de texto a Gemini pasan por el mismo adaptador (`internal/assistant/gemini`, tipo `Assistant`): el asistente (mejorar redacción, metadatos, mejorar con contexto), la idea de la portada (ADR-026) y la moderación (ADR-022). Los embeddings del RAG (ADR-027) usan otro tipo del mismo paquete (`Embedder`) y otro modelo (`gemini-embedding-2`).

## Alternativas consideradas
1. **Solo cambiar `GEMINI_MODEL`.** Resuelve el problema de hoy sin código, pero deja la API atada a la disponibilidad de un solo modelo.
2. **Más reintentos o esperas más largas (ADR-033).** Ya se vio que un modelo saturado sigue saturado durante decenas de segundos. Más reintentos gastan el timeout en el mismo fallo.
3. **Modelo de respaldo opcional en el adaptador, un solo intento, dentro del timeout total.** Un fallo por saturación o por tiempo del principal se prueba una vez con otro modelo. La política vive junto a la de ADR-033 y aplica a todas las llamadas de texto.
4. **Lista ordenada de modelos.** Es más general, pero cada modelo extra parte el timeout en trozos más chicos y complica la configuración y los logs. Con dos modelos se cubre el caso visto.
5. **Respaldo en cada service.** Habría varias copias de la misma política, y el service no ve el status HTTP para distinguir un `503` de un `429`.

## Decisión
Se adopta la alternativa 3.

1. **Configuración y alcance.** `GEMINI_FALLBACK_MODEL` es opcional. Vacío, no hay respaldo y todo sigue como en ADR-033. Si es igual al modelo principal, tampoco hay respaldo; con el asistente, la API avisa al arrancar. Aplica a todas las llamadas de texto del adaptador: mejorar redacción, metadatos, mejorar con contexto, la idea de la portada y la moderación. La moderación usa el mismo respaldo aunque su modelo principal sea otro (`COMMENTS_MODERATION_MODEL`): también se satura, y un comentario sin análisis es lo que se quiere evitar. **No aplica a los embeddings**: un vector de otro modelo no se compara con los del índice (ADR-027, punto 6). Tampoco aplica a Cloudflare Workers AI.
2. **Cuándo se usa.** Solo cuando el principal termina con:
   * `503`, después de los reintentos de ADR-033;
   * `504`, el deadline que la propia API mandó en `x-server-timeout`;
   * o su parte del tiempo agotada (punto 3).

   **Nunca** con `429`: la cuota es de la misma key y de un proyecto sin facturación, y otro modelo gasta más. Tampoco con otro `4xx`, que no cambia al cambiar de modelo, ni con un `500` o un error de red, que ADR-033 ya trata. El respaldo es **un solo intento**, sin los reintentos de ADR-033.
3. **Timeout total.** El timeout de la operación sigue siendo el total. Con respaldo configurado, el principal usa como mucho **2/3 del tiempo que queda**, reintentos incluidos, y el respaldo usa el resto. Con 30 s quedan 20 s y 10 s; con 90 s, 60 s y 30 s; con los 10 s de la moderación, 6,7 s y 3,3 s. Si quedan menos de 500 ms, el respaldo no se prueba. Sin respaldo configurado, el principal tiene todo el tiempo, como hoy.
4. **Timeout propio de «mejorar redacción».** `ASSISTANT_IMPROVE_TIMEOUT_SECONDS`, **90 s** por defecto. Las demás operaciones siguen con `ASSISTANT_TIMEOUT_SECONDS` (30 s). Su ruta alarga el `WriteTimeout` del servidor a ese valor más 10 s (100 s). El admin espera hasta 120 s antes de dar la sugerencia por perdida. Cloud Run corta una petición a los 300 s, su valor por defecto. Las cuentas:
   * Medido: `gemini-3.1-flash-lite` respondió una salida corta en 0,9 s. Es casi todo latencia inicial, sin cifra de tokens por segundo.
   * Estimado: con unos 250 tokens/s de salida para un modelo *lite*, un post típico de 8 000 a 12 000 caracteres (2 500 a 3 500 tokens) tarda de 10 a 15 s. El máximo (15 000 tokens) tarda unos 60 s, más el razonamiento `LOW`.
   * Con 30 s, el máximo no cabe ni con el modelo rápido. Con respaldo, el principal tendría solo 20 s, que apenas alcanzan para un post típico.
   * Con 90 s, el principal tiene 60 s (el máximo, a ese ritmo) y el respaldo 30 s (un post típico, aunque el principal se haya agotado).
   * Las cifras de tokens por segundo son una estimación. El log `writing assistant call` (`latency_ms`, `output_tokens`) permite medirlas en producción y ajustar el valor sin código.
5. **Logs.** Al pasar al respaldo se registra `gemini primary model failed, trying fallback model`, con los dos modelos y el motivo (`503`, `504` o `deadline`). Después se registra `gemini call answered by fallback model` o `gemini fallback model failed`. La línea del service (`writing assistant call`, y la de la moderación) lleva en `model` el modelo que respondió: el resultado de la moderación guarda ese modelo. Nunca se registra la petición, la respuesta ni la key (ADR-021, punto 9).
6. **Lo demás de ADR-033 no cambia:** los reintentos del principal, el `Retry-After` de un `429` y el `503` con problem+json cuando todo falla.

## Consecuencias
* **Positivas:**
  * Una saturación sostenida de un modelo deja de tumbar el asistente si el otro responde.
  * Cambiar de modelo principal o de respaldo es configuración, sin código.
  * «Mejorar redacción» tiene tiempo para un post largo sin alargar la espera de las demás operaciones.
  * La moderación pierde menos análisis.
* **Negativas:**
  * Con respaldo, el principal tiene menos tiempo: una respuesta lenta pero válida del principal (más de 20 s en 30, o más de 6,7 s en la moderación) pasa al respaldo en vez de llegar. Se acepta porque el respaldo suele ser un modelo más rápido. Si los logs muestran lo contrario, se ajusta la proporción con un ADR nuevo.
  * La calidad de la sugerencia puede cambiar según qué modelo respondió. El autor revisa toda sugerencia antes de aplicarla (ADR-021, punto 6), y el log dice qué modelo fue.
  * Un fallo del respaldo después de uno del principal gasta dos cuotas (son por modelo en el plan gratuito). El respaldo es un solo intento y nunca sigue a un `429`.
  * El peor caso de «mejorar redacción» sube de 30 a 90 s. El admin muestra que está esperando, y el bucket del asistente (5 por minuto) no cambia.
* **Seguimiento:** si el respaldo casi nunca responde, o casi siempre lo hace, revisar la elección de los dos modelos. Medir la latencia real de un post completo y ajustar `ASSISTANT_IMPROVE_TIMEOUT_SECONDS`.
