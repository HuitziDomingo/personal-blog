# ADR-036: Modo de *Tool Calling* del Agente Editorial
* Estado: Propuesto
* Fecha: 2026-12-08
* Autor: León Nieves Huitzitzili Domingo (borrador de Claude para su revisión)
* Reemplaza: ADR-035, punto 3.2, solo la combinación de `AllowedFunctionNames` con el modo `AUTO`
* Complementa: ADR-035 (el resto del ciclo, el presupuesto y la validación siguen igual)

## Contexto
ADR-035, punto 3.2, decide llamar al modelo «con las herramientas permitidas (`AllowedFunctionNames`) en modo `AUTO`». La idea era que Gemini solo pudiera pedir herramientas de la lista permitida.

Al implementarlo (BLOG-194, PR #226), la primera llamada real con esa combinación respondió **`400 INVALID_ARGUMENT`**. La siguiente llamada, igual salvo que sin `AllowedFunctionNames`, respondió `200`. El mensaje del `400` no se guardó: el adaptador de Gemini no copia mensajes del proveedor a los errores. Que la causa sea la lista es una deducción, porque fue lo único que cambió entre las dos llamadas.

La documentación del SDK (`google.golang.org/genai` v1.77.0, `FunctionCallingConfig`) coincide con esa deducción:

> `AllowedFunctionNames`: Optional. Function names to call. Only set when the Mode is ANY.

El SDK define cuatro modos:

| Modo | Qué hace el modelo | Acepta `AllowedFunctionNames` |
|---|---|---|
| `AUTO` | Elige entre pedir herramientas o responder con texto. | No (el `400`) |
| `ANY` | Siempre pide una herramienta; nunca responde con texto. | Sí |
| `NONE` | No pide herramientas. Es el turno de cierre de ADR-035, punto 3.6. | No aplica |
| `VALIDATED` | Como `AUTO`, y las llamadas se limitan a la lista si la hay. | Sí, según el SDK |

La lista permitida de ADR-035 sigue siendo necesaria. Lo que cambia es dónde se aplica.

## Alternativas consideradas
* **`ANY` con `AllowedFunctionNames`.** El proveedor aplica la lista, pero el modelo queda obligado a pedir una herramienta en **cada** vuelta. Nunca podría terminar respondiendo: toda ejecución acabaría por presupuesto y en el turno de cierre (`NONE`), gastaría vueltas y herramientas de más y el estado normal de una ejecución sería `cut`. Rompe el paso 3.5 de ADR-035 («terminar cuando el modelo responde sin pedir herramientas»). Descartada.
* **`VALIDATED` con `AllowedFunctionNames`.** Según el SDK, es la semántica que ADR-035 quería: el modelo elige y la lista la aplica el proveedor. No se probó contra la API real (el presupuesto de llamadas de BLOG-194 se gastó en el `400` y en la traza) y no está claro su soporte en el plan gratuito ni en todos los modelos de la cadena de respaldo (ADR-034). **Queda como opción a evaluar**, no se adopta.
* **`AUTO` sin `AllowedFunctionNames`, con la lista aplicada por el orquestador.** Es lo que ya hace el PR #226. Elegida.

## Decisión
1. **Modo `AUTO` sin `AllowedFunctionNames`** en las vueltas normales. El turno de cierre sigue en modo `NONE` (ADR-035, punto 3.6).
2. **La lista permitida se aplica en dos capas, ambas en código propio:**
   1. **Declarar solo lo permitido.** Al preparar la ejecución, el orquestador convierte en declaraciones de función solo las herramientas de `tools/list` que están en la lista permitida, anotadas con `ReadOnlyHint` y con un esquema que el validador entiende. Una herramienta que el modelo no ve no la puede pedir por nombre válido.
   2. **Validar cada petición** antes de ejecutarla, igual que ADR-035, punto 3.3: lista permitida, solo lectura, argumentos contra el esquema y sus topes, y sin repetir una llamada idéntica. Una petición inválida vuelve al modelo como error y cuenta como paso.
3. **El orquestador es la frontera de seguridad,** no el proveedor. Aunque en el futuro se adopte `VALIDATED`, la validación del punto 2.2 se mantiene: la lista del proveedor sería una capa más, no un reemplazo.
4. **`VALIDATED` se evalúa aparte.** Antes de adoptarlo hace falta medir, con llamadas reales y fuera de CI, que el modelo principal y el de respaldo lo aceptan y que el modelo puede terminar respondiendo con texto. Si se adopta, va en otro ADR.

## Consecuencias
* **Positivas:**
  * El agente funciona con la API real de Gemini sin cambiar el resto de ADR-035.
  * La lista permitida no depende de cómo cada modelo o versión del SDK interpreta `AllowedFunctionNames`: la aplica código propio, con tests.
  * El modelo puede terminar respondiendo, como pide ADR-035, punto 3.5.
* **Negativas:**
  * El proveedor no filtra: si el modelo inventa el nombre de una herramienta no declarada, la petición llega al orquestador y gasta un paso antes de rechazarse. Lo acotan el presupuesto de herramientas y de vueltas.
  * Se pierde una capa de defensa respecto a lo que ADR-035 quería, hasta que se evalúe `VALIDATED`.
* **Seguimiento:**
  * Al aceptarse este ADR, la línea Estado de ADR-035 indica que su punto 3.2 queda reemplazado por ADR-036.
  * El PR #226 (BLOG-194) se mergea solo después de aceptar este ADR.
  * Registrar en la traza el código de un `400` del proveedor (sin su mensaje) para que la próxima vez la causa no sea una deducción.
  * La traza de ejemplo de la primera ejecución real está en [agente-traza-ejemplo.md](../arquitectura/agente-traza-ejemplo.md).
