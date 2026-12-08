# `llm-adapter` — Especificación

**Estado:** implementada, sin puntos abiertos. Las decisiones del 2026-12-04 y el ajuste de A9 del 2026-12-05 (4 slots, medido) están incorporados (índice en la §10).

Esta spec dice **qué** hace el servicio y cómo se verifica, no cómo se programa (eso va en `plan.md`). No repite los contratos: los referencia.

| Fuente | Qué toma esta spec de ahí |
|---|---|
| [ENUNCIADO](../docs/ENUNCIADO_PROYECTO_FINAL_TADW_2026.md) §2, §3, §5.2 | Arranque sin pasos manuales; redes con mínimo privilegio; el LLM es obligatorio para imputar ratings. |
| [REQUERIMIENTOS_FUNCIONALES.md](../docs/REQUERIMIENTOS_FUNCIONALES.md) | Rol del servicio (tabla de componentes) y RF-SAN-10. |
| [05-apis.md](../docs/contratos/05-apis.md) §5 | API `POST /v1/rating-inference` y variables `LLM_*`. |
| [03-convenciones.md](../docs/contratos/03-convenciones.md) | HTTP y `GET /health` (§4), errores (§4.1), configuración (§5), logs (§7), redes (§8), sin acceso a Mongo (§9). |
| [02-maquina-de-estados.md](../docs/contratos/02-maquina-de-estados.md) | V2: sin estado de error; quien llama reintenta. |
| [sanitizer/spec.md](../sanitizer/spec.md) §5.5 | Cómo lo usa el sanitizer: lotes de `LLM_BATCH_SIZE` reseñas, un solo intento por reseña (A7 de esa spec). |

---

## 1. Propósito y alcance

El `llm-adapter` es **el único componente que conoce el LLM**. Expone tareas de lenguaje por HTTP; hoy una sola: inferir la nota de 1 a 5 de una reseña a partir de su texto, con una justificación breve (RF-SAN-10). El sanitizer la usa durante el cold start para unas 2.100 reseñas.

Usa **solo un modelo local servido por Ollama dentro del compose** (A7). No hay proveedores remotos: no hacen falta API keys ni salida a internet mientras el sistema corre, y `docker compose up --build` funciona igual en la máquina del evaluador que en la del equipo (enunciado §2).

**No hace:**
- Acceder a Mongo ni a RabbitMQ (03 §9).
- Decidir sobre los datos: informa la nota o que no pudo resolver la reseña; qué hacer con eso lo decide el sanitizer (05 §5, 06 §3 regla 8).
- Reintentar contra el modelo: si el modelo no responde, contesta `503` y el que reintenta es quien lo llamó (02 V2).
- Guardar estado entre pedidos.
- Exponerse en el host ni exigir GPU.

---

## 2. Componentes, redes y configuración

| Componente | Rol | Redes |
|---|---|---|
| `llm-adapter` | Servicio HTTP en el puerto 8000. Valida pedidos, arma el pedido al modelo, valida la respuesta del modelo y contesta con el formato de 05 §5. | `app_net` (lo llama el sanitizer) y `llm_net` |
| `ollama` | Servicio nuevo del compose. Sirve el modelo local con la API compatible con OpenAI. Sin puertos en el host. | Solo `llm_net` |

**`llm_net`** es una red nueva e **interna**: solo la comparten `llm-adapter` y `ollama` (A7). Ninguno de los dos tiene salida a internet. La red `egress_net` de 03 §8 desaparece, porque ya nadie la necesita.

**Requisitos del modelo local:**
- **Sin pasos manuales:** el modelo queda disponible con `docker compose up --build`. Se descarga durante el build; al arrancar no se descarga nada, y por eso `ollama` no necesita internet.
- **Solo CPU:** tiene que cumplir los tiempos de la §6 sin GPU, porque no se sabe qué hardware tiene el evaluador. Usar una GPU es opcional y no puede ser requisito del compose principal (si el compose pide una GPU y la máquina no la tiene, no levanta).
- **El modelo se elige en el plan**, midiendo a los candidatos contra la §6 y la §7.

**Configuración** (05 §5, 03 §5):

| Variable | Valor por defecto en el compose | Uso |
|---|---|---|
| `LLM_PROVIDER` | `openai_compatible` (A6) | `openai_compatible` habla con el Ollama local; `fake` no usa modelo (§5). |
| `LLM_BASE_URL` | `http://ollama:11434/v1` | Dirección del Ollama del compose. |
| `LLM_MODEL` | El elegido en el plan (`qwen2.5:0.5b`) | Modelo que sirve Ollama. |
| `LLM_TIMEOUT_S` | `60` | Tiempo máximo de una llamada al modelo. |
| `LLM_ITEMS_PER_CALL` | `5` | Cuántas reseñas van en cada llamada al modelo. El adaptador reparte cada pedido en llamadas de este tamaño (A9). |
| `LLM_MAX_CONCURRENCY` | `4` | Cuántas llamadas al modelo puede haber en curso a la vez, **sumando todos los pedidos**. Es el mismo valor que los *slots* de Ollama (`OLLAMA_NUM_PARALLEL`): se define una sola vez en el compose y lo comparten los dos servicios (A9). |
| `LLM_BATCH_SIZE` | `20` | Cuántas reseñas puede traer un pedido como máximo. **Es la misma variable que usa el sanitizer para armar sus lotes:** se define una sola vez en el compose y la comparten los dos servicios, así que cambiarla es cambiar un número en un solo lugar. Entero mayor o igual que 1. |

**Pedidos concurrentes y reparto del lote (A9).** El servicio atiende varios pedidos a la vez, aunque hoy el sanitizer manda de a uno. Cada pedido se reparte en llamadas al modelo de `LLM_ITEMS_PER_CALL` reseñas, que se hacen en paralelo, y en ningún momento hay más de `LLM_MAX_CONCURRENCY` llamadas en curso entre todos los pedidos. Así el modelo nunca recibe más trabajo simultáneo del que puede atender, venga el paralelismo de un pedido grande o de varios pedidos juntos.

**Perfil de referencia "computadora normal" (A10).** Los valores por defecto se eligen para una máquina común, sin suponer hardware potente: **4 núcleos (8 hilos), 8 GB de RAM y sin GPU**. En las mediciones se simula con límites de recursos de Docker sobre la máquina del equipo.

Al arrancar se valida la configuración; un valor inválido termina el proceso con código 1 y un log `error` (por ejemplo, `LLM_PROVIDER` desconocido, `openai_compatible` sin `LLM_BASE_URL` o sin `LLM_MODEL`, o `LLM_BATCH_SIZE`, `LLM_ITEMS_PER_CALL` o `LLM_MAX_CONCURRENCY` que no son enteros positivos). `fake` se usa pisando `LLM_PROVIDER` desde el shell, para desarrollar.

---

## 3. Arranque y salud

| # | Escenario | Entonces |
|---|---|---|
| S1 | Configuración válida | Escucha en el puerto 8000 y loguea el proveedor, el modelo, `LLM_BATCH_SIZE`, `LLM_ITEMS_PER_CALL` y `LLM_MAX_CONCURRENCY`. |
| S2 | Configuración inválida | Log `error` nombrando la variable y termina con código 1. |
| S3 | Ollama todavía no responde (arranca o carga el modelo) | `GET /health` responde `200` igual; `POST /v1/rating-inference` responde `503 dependency_unavailable`. El servicio no termina. |
| S4 | `GET /health` en cualquier estado | `200 {"status": "ok"}`, sin consultar al modelo (03 §4). |

---

## 4. `POST /v1/rating-inference`

### 4.1 Pedido

Formato de 05 §5. Es inválido, y se responde `400 invalid_request` con `details` diciendo qué falló (03 §4.1), si:
- el cuerpo no es un objeto JSON con una lista `items`;
- `items` está vacía o tiene más de `LLM_BATCH_SIZE` elementos;
- algún ítem no tiene `id` string no vacío, o `text` string con contenido después de `trim`;
- hay dos ítems con el mismo `id`.

Los campos que no están en el contrato se ignoran. Un `text` de más de 2.000 caracteres (el máximo de una reseña nueva, RF-BE-04) se recorta antes de mandarlo al modelo.

### 4.2 Respuesta

`200` con **exactamente un ítem por cada `id` pedido**, en el mismo orden del pedido, sin `id` de más ni de menos. Cada ítem es una de estas dos formas:

| Resultado | Forma |
|---|---|
| Nota válida | `{"id", "rating": <entero 1..5>, "justification": <texto de 1 a 300 caracteres>, "error": null}` |
| El modelo no la resolvió | `{"id", "rating": null, "justification": null, "error": "invalid_output"}` |

La justificación es breve y dice por qué esa nota (por ejemplo, "Praises the script and the performances."). **Se le pide al modelo remoto (Gemini) que la escriba en inglés, como todos los textos que se guardan en los datos, pero el idioma no se valida** (A5): detectar el idioma de un texto de pocas palabras no es confiable. **Al modelo local no se le pide justificación** (A20): las reseñas que resuelve llevan el texto fijo "Rating inferred by local model based on review tone; without justification.", que cumple esta misma forma.

### 4.3 Qué hace el adaptador con la respuesta del modelo

Un ítem vuelve con `invalid_output` si, en la respuesta del modelo:
- no aparece;
- su nota no es un entero JSON entre 1 y 5 (un `"4"` en texto, un `4.5`, un `7` o un booleano no valen);
- su justificación no es un texto, o queda vacía después de `trim`.

**Una justificación de más de 300 caracteres no invalida el ítem (A4):** se recorta en el último espacio antes del carácter 300 (o justo en el 300 si no hay espacios) y el ítem vuelve válido. Igual se le pide al modelo una justificación corta, así que debería pasar poco.

Si la respuesta de una llamada al modelo no se puede interpretar (no es JSON, o no tiene la forma pedida), **todos los ítems de esa llamada** vuelven con `invalid_output`; los de las otras llamadas del mismo pedido no se ven afectados. Es una falla del modelo, no de disponibilidad: se responde `200`, no `503`.

### 4.4 Errores

| Situación | Respuesta |
|---|---|
| En cualquiera de las llamadas de un pedido, el modelo no responde dentro de `LLM_TIMEOUT_S`, rechaza la conexión o responde un error 5xx | El pedido completo responde `503 dependency_unavailable` con `Retry-After` (03 §4.1). |
| Ollama rechaza el pedido por configuración (por ejemplo, el modelo configurado no existe) | `500 internal_error` y log `error`: es un problema de configuración que hay que ver, no algo que se arregle reintentando. |
| Pedido inválido (§4.1) | `400 invalid_request`. |

**`invalid_output` no es nunca falta de disponibilidad.** Un ítem vuelve con `invalid_output` solo si un modelo respondió y su salida no sirve (§4.3). Si para algún ítem no queda ningún modelo que pueda responder, el pedido completo es `503`, aunque los demás ítems ya estén resueltos. Esto incluye al modelo local cuando, con el modelo remoto activo, tiene que resolver los ítems que el remoto dejó inválidos ([cambio 01](cambios/01-gemini-con-respaldo-local/spec.md), G6). El motivo: el sanitizer elimina las reseñas con `invalid_output` y reintenta los `503` (06 §3, regla 8), así que una caída momentánea del modelo no puede borrar reseñas.

### 4.5 Casos

| # | Caso | Resultado |
|---|---|---|
| I1 | 3 reseñas; el modelo responde bien las 3 | `200`, 3 ítems válidos, en el orden del pedido. |
| I2 | El modelo responde `rating: 7` para una | Esa vuelve con `invalid_output`; las otras, válidas. |
| I3 | El modelo responde `rating: "4"` (texto) | `invalid_output`. |
| I4 | El modelo omite una de las reseñas | Esa vuelve con `invalid_output`; las demás, normales. |
| I5 | El modelo agrega un ítem que no se pidió | Se ignora. |
| I6 | El modelo devuelve una justificación vacía | `invalid_output`. |
| I7 | El modelo devuelve una justificación de 400 caracteres | Se recorta a 300 o menos, en el último espacio; el ítem es válido. |
| I8 | La respuesta del modelo no es JSON | `200` con todos los ítems en `invalid_output`. |
| I9 | El modelo tarda más que `LLM_TIMEOUT_S` | `503 dependency_unavailable` con `Retry-After`. |
| I10 | Ollama no está levantado | `503 dependency_unavailable`. |
| I11 | El modelo configurado no existe en Ollama | `500 internal_error`. |
| I12 | `items` vacía, con más de `LLM_BATCH_SIZE` ítems, con un `id` repetido o con un `text` vacío | `400 invalid_request` con el detalle. |
| I13 | Un `text` de 5.000 caracteres | Se recorta a 2.000 antes de mandarlo al modelo; el ítem se resuelve normalmente. |
| I14 | `LLM_BATCH_SIZE=5` y un pedido de 5 ítems; después uno de 6 | El de 5 se resuelve; el de 6 es `400`. |
| I15 | Pedido de 20 con `LLM_ITEMS_PER_CALL=5`; la respuesta de una de las 4 llamadas no es JSON | Esas 5 reseñas vuelven con `invalid_output`; las otras 15 se resuelven. |
| I16 | Dos pedidos de 20 al mismo tiempo, con `LLM_MAX_CONCURRENCY=2` | Los dos se resuelven, y en ningún momento hay más de 2 llamadas al modelo en curso. |
| I17 | Pedido de 20; una de sus llamadas pasa `LLM_TIMEOUT_S` | El pedido completo responde `503`. |

---

## 5. Proveedores

| `LLM_PROVIDER` | Comportamiento |
|---|---|
| `openai_compatible` | Llama a `{LLM_BASE_URL}/chat/completions` del Ollama local con `LLM_MODEL` y pide una respuesta JSON con la forma de la §4.3. Es el valor por defecto en el compose (A6). |
| `fake` | No llama a ningún modelo. La nota es determinista a partir del `id` (la misma nota para el mismo `id`) y la justificación es un texto fijo que dice que viene del proveedor `fake`. Sirve para desarrollar y para los tests de otros servicios. |

Los dos cumplen la §4 entera: un proveedor nunca puede devolver una respuesta que no pase la validación.

---

## 6. Rendimiento

Carga de referencia: el dataset tiene 2.139 reseñas con nota inválida y texto útil; el sanitizer manda 2.129, porque las fases anteriores borran 10 (medido en la prueba de punta a punta). Los requisitos usan 2.139, que es un poco más exigente. Van de a un pedido por vez, en lotes de `LLM_BATCH_SIZE` (con 20, unos 107 pedidos). Los comentarios tienen en promedio 143 caracteres (máximo 212).

| # | Requisito |
|---|---|
| R1 | Las 2.139 reseñas se resuelven en **15 minutos o menos usando solo CPU** (A1). La máquina de referencia es la del equipo (Ryzen 7 7435HS, 16 hilos), con la GPU desactivada para el servicio. |
| R2 | Con el `LLM_BATCH_SIZE` por defecto, ningún pedido tarda más que la mitad de `LLM_TIMEOUT_S`, **incluido el primero**, que puede tener que cargar el modelo en memoria. Si se cambia el tamaño del lote, hay que revisar que siga valiendo. |
| R3 | El contenedor de Ollama usa como máximo 3 GB de RAM con el modelo elegido. |
| R4 | En el perfil "computadora normal" (A10) se cumplen R2 y R3 con los valores por defecto, y el tiempo total de las 2.139 reseñas se mide e informa. |

El valor por defecto de `LLM_BATCH_SIZE` se revisa en el plan, junto con la elección del modelo: el tamaño del lote cambia cuánto se tarda por pedido y en total.

---

## 7. Calidad mínima

La calidad del análisis no es prioridad, pero hay dos mínimos: uno porque cada salida inválida le cuesta una reseña al sanitizer, y otro para que la nota no sea arbitraria.

| # | Requisito |
|---|---|
| Q1 | Sobre una muestra de 200 reseñas reales del dataset, al menos el **98 %** de los ítems vuelve válido (A2). |
| Q2 | Sobre 200 reseñas del dataset que **sí** tienen nota válida, la nota inferida está a 1 punto o menos de la real en al menos el **60 %** de los casos (A3). |
| Q3 | La medición de Q2 informa siempre, además, el porcentaje de acierto exacto y el error absoluto medio, para conocer la calidad del modelo aunque no sea un requisito. |

---

## 8. Logs

Una línea JSON por evento (03 §7), con `ts`, `level`, `service: "llm-adapter"` y `msg`. Como mínimo:
- `info`: arranque (proveedor, modelo y `LLM_BATCH_SIZE`) y, por cada pedido, la cantidad de ítems, cuántos vinieron inválidos, cuántas justificaciones se recortaron y cuánto tardó;
- `warn`: cada `503` (modelo que no responde) y cada respuesta del modelo que no se pudo interpretar;
- `error`: configuración inválida y los `500`.

No se loguean los textos de las reseñas.

---

## 9. Fuera de alcance

- **Proveedores remotos** (APIs externas): solo hay modelo local (A7).
- Las funciones opcionales con LLM (traducción y chat, RF-LLM-01 y RF-LLM-02). Si se hacen, son endpoints nuevos con su propia spec.
- Reintentar dentro del adaptador cuando el modelo falla o devuelve algo inválido: reintenta el sanitizer, y solo ante `503`.
- Autenticación del endpoint: es interno y solo es alcanzable desde las redes del compose.
- Defenderse de *prompt injection* en el texto de las reseñas. No es un requisito del enunciado (DECISIONES_ARQUITECTURA.md).
- Que la nota inferida sea "correcta" más allá de Q2.

---

## 10. Decisiones

| # | Tema | Decisión | Sección | En los contratos |
|---|---|---|---|---|
| A1 | Tiempo máximo con CPU | 15 minutos para las 2.139 reseñas. | §6 | — |
| A2 | Mínimo de salidas válidas | 98 % en una muestra de 200 reseñas reales. | §7 | — |
| A3 | Coherencia de la nota | A 1 punto o menos de la real en el 60 % de 200 reseñas con nota; se informa también el acierto exacto y el error absoluto medio. | §7 | — |
| A4 | Justificación de más de 300 caracteres | Se recorta en el último espacio y el ítem es válido. | §4.3 | 05 §5 |
| A5 | Idioma de la justificación | Se pide en inglés, como todos los textos de los datos, pero no se valida. | §4.2 | 05 §5 |
| A20 | Justificación del modelo local | No se le pide: copiaba la reseña en inglés en el 75 % de los casos y era más de la mitad del tiempo de cada llamada. El adaptador pone un texto fijo ([INFORME_JUSTIFICACION.md](INFORME_JUSTIFICACION.md) §7). | §4.2 | 05 §5 |
| A6 | Proveedor por defecto | El compose usa el Ollama local; `fake` solo pisando la variable. | §2, §5 | Compose |
| A7 | Solo modelo local | Sin proveedores remotos, sin API keys y sin salida a internet. Red interna `llm_net` para `llm-adapter` y `ollama`; `egress_net` desaparece. | §1, §2 | 05 §5, 03 §8, compose |
| A8 | Tamaño del lote configurable | `LLM_BATCH_SIZE` se define una sola vez en el compose y la usan el sanitizer (tamaño de sus lotes) y el adaptador (máximo que acepta). Sin el tope fijo de 20. | §2, §4.1 | 05 §5, compose; sanitizer |
| A9 | Pedidos concurrentes y reparto del lote | Se atienden pedidos concurrentes. Cada pedido se reparte en llamadas de `LLM_ITEMS_PER_CALL` reseñas (5), con un límite global de `LLM_MAX_CONCURRENCY` llamadas en curso (4, igual a los slots de Ollama; medido en el benchmark del plan). Una respuesta rota afecta solo a su llamada. | §2, §4.3, §4.4 | Compose |
| A10 | Perfil de referencia | Los valores por defecto se eligen para una computadora normal: 4 núcleos (8 hilos), 8 GB de RAM y sin GPU. | §2, §6 | — |

## 11. Trazabilidad

| Requisito | Dónde |
|---|---|
| Enunciado §2 (sin pasos manuales) | §1, §2 (modelo incluido en el build), A6 |
| Enunciado §3 (mínimo privilegio en las redes) | §2, A7 |
| Enunciado §5.2 (LLM obligatorio para imputar ratings) | §1, §4, A6 |
| RF-SAN-10 (nota 1..5 y justificación, validación estricta del rango) | §4.2, §4.3 |
| 05 §5 (API y configuración) | §2, §4, §5 |
| 03 §4, §4.1, §5, §7, §8, §9 | §3, §4.4, §2, §8, A7, §1 |
| 02 V2 (sin estado de error) | §1, §4.4 |
