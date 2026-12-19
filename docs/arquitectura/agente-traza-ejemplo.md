# El ciclo del agente editorial con una traza real

Material de estudio. Recorre una ejecución real del orquestador de [ADR-035](../adr/035-orquestador-del-agente-editorial.md), con el modo de *tool calling* de [ADR-036](../adr/036-modo-de-tool-calling-del-agente.md), paso por paso.

* **Cuándo:** 2026-12-08, en local, al implementar BLOG-194 (PR #226).
* **Cómo:** `make api-agent-trace` (build tag `gemini_live`; gasta cuota, nunca en CI).
* **Modelo:** `gemini-3.1-flash-lite`.
* **Presupuesto de la prueba:** **1 vuelta** (el valor real es 8), para que se viera el turno de cierre. El resto, el de ADR-035: 12 herramientas, 120k tokens de entrada, 16k de salida, 120 s y resultados recortados a 8 KB.
* **Herramientas:** sin `propose_cover_idea`, para no gastar otra llamada a Gemini.
* **Borrador:** un post de prueba, «Un agente editorial en Go», con un H1 dentro del contenido, una imagen sin texto alternativo y un título de 101 caracteres.

## El ciclo en una línea

Preparar → llamar al modelo (`AUTO`) → validar y ejecutar lo que pide → ¿cabe otra vuelta? → si no, cierre (`NONE`) → validar la propuesta → guardar la traza.

## 0. Preparar

1. El orquestador pide `tools/list` al servidor MCP del blog, conectado **en memoria** (sin red ni otro proceso).
2. Declara al modelo solo las herramientas permitidas, de solo lectura (`ReadOnlyHint`) y con un esquema que su validador entiende: `find_related_posts`, `get_post` y `review_style_seo`.
3. El borrador va como JSON (676 B) en el **mensaje del usuario**, nunca en las instrucciones de sistema: lo que escribe el autor es dato, no instrucciones.
4. Antes de llamar, comprueba el presupuesto: cabe la vuelta y, después, todavía cabe el cierre (reserva de 15 s y 2048 tokens).

## 1. Vuelta 1: el modelo pide herramientas (modo `AUTO`)

```text
llamada 1 · gemini-3.1-flash-lite · modo AUTO · permitidas [] · maxOutputTokens 13952
historial enviado (1 content): user[text(676 B)]
respuesta en 1.964s · finishReason STOP · tokens: prompt 1148, candidates 192, thoughts 94
content del modelo: model[functionCall:review_style_seo + firma(551 B), functionCall:find_related_posts]
```

* `permitidas []`: no se manda `AllowedFunctionNames`, porque con `AUTO` Gemini responde `400` (ADR-036).
* El modelo **no escribe texto**: pide dos herramientas a la vez.
  * `review_style_seo` con el título y el contenido del borrador.
  * `find_related_posts` con `{"excludeSlug":"agente-editorial-con-mcp","query":"agentes MCP Gemini Go automatización edición"}`.
* La primera parte trae una **firma de pensamiento** (551 B): un resumen cifrado del razonamiento que hay que reenviar tal cual en la vuelta siguiente.
* Tokens de salida: 286 = 192 de respuesta + 94 de razonamiento (`thoughts`).
* El `Content` del modelo entra al historial **sin reconstruirlo**. Si se copiara a una estructura propia y se volviera a armar, sería fácil perder la firma, y Gemini exige reenviarla con *tool calling*. Un test lo comprueba con `assert.Same`: el puntero reenviado es el mismo.

## 2. Validar y ejecutar

Cada petición pasa cuatro reglas antes de ejecutarse:

| Regla | `review_style_seo` | `find_related_posts` |
|---|---|---|
| Está en la lista permitida | sí | sí |
| Es de solo lectura (`ReadOnlyHint`) | sí | sí |
| Sus argumentos cumplen el esquema y los topes | sí | sí |
| No repite una llamada idéntica | sí | sí |

Las dos se ejecutan por MCP (`tools/call`):

```text
tool review_style_seo   → 726 B, sin recorte, 1,5 ms
  {"count":4,"findings":[{"field":"title","message":"Title has 101 characters; search results cut it after about 60.", ...},
   {"field":"excerpt","message":"Excerpt is empty; ...", ...},
   {"field":"content","line":1,"message":"Heading \"Un agente editorial en Go\" is an H1; ... use ## instead", ...}, ...]}

tool find_related_posts → 36 B, 0,4 ms
  {"count":0,"mode":"text","posts":[]}
```

* El tope de 8 KB no se alcanzó: ninguna respuesta se recortó.
* `find_related_posts` no encontró nada: en modo texto (sin RAG), una consulta tan larga no coincide con ningún post. Ver el [issue #227](https://github.com/HuitziDomingo/personal-blog/issues/227). Desde [ADR-038](../adr/038-busqueda-por-terminos-de-find-related-posts.md) (BLOG-217), el modo texto busca por términos (`agentes`, `mcp`, `gemini`, `automatización`, `edición`) y esta consulta sí encuentra los posts que contienen alguno.
* Los resultados vuelven al modelo como `functionResponse`, cada uno con el **id de su llamada**, para que el modelo sepa qué respuesta es de qué petición.
* Consumo: 2 de 12 herramientas.

## 3. ¿Cabe otra vuelta?

No: el presupuesto de la prueba era 1 vuelta. El motivo del corte queda como `turns`.

El cierre sí cabe. El orquestador agrega al **último mensaje del usuario** (el de las respuestas de funciones) el aviso «se acabó el presupuesto, responde con lo que tienes». Nunca toca un `Content` del modelo.

## 4. Cierre (modo `NONE`)

```text
llamada 2 · gemini-3.1-flash-lite · modo NONE · maxOutputTokens 15714
historial enviado (3 contents):
  user[text(676 B)]
  model[functionCall:review_style_seo + firma(551 B), functionCall:find_related_posts]
  user[functionResponse:review_style_seo(817 B), functionResponse:find_related_posts(57 B), text(176 B)]
respuesta en 3.193s · finishReason STOP · tokens: prompt 1691, candidates 254, thoughts 376
content del modelo: model[text(940 B) + firma(1687 B)]
```

* Con `NONE` el modelo ya no puede pedir herramientas: tiene que responder.
* El historial lleva la firma de la vuelta 1 intacta.
* `maxOutputTokens` sale del presupuesto de salida (16 000). En la vuelta 1 fue 13 952: 16 000 menos los 2048 reservados para el cierre. En el cierre ya no hay que reservar nada, así que es 16 000 menos los 286 ya gastados: 15 714.
* La respuesta es el JSON de la propuesta (resumida):

```json
{
  "suggestions": [
    {"kind": "style_seo", "reason": "El título es demasiado largo...", "slug": "", "subject": "N/A"},
    {"kind": "style_seo", "reason": "La primera cabecera dentro del cuerpo debe ser H2...", "slug": "", "subject": "N/A"},
    {"kind": "cover_idea", "reason": "Es necesario añadir texto alternativo...", "subject": "A schematic diagram showing a loop..."}
  ],
  "summary": "He revisado el borrador corrigiendo la jerarquía de cabeceras y proponiendo un título más optimizado para SEO, además de sugerir un texto alternativo para la imagen principal."
}
```

## 5. Validar la propuesta

El modelo no decide qué se guarda: el orquestador valida cada sugerencia.

| Sugerencia | Resultado | Motivo |
|---|---|---|
| `style_seo` (título) | descartada | `before must have 1 to 2000 characters` |
| `style_seo` (H1) | descartada | `before must have 1 to 2000 characters` |
| `cover_idea` | descartada | `alt must have 1 to 300 characters` |

* Un ajuste de estilo necesita el texto «antes», que además tiene que existir en el borrador; una idea de portada necesita su `alt`. El modelo *lite* no los dio.
* El resumen sí se guarda.
* Lección: el JSON Schema de la respuesta no obliga hoy a los campos de cada tipo de sugerencia. Endurecerlo y medirlo es parte del set de evaluación (BLOG-199).

## 6. Resultado

Resumido (la traza completa trae cada campo de cada paso):

```json
{
  "Status": "cut",
  "CutReason": "turns",
  "Model": "gemini-3.1-flash-lite",
  "Usage": {"Turns": 2, "ToolCalls": 2, "InputTokens": 2839, "OutputTokens": 916, "Duration": "5,16 s"},
  "Steps": [
    {"Number": 1, "Kind": "model", "FunctionCalls": 2, "InputTokens": 1148, "OutputTokens": 286},
    {"Number": 2, "Kind": "tool", "Tool": "review_style_seo", "ResultBytes": 726, "Truncated": false},
    {"Number": 3, "Kind": "tool", "Tool": "find_related_posts", "ResultBytes": 36, "Truncated": false},
    {"Number": 4, "Kind": "model", "Closing": true, "InputTokens": 1691, "OutputTokens": 630}
  ],
  "Suggestions": null,
  "Discarded": 3
}
```

* **`cut` y no `done`:** terminó por presupuesto, no porque el modelo decidiera responder. Con 8 vueltas, lo normal es que después de las herramientas el modelo responda en modo `AUTO` y la ejecución termine `done`.
* **`Turns: 2`:** cuenta las llamadas al modelo, incluido el cierre.
* **Tokens de entrada:** la segunda llamada (1691) reenvía todo el historial. Por eso el presupuesto de entrada crece más rápido que el de salida en cada vuelta.
* **Lo que no se ve en la traza:** el contenido completo. Los campos de texto (`Args`, `Result`, `Decision`) se recortan en la traza; los logs por paso no llevan contenido (BLOG-195).

## Preguntas para repasar

1. ¿Por qué el borrador va en el mensaje del usuario y no en las instrucciones de sistema?
2. ¿Qué pasaría si el orquestador copiara el `Content` del modelo a una estructura propia y la volviera a armar?
3. ¿Por qué `ANY` no sirve para este agente aunque acepte `AllowedFunctionNames`?
4. Si el modelo pidiera `delete_post`, ¿en qué capa se frenaría y cuánto presupuesto gastaría?
5. ¿Por qué la ejecución acabó `cut` y qué haría falta para que acabara `done`?
