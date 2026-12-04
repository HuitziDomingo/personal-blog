# ADR-033: Reintentos Acotados en las Llamadas a Gemini
* Estado: Propuesto — complementado por ADR-034 (modelo de respaldo)
* Fecha: 2026-12-01
* Autor: León Nieves Huitzitzili Domingo (borrador de Claude para su revisión)
* Reemplaza: ADR-021, punto 7 («sin reintentos automáticos»); ADR-027, punto 10 («sin reintentos»); ADR-026, punto 1, solo para la llamada a Gemini («sin reintentos»)
* Complementa: ADR-022 (la moderación usa el mismo adaptador y la misma configuración de proveedor que ADR-021)

## Contexto
ADR-021 decidió llamar a Gemini sin reintentos automáticos, y ADR-026 y ADR-027 heredaron la regla. ADR-022 no lo dice, pero la moderación usa el mismo adaptador. Se decidió así para que el contrato fuera simple: el timeout por llamada acota la espera, y un fallo se convierte en un `503` que el autor puede reintentar con un clic.

En producción, «Mejorar redacción» falló con `gemini responded 503 UNAVAILABLE` a los 7,7 s. Gemini responde `503 UNAVAILABLE` cuando el modelo está saturado por un momento. Es un fallo transitorio del lado de Google, no del borrador ni de la cuota, y suele salir bien segundos después. Sin reintentos, cada saturación breve llega al autor como un error. En la moderación, que corre en segundo plano y nadie reintenta, el comentario se queda sin análisis.

El timeout total ya existe (`ASSISTANT_TIMEOUT_SECONDS`, 30 s en producción) y es lo que más espera el autor. Un reintento que cabe dentro de él no alarga el peor caso.

Las cuatro llamadas a Gemini pasan por el mismo paquete (`internal/assistant/gemini`):
* el asistente;
* la idea de la portada de ADR-026;
* la moderación;
* los embeddings y la sugerencia con contexto del RAG.

La imagen de la portada va a Cloudflare Workers AI, con otro cliente.

## Alternativas consideradas
1. **Mantener cero reintentos (ADR-021).** Es lo más simple, pero cada saturación breve de Gemini es un error para el autor, y un comentario sin análisis en la moderación.
2. **Activar los reintentos del SDK (`HTTPRetryOptions`).** El SDK reintenta por defecto `408`, `429`, `500`, `502`, `503` y `504`, con su propio backoff. Reintentar un `429` gasta la cuota que falta, y el SDK no respeta el timeout total ni registra el número de intento. Se puede configurar, pero queda acoplado a una opción del SDK que ya cambió de valor por defecto.
3. **Reintentos propios, acotados, en el transporte HTTP del adaptador.** Solo lo transitorio, dentro del deadline, con el log que pedimos. Un solo lugar para las cuatro llamadas.
4. **Reintentar en cada service.** Habría cuatro copias de la misma política, y el service no ve el status HTTP ni la cabecera `Retry-After`.

## Decisión
Se adopta la alternativa 3.

1. **Dónde.** Un `http.RoundTripper` del adaptador de Gemini (`internal/assistant/gemini`) envuelve el cliente HTTP del SDK, con los reintentos del SDK apagados (`Attempts: 1`). Aplica al asistente, a la idea de la portada, a la moderación y al RAG. **Cloudflare Workers AI (la imagen de la portada) sigue sin reintentos**: el punto 1 de ADR-026 no cambia para esa llamada.
2. **Cuántos y cuándo.** Como mucho **2 reintentos** (3 intentos en total), con backoff exponencial y jitter: el primero a ~1 s del fallo y el segundo a ~3 s, cada espera entre el 75 % y el 125 % de su valor. El cuerpo de la petición es el mismo en cada intento, y la cabecera `x-server-timeout` se recalcula con el tiempo que queda.
3. **Qué se reintenta.**
   * **Sí:** `503` (`UNAVAILABLE`) y los errores de red transitorios antes de tener una respuesta: conexión cortada o rechazada (`EOF`, `ECONNRESET`, `ECONNREFUSED`, `EPIPE`) o un timeout de red.
   * **Nunca:** cualquier otro status, en particular `400`, `401`, `403` y `404`, que no cambian al repetir la misma petición, y **`429`**, porque reintentar gasta la cuota que falta. Con `429`, si Gemini manda `Retry-After`, la API devuelve el error y pasa esa espera al cliente en la cabecera `Retry-After` de su `503`, redondeada hacia arriba en segundos. Esa cabecera ya se expone por CORS.
   * **Tampoco:** `500`, `504` (el deadline que la propia API mandó en `x-server-timeout`) ni un error de TLS o de URL.
4. **Timeout total.** El deadline del contexto (`ASSISTANT_TIMEOUT_SECONDS`, o el timeout de la moderación y de los embeddings) es el **total** de todos los intentos y esperas. Si la espera del siguiente reintento no cabe en lo que queda, se devuelve el último fallo sin esperar. El peor caso no cambia.
5. **Logs.** Cada reintento se registra con el número de intento, el máximo, el motivo (`503` o `network error`) y la espera. Una llamada que necesitó reintentos registra al final en qué intento terminó y con qué status. Nunca se registra el contenido de la petición ni de la respuesta, ni la key: lo mismo que ADR-021, punto 9.
6. **Lo demás de ADR-021, punto 7, no cambia:** el bucket propio por usuario y el `503` con problem+json cuando el proveedor falla o rechaza por cuota.

## Consecuencias
* **Positivas:**
  * Una saturación breve de Gemini deja de llegar al autor como un error, y la moderación pierde menos análisis.
  * El peor caso de espera sigue acotado por el mismo timeout.
  * Con cuota agotada, el admin sabe cuándo volver a intentar.
  * Las cuatro llamadas comparten una sola política, con tests contra un servidor falso.
* **Negativas:**
  * Un `503` que dura más que el timeout se ve igual que antes, pero después de esperar más dentro de ese timeout.
  * Un corte de red después de que Gemini recibió la petición puede gastar cuota dos veces. Se acepta: generar contenido no tiene efectos secundarios, y el plan gratuito limita por minuto y por día, no por petición fallida.
  * Una instancia que reintenta suma peticiones a un Gemini ya saturado. El jitter y el máximo de 2 reintentos lo acotan.
* **Seguimiento:** si los logs muestran que el segundo reintento casi nunca cabe en 30 s o casi nunca sale bien, se baja a 1 reintento con un ADR nuevo.
