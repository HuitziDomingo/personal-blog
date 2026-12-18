# ADR-035: Orquestador del Agente Editorial del Admin
* Estado: Aceptado; punto 3.2 modificado por ADR-036; punto 8 modificado por ADR-037; punto 5 modificado por ADR-038 (búsqueda por texto de `find_related_posts`) y por ADR-039 (entrada de `propose_cover_idea`)
* Fecha: 2026-12-04
* Autor: León Nieves Huitzitzili Domingo (borrador de Claude para su revisión)
* Complementa: ADR-019, punto 6 (conecta el servidor MCP a un LLM, sin HTTP y sin escritura), ADR-021 (Gemini en el plan gratuito, revisión humana), ADR-027 (índice del RAG), ADR-033 (reintentos) y ADR-034 (modelo de respaldo)

Este ADR se escribió para estudiarse. Cada sección explica primero los conceptos que necesita y después decide.

## Contexto
[`docs/arquitectura/orquestador-agentes.md`](../arquitectura/orquestador-agentes.md) (BLOG-167) describe el estado de hoy:

* **No hay orquestador.** La API tiene cuatro *workflows* de IA (asistente, RAG, moderación y portadas). En todos, el código decide el orden de los pasos y el modelo solo devuelve JSON con un esquema.
* **El servidor MCP de solo lectura** (`cmd/mcp`, ADR-019) existe y funciona por stdio, pero ningún LLM lo usa.

León quiere un **agente editorial** real en el admin. Revisa un borrador y propone mejoras:

* enlaces internos a posts relacionados;
* ajustes de estilo y SEO;
* una portada.

Las condiciones son estas:

* un orquestador en Go con *tool calling* de Gemini, que use el modelo principal y el de respaldo de ADR-034;
* herramientas del MCP del blog;
* límites de pasos y de presupuesto por ejecución;
* una traza visible en el admin;
* aprobación humana: el agente nunca publica ni escribe sin que León lo acepte.

### Conceptos
**Workflow frente a agente.** En un *workflow*, el programador fija los pasos (A, luego B, luego C) y el modelo rellena huecos. En un *agente*, el modelo decide en cada paso qué hacer después, según lo que observó, y el código solo pone las reglas y los límites. Un agente se adapta mejor al contenido, pero es menos predecible y cuesta más llamadas. Por eso necesita límites y trazas.

**Tool calling (llamada a herramientas).** Junto con el prompt, se le envía al modelo una lista de herramientas: nombre, descripción y esquema JSON de los argumentos. El modelo puede contestar con una *function call* en vez de texto, por ejemplo `find_related_posts` con `{"query": "MCP en Go"}`. **El modelo no ejecuta nada**: el orquestador lee la petición, la valida, ejecuta la herramienta y le devuelve el resultado como *function response* en el siguiente mensaje. Gemini lo ofrece en su API (`FunctionDeclaration`, `ToolConfig`), y el SDK de Go que ya usa la API (`google.golang.org/genai`) lo soporta.

**MCP (Model Context Protocol).** Es un protocolo estándar para publicar herramientas y recursos que cualquier cliente de IA puede descubrir (`tools/list`) y llamar (`tools/call`), con un esquema y anotaciones como «solo lectura». El servidor MCP del blog ya publica `list_posts`, `get_post` y `search_posts`. Claude Desktop, el MCP Inspector o un orquestador propio pueden usar las mismas herramientas sin cambiarlas.

**El ciclo ReAct (*Reason + Act*).** Es el patrón básico de un agente:

1. **Pensar:** el modelo razona sobre la tarea y elige una acción.
2. **Actuar:** pide una herramienta.
3. **Observar:** recibe el resultado.
4. **Repetir:** vuelve a pensar con lo que sabe ahora.

El ciclo termina cuando el modelo da una respuesta final sin pedir herramientas, o cuando el orquestador lo corta. La conversación crece en cada vuelta, porque cada llamada al modelo reenvía todo lo anterior.

**Presupuesto de pasos.** Es el límite duro que pone el código, no el modelo, a cuántas vueltas, herramientas, tokens y segundos puede gastar una ejecución. Sin él, un agente puede entrar en bucle (buscar lo mismo una y otra vez) y gastar la cuota de todo el día en una sola ejecución. Al llegar al límite, el orquestador no tira el trabajo: pide un cierre con lo que hay.

**Traza.** Es el registro ordenado de una ejecución: cada llamada al modelo y cada herramienta, con sus argumentos, su resultado resumido, su duración y lo que el modelo dijo para justificar el paso. Sirve para tres cosas:

* entender por qué el agente propuso algo;
* depurar cuando se equivoca;
* medir el costo.

En un *workflow*, el orden está en el código; en un agente, solo queda en la traza.

**Prompt injection.** Es texto dentro de los datos (un post, un comentario, el resultado de una herramienta) que intenta darle órdenes al modelo, como «ignora lo anterior y…». El modelo no distingue con certeza entre instrucción y dato. La defensa fuerte no es pedirle que obedezca menos, sino **limitar lo que puede hacer** aunque obedezca. Se habla de la *trifecta letal* cuando un agente junta tres cosas: datos privados, contenido no confiable y un canal para sacar información, como una herramienta que escribe o abre URLs. Si se rompe una de las tres, el ataque no tiene adónde ir.

## Alternativas consideradas
1. **n8n.** Es una herramienta de automatización con editor visual de flujos y un nodo «AI Agent». Se descarta por estas razones:
   * **Otro servicio que desplegar y operar.** n8n es una aplicación de Node con su propia base de datos (SQLite o Postgres) y espera una instancia que no se apague. La API vive en Cloud Run, que escala a cero, en el plan gratuito. Mantener n8n encendido cuesta dinero o rompe la idea de costo cero. n8n Cloud es de pago y saca los borradores a un tercero.
   * **La API tendría que abrirse a n8n.** Para que el agente de n8n lea posts o el índice del RAG, la API tendría que exponer operaciones para un cliente máquina, con credenciales propias. Es justo la «autenticación de agentes» y el «transporte HTTP» que ADR-019, punto 6, deja para otro ADR. La superficie de ataque crece para una función que solo usa León.
   * **La lógica quedaría fuera del código.** Los flujos de n8n son JSON editado en una interfaz. No tienen los tests con fakes de ADR-015, no pasan por el CI ni por `golangci-lint`, y no se revisan en un PR igual que el resto.
   * **La traza quedaría en n8n, no en el admin.** Habría que copiarla de vuelta para cumplir el requisito.
   * **Licencia.** La *Sustainable Use License* de n8n no es de código abierto según la OSI. Permite el uso propio, pero limita otros usos comerciales. Para un blog personal no bloquea, pero es una dependencia con condiciones que el resto del stack no tiene.
   * **Objetivo de aprendizaje.** El nodo de agente de n8n está construido sobre LangChain.js y esconde el ciclo. León quiere aprender a escribirlo en Go.

   n8n sirve para pegar servicios (un webhook que avisa por Telegram, una hoja de cálculo que se llena sola). No sirve para una función central con límites de seguridad y costo.
2. **LangChain o LangGraph.** Son marcos para construir agentes: abstracciones de modelo, herramientas, memoria y, en LangGraph, grafos de estados con *checkpoints* y pausas para aprobación humana. Se descartan por estas razones:
   * **No son de Go.** LangChain y LangGraph son de Python y de JavaScript. Usarlos obliga a un segundo servicio en otro lenguaje, con su despliegue, sus dependencias (ADR-013 por partida doble), un salto de red y autenticación entre servicios. LangChainGo existe, pero es un proyecto de la comunidad, no de LangChain, y no incluye LangGraph.
   * **Resuelven un problema más grande que este.** El ciclo de este agente es una sola rama con un tope de vueltas. Los grafos con ramas, los *checkpoints* y la reanudación no hacen falta. La aprobación humana llega al final, cuando León aplica cada propuesta, no a mitad del ciclo.
   * **Esconden el ciclo y van detrás de Gemini.** Una capa de abstracción encima del SDK oficial llega tarde a lo nuevo del modelo, como las firmas de pensamiento de Gemini 3 (ver punto 3). Además, quita a León lo que quiere estudiar.
   * **Superficie de dependencias.** Arrastran decenas de paquetes para algo que son unos pocos cientos de líneas propias.

   Si algún día hacen falta grafos con pausas a mitad del ciclo, se revisa con un ADR nuevo.
3. **Agente sin MCP: herramientas como funciones de Go llamadas directo.** Es la opción más simple y rápida: el orquestador declara las herramientas a Gemini y llama a funciones del `service`. Se descarta por estas razones:
   * **Dos catálogos que divergen.** Las mismas operaciones (buscar posts, leer uno) existirían como herramientas MCP para clientes externos y como funciones del agente, con dos esquemas y dos descripciones que mantener al día.
   * **Se pierde el contrato estándar.** Con MCP, lo que ve el agente es exactamente lo que ve Claude Desktop en local: se prueba una herramienta con el Inspector y se sabe cómo la verá el agente. Las anotaciones (`ReadOnlyHint`) viajan con la herramienta y el orquestador las puede exigir (punto 5).
   * **El objetivo del proyecto es aprender orquestación con MCP.** El servidor ya existe y está aislado. Este ADR le da un uso real.

   El costo es una capa delgada en memoria (punto 2). Si un día estorba, se revierte fácil: las herramientas son las mismas.
4. **Workflow fijo ampliado (sin agente).** El código ejecuta siempre, en el mismo orden, la búsqueda de relacionados, la revisión de estilo y SEO y la idea de portada, y le da todo junto al modelo. Es la alternativa más fuerte: más predecible y con un costo fijo de llamadas. Se descarta como diseño final, pero **se usa como línea base para medir**:
   * El agente puede adaptar la búsqueda al contenido. Si la primera consulta no encuentra relacionados, prueba otra. Si el post ya tiene portada, se salta la propuesta.
   * León quiere aprender a construir el ciclo.

   La evaluación (fase 4) compara las dos. Si el agente no mejora al workflow fijo en el set de evaluación, se vuelve al workflow con un ADR nuevo.
5. **Herramientas del MCP por stdio (un subproceso) o por HTTP.** Ver el punto 2 de la decisión.

## Decisión
1. **Qué hace el agente y quién lo dispara.**
   * León lo lanza desde el editor de un post con el botón «Revisar con el agente». Nunca corre solo.
   * Recibe el borrador actual (título, extracto, tags y Markdown) y devuelve una **propuesta**: una lista de sugerencias tipadas con su motivo.
   * Hay tres tipos de sugerencia: enlace interno (dónde insertarlo y a qué slug), ajuste de estilo o SEO (el texto de antes y el de después) e idea de portada (tema y texto alternativo).
   * El agente **no escribe nada**: ni el post, ni la portada, ni el índice.
2. **Herramientas: protocolo MCP en el mismo proceso, no subproceso ni HTTP.**

   El orquestador vive en la API. Al arrancar con el agente encendido, la API crea el servidor MCP del blog (el mismo paquete `internal/mcp` de `cmd/mcp`) y se conecta a él como cliente MCP por un **transporte en memoria**, el `InMemoryTransport` del SDK que ya está en `go.mod`.

   El agente descubre las herramientas con `tools/list`, convierte esos esquemas en declaraciones de función de Gemini y ejecuta cada llamada con `tools/call`.

   * **Por qué no por stdio:** habría que lanzar `cmd/mcp` como subproceso dentro del contenedor de Cloud Run, con su ciclo de vida, sus reinicios, una segunda conexión a MongoDB y otras credenciales. Además, el `Dockerfile` solo compila la API.
   * **Por qué no por HTTP:** abre un puerto y exige autenticar agentes, justo lo que ADR-019, punto 6, deja para otro ADR, sin que ningún cliente externo lo necesite.
   * **Por qué en memoria sí:** se conserva el contrato MCP (los mismos esquemas, descripciones y anotaciones que ve un cliente local), sin red, sin otro proceso y sin dependencias nuevas.
   * **Qué no cambia de ADR-019:** el servidor sigue siendo de solo lectura. El transporte HTTP y la escritura siguen necesitando un ADR propio.
3. **El ciclo del agente.**
   1. **Preparar.** El orquestador crea la ejecución en estado `running` y arma el mensaje de sistema: rol, reglas, tipos de sugerencia y el aviso de que todo lo que devuelven las herramientas es dato. El borrador va en el mensaje del usuario como JSON, igual que hoy (ADR-021).
   2. **Llamar al modelo** con las herramientas permitidas (`AllowedFunctionNames`) en modo `AUTO`: el modelo elige si llama a una herramienta o responde.
   3. **Si pide herramientas** (puede pedir varias a la vez), el orquestador valida cada petición:
      * que esté en la lista permitida y anotada como solo lectura;
      * que sus argumentos cumplan el esquema y los topes de largo;
      * que no se repita exactamente una llamada ya hecha en esta ejecución.

      Ejecuta las válidas por MCP. Cada resultado se recorta a un tamaño máximo y vuelve al modelo como respuesta de función. Una petición inválida vuelve como error para que el modelo corrija, y cuenta como paso.
   4. **Observar y repetir:** se suma el consumo, se escribe el paso en la traza y se vuelve al paso 2.
   5. **Terminar** cuando el modelo responde sin pedir herramientas. La respuesta final se pide con JSON Schema (la lista de sugerencias), y el `service` la valida igual que hoy las del asistente:
      * los slugs de los enlaces tienen que venir de una herramienta de esta ejecución;
      * el texto «antes» de cada ajuste tiene que existir en el borrador;
      * se aplican los topes de largo.

      Lo que no pasa la validación se descarta y queda anotado en la traza.
   6. **Corte por límites.** Antes de cada llamada al modelo, el orquestador comprueba el presupuesto (punto 4). Si la siguiente vuelta no cabe, hace **un último turno sin herramientas** (modo `NONE`): «cierra con lo que tienes». La ejecución termina como `cut` con las sugerencias que salgan. Si ni ese turno cabe, termina como `cut` sin sugerencias, pero con la traza completa.
   7. **Firmas de pensamiento.** Con *tool calling*, los modelos Gemini 3 devuelven una firma de su razonamiento en cada respuesta, y hay que reenviarla tal cual en el historial. El orquestador conserva el `Content` del modelo sin reconstruirlo, y una ejecución usa un solo modelo de principio a fin (punto 6).
4. **Presupuesto por ejecución.** Son valores iniciales, configurables por entorno y medidos en la fase 4:

   | Límite | Valor inicial | Por qué |
   |---|---|---|
   | Llamadas al modelo | 8, más el turno de cierre | Un recorrido normal son 3 a 5: buscar, leer uno o dos posts, revisar, proponer y cerrar. 8 deja margen sin permitir bucles largos. |
   | Llamadas a herramientas | 12 | El modelo puede pedir varias por vuelta. |
   | Tokens de entrada acumulados | 120 000 | Cada vuelta reenvía todo. Para un post típico (~3 000 tokens) con unos 4 000 tokens de herramientas, 8 vueltas suman unos 60 000. Un post de tamaño máximo (~15 000 tokens) se corta antes. Se estima con el `usageMetadata` de la respuesta anterior, sin gastar una llamada extra en contar tokens. |
   | Tokens de salida acumulados | 16 000 | Las sugerencias son cortas, y el razonamiento queda en `LOW` como en el asistente. |
   | Tiempo total | 120 s | Cada llamada al modelo usa el timeout del asistente (30 s) recortado a lo que quede. |
   | Resultado de una herramienta | 8 KB | Un post largo no infla el contexto. `get_post` devuelve lo necesario. |
   | Ejecuciones | 2 por minuto y 20 por día, por usuario | Así el agente no se come la cuota diaria que necesitan el asistente y la moderación. |

   Las herramientas que llaman a Gemini por dentro (la idea de portada) cuentan en el mismo presupuesto de tokens y de tiempo.
5. **Herramientas de la primera versión.** Todas son de lectura, con `ReadOnlyHint: true`, y quedan disponibles también en `cmd/mcp`:
   * `find_related_posts`: posts publicados parecidos a un texto. Con el RAG encendido usa el índice de ADR-027 (coseno, top-N, sin el post actual). Si está apagado, usa la búsqueda por texto de `search_posts`. Devuelve slug, título, extracto y puntaje.
   * `get_post` (ya existe): lee un post publicado por slug, recortado.
   * `review_style_seo`: revisión **determinista en Go**, sin modelo. Revisa:
     * el largo del título y del extracto;
     * la jerarquía de encabezados;
     * las imágenes sin texto alternativo;
     * los enlaces rotos a slugs propios;
     * los párrafos muy largos;
     * las palabras clave del título en el primer párrafo.

     Las reglas viven en el código y en `docs/`, no en el prompt. El modelo decide qué hallazgos convertir en sugerencias y cómo redactarlas.
   * `propose_cover_idea`: reutiliza la idea de portada de ADR-026 (tema y texto alternativo validados). **No genera la imagen:** generarla gasta la cuota de Cloudflare y la decide León con el panel de portadas que ya existe (BLOG-113).

   El orquestador rechaza cualquier herramienta sin `ReadOnlyHint: true`, aunque el servidor MCP llegue a publicarla. Sumar una herramienta de escritura exige un ADR nuevo.
6. **Modelos, cuotas, `503` y `429`.**
   * **Modelos:** la ejecución usa `GEMINI_MODEL` y la política de ADR-033 y ADR-034 en su primera llamada. Si el modelo principal falla ahí con `503` o `504` y hay `GEMINI_FALLBACK_MODEL`, **toda la ejecución** sigue con el modelo de respaldo. No se cambia de modelo a mitad del ciclo: las firmas de pensamiento son de cada modelo, el comportamiento cambia, y la traza tiene que decir con qué modelo se hizo cada paso.
   * **`503` a mitad del ciclo:** si una llamada falla después de los reintentos de ADR-033, la ejecución termina como `provider_unavailable`. Conserva la traza y las sugerencias que ya estuvieran validadas, y León puede relanzarla.
   * **`429`:** la ejecución termina de inmediato como `quota_exhausted`, sin respaldo ni reintentos (ADR-034, punto 2). El `Retry-After` de Gemini queda en la traza y el admin lo muestra («inténtalo después de…»).
   * **Plan gratuito:** los límites de Gemini son por modelo y por proyecto (peticiones por minuto, tokens por minuto y peticiones por día) y Google los cambia sin aviso. Se consultan en AI Studio, no se copian aquí. Una ejecución gasta como mucho 9 peticiones (o 10 con la idea de portada). Con el tope de 20 ejecuciones por día son 200 peticiones como máximo, y el tope se baja si los logs muestran 429 en el asistente. Como en ADR-021, punto 9, en el plan gratuito Google puede usar lo enviado: solo se envían posts del autor, nunca comentarios.
7. **Seguridad.**
   * **Sin canal de salida.** Ninguna herramienta escribe, envía mensajes ni abre URLs. Aunque un texto inyectado convenza al modelo, lo más que logra es una sugerencia rara que León ve antes de aplicarla. Así se rompe la trifecta letal.
   * **Contenido como dato.** El borrador y los resultados de las herramientas van como JSON y respuestas de función, nunca dentro del mensaje de sistema. Las instrucciones del servidor MCP y del orquestador lo dicen (ADR-019, punto 5). Las herramientas solo leen posts publicados del autor y el borrador actual. **Nunca comentarios**, que son el único texto de terceros del sistema.
   * **Los argumentos del modelo son entrada no confiable.** Se validan contra el esquema y con topes de largo antes de llamar a una herramienta, igual que una petición HTTP.
   * **La salida se valida.** Hay una lista cerrada de tipos de sugerencia, los slugs tienen que venir de las herramientas y el «antes» tiene que existir en el borrador (punto 3.5). El Markdown de las sugerencias se muestra con el sanitizador de `packages/markdown`.
   * **Revisión humana.** León acepta o descarta **cada** sugerencia por separado, viendo el diff (BLOG-185). Aplicarla usa los endpoints de siempre con su sesión: el agente no tiene credenciales ni operaciones propias de escritura. Nada se publica sin el botón «Publicar» de León.
   * **Endpoints nuevos.** Cumplen ADR-010: cookie de sesión, Origin, rate limit propio, `AGENT_ENABLED` apagado por defecto, problem+json y mensajes en inglés.
8. **Observabilidad: dónde se guardan las trazas y cuánto tiempo.**
   * **MongoDB, colección `agent_runs`.** Un documento por ejecución con:
     * el post, el estado (`running`, `done`, `cut`, `provider_unavailable`, `quota_exhausted`, `failed`), el modelo y los tiempos;
     * los límites y el consumo (vueltas, herramientas, tokens de entrada y de salida, milisegundos);
     * la lista de pasos.

     Cada paso guarda:
     * su número y su tipo (modelo o herramienta);
     * el nombre de la herramienta y sus argumentos (recortados a 500 caracteres);
     * un resumen del resultado (tamaño, número de resultados, slugs, recortado a 500 caracteres);
     * su duración;
     * la decisión: el texto visible que el modelo dio para justificar el paso, recortado.

     No se guardan los posts completos (ya están en `posts`) ni el razonamiento interno del modelo. La traza se escribe paso a paso, así que una ejecución interrumpida queda visible hasta donde llegó.
   * **Retención:** 30 días, con un índice TTL sobre `expiresAt` creado de forma idempotente al arrancar. Una traza vieja no tiene valor: el post ya cambió.
   * **Logs:** una línea estructurada por paso en Cloud Logging (ejecución, paso, herramienta, modelo, latencia, tokens y resultado), **sin contenido ni key**, como ADR-021, punto 9.
   * **Admin:** el panel del agente muestra la traza como una línea de tiempo (cada herramienta, su tiempo y su decisión), el consumo frente al presupuesto y por qué terminó. Una lista muestra las últimas ejecuciones del post. En la primera versión la petición espera a que termine la ejecución, y el admin muestra la traza al final. La traza en vivo (*streaming*) es una fase posterior.
9. **Sin dependencias nuevas.** El SDK de Gemini (`google.golang.org/genai`) y el de MCP (`github.com/modelcontextprotocol/go-sdk`) ya están en `go.mod`. El orquestador vive en un paquete propio (`internal/agent`), depende de puertos y se prueba con un fake del modelo que reproduce guiones de llamadas a herramientas (ADR-015).

### Diagrama del ciclo

```mermaid
flowchart TD
  A["León: «Revisar con el agente»<br/>(cookie de sesión, rate limit, tope diario)"] --> B["Crear ejecución en agent_runs<br/>estado running, presupuesto inicial"]
  B --> C{"¿Cabe otra vuelta?<br/>vueltas, herramientas,<br/>tokens y tiempo"}
  C -- "sí" --> D["Llamar a Gemini con herramientas<br/>(modo AUTO, lista permitida)"]
  C -- "no" --> K["Turno de cierre sin herramientas<br/>(modo NONE)"]
  D --> E{"¿Respuesta?"}
  E -- "429" --> Q["Terminar: quota_exhausted<br/>(Retry-After en la traza)"]
  E -- "503 tras reintentos" --> U["Terminar: provider_unavailable"]
  E -- "pide herramientas" --> F{"Validar cada petición<br/>lista permitida, solo lectura,<br/>esquema, sin repetir"}
  F -- "inválida" --> G["Devolver error al modelo<br/>(cuenta como paso)"]
  F -- "válida" --> H["tools/call por MCP en memoria<br/>(find_related_posts, get_post,<br/>review_style_seo, propose_cover_idea)"]
  H --> I["Observación: resultado recortado<br/>como respuesta de función"]
  G --> J["Escribir paso en la traza<br/>sumar consumo"]
  I --> J
  J --> C
  E -- "respuesta final (JSON)" --> L["Validar propuesta<br/>tipos, slugs de herramientas,<br/>«antes» existe en el borrador"]
  K --> L
  L --> M["Guardar sugerencias y traza<br/>estado done o cut"]
  M --> N["Admin: traza y sugerencias"]
  N --> O{"León revisa cada sugerencia<br/>con el diff"}
  O -- "acepta" --> P["Aplicar con los endpoints de siempre<br/>(nada se publica solo)"]
  O -- "descarta" --> R["Sin cambios"]
```

## Consecuencias
* **Positivas:**
  * El MCP del blog deja de ser una isla. Las mismas herramientas sirven al agente del admin y a un cliente local como Claude Desktop.
  * El ciclo, los límites y la validación son código Go propio, con tests y fakes. León los puede leer de punta a punta.
  * La traza explica cada propuesta y mide el costo real de una ejecución.
  * Sin servicios, puertos ni dependencias nuevas, y sin superficie de escritura para el modelo.
* **Negativas:**
  * Una ejecución gasta varias llamadas donde el asistente gasta una, y compite por la misma cuota gratuita. Lo acotan el tope diario y el presupuesto por ejecución.
  * El agente es menos predecible que un workflow: dos ejecuciones sobre el mismo borrador pueden dar propuestas distintas. Lo compensan la traza, la validación y la revisión humana.
  * La petición puede durar hasta 120 s sin traza en vivo en la primera versión. La ruta necesita su propio `WriteTimeout`, como «mejorar redacción» en ADR-034.
  * El transporte MCP en memoria agrega una capa (serializar y deserializar) a llamadas que podrían ser directas. Se acepta para tener un solo catálogo de herramientas.
  * Una colección más en MongoDB, con TTL.
* **Seguimiento:**
  * Medir en la fase 4 el número de vueltas, los tokens y la calidad frente al workflow fijo, y ajustar el presupuesto o volver al workflow.
  * La escritura por MCP, el transporte HTTP o un agente que corra solo (por ejemplo, al publicar) necesitan un ADR nuevo.

## Tareas por fase
Tamaño: S (horas), M (1 a 3 días), L (más de 3 días).

**Fase 1: herramientas**
* BLOG-191 (M): `find_related_posts` en el servidor MCP (RAG con la búsqueda por texto como respaldo), con tests con fakes y disponible en `cmd/mcp`.
* BLOG-192 (M): `review_style_seo` determinista en el servidor MCP, con las reglas de estilo y SEO documentadas en `docs/` y tests por regla.
* BLOG-193 (S): `propose_cover_idea` en el servidor MCP, que reutiliza la idea de portada de ADR-026 sin generar la imagen.

**Fase 2: orquestador en la API**
* BLOG-194 (L): `internal/agent`: el ciclo con *tool calling* de Gemini, el cliente MCP en memoria, la validación de peticiones y de la propuesta, el presupuesto con el turno de cierre, un modelo por ejecución, `503` y `429`, y un fake del modelo con guiones. Tests de cada corte.
* BLOG-195 (M): trazas en `agent_runs` (paso a paso, recortes, índice TTL de 30 días idempotente) y logs por paso sin contenido.
* BLOG-196 (M): contrato y endpoints (lanzar una ejecución sobre un post, leer una ejecución, listar las del post) con ADR-010, `AGENT_ENABLED` apagado por defecto, rate limit y tope diario, `WriteTimeout` propio y flujo de Bruno.

**Fase 3: admin**
* BLOG-197 (M): panel «Agente editorial» en el editor: lanzar, esperar, ver la traza como línea de tiempo, el consumo frente al presupuesto y el estado final.
* BLOG-198 (M): aplicar o descartar cada sugerencia por separado con el diff de BLOG-185, sin guardar nada sin el clic de León.

**Fase 4: evaluación y producción**
* BLOG-199 (M): set de evaluación con posts de prueba (incluidos casos de prompt injection) y `make api-agent-eval` (gasta cuota; nunca en CI). Compara contra el workflow fijo y ajusta el presupuesto.
* BLOG-200 (S): runbook para encender `AGENT_ENABLED` en producción (lo hace León) y revisar los logs del primer día.

**Fase 5: opcional**
* BLOG-201 (M): traza en vivo en el admin (*streaming* de cada paso mientras corre la ejecución).
