# `sanitizer` — Especificación

**Estado:** borrador, sin puntos abiertos. Las decisiones del 2026-12-04 están incorporadas acá y en los contratos (índice en la §11). A15 y A16 cambiaron la regla de fechas futuras y sacaron del alcance la curación interrumpida.

Esta spec dice **qué** hace el servicio y cómo se verifica, no cómo se programa (eso va en `plan.md`). No repite los contratos: los referencia.

| Fuente | Qué toma esta spec de ahí |
|---|---|
| [REQUERIMIENTOS_FUNCIONALES.md](../docs/REQUERIMIENTOS_FUNCIONALES.md) §2.5 | RF-SAN-01 a RF-SAN-13 y sus criterios de aceptación. |
| [01-modelo-canonico.md](../docs/contratos/01-modelo-canonico.md) | Forma final de los datos (§3), registro de auditoría y taxonomía (§3.4), índices y validador (§6), decisiones D1–D10. |
| [02-maquina-de-estados.md](../docs/contratos/02-maquina-de-estados.md) | Marca de curación (§5), comportamiento al arrancar (§6), sin estado de error (V2). |
| [03-convenciones.md](../docs/contratos/03-convenciones.md) | Configuración (§5), reintentos (§6), logs (§7), accesos a Mongo (§9). |
| [04-mensajes.md](../docs/contratos/04-mensajes.md) | Mensajes `system.state` (§5.1) y `curation.change_applied` (§5.3). |
| [05-apis.md](../docs/contratos/05-apis.md) §5 | API de `llm-adapter`. |
| [06-reglas-de-curacion.md](../docs/contratos/06-reglas-de-curacion.md) | Reglas de normalización compartidas (§2), reglas exclusivas del sanitizer (§3) y esquema del validador (§3.1). |

---

## 1. Propósito y alcance

El `sanitizer` es un worker sin HTTP que corre una vez por arranque del sistema. Si la base no está curada, lleva `movies` y `reviews` del estado crudo del dataset a la forma del modelo canónico, publica un registro de auditoría por cada cambio, anuncia el progreso en `system.state` y termina. Si ya está curada, termina sin hacer nada.

**No hace:**
- Exponer HTTP ni `GET /health` (no es un servicio HTTP).
- Leer el stream `system.state`: decide solo con la marca de curación.
- Escribir `audit_records`: eso es del `auditor`, que consume sus mensajes.
- Hablar con el LLM directamente: solo con `llm-adapter`.
- Escribir en Mongo después de terminar: a partir de ahí `reviews` es de `catalog-api` y `movies` es de solo lectura (D10).
- Correr con más de una instancia a la vez.

## 2. Entradas, salidas y dependencias

| Dependencia | Uso |
|---|---|
| Mongo (`peliculas-proyectos`) | Lee y escribe `movies`, `reviews` y `curation`; crea índices y aplica el validador (`createIndex`, `collMod`). Nada más (03 §9). |
| RabbitMQ | Publica en el stream `system.state` (exchange por defecto) y en el exchange `curation` con routing key `curation.change_applied`. Siempre con *publisher confirms*. No declara topología (04 §2). |
| `llm-adapter` | `POST /v1/rating-inference`, lotes de hasta `LLM_BATCH_SIZE` reseñas (05 §5). |

**Configuración** (variables de entorno, 03 §5). Ya están en el compose: `MONGO_URI`, `MONGO_TIMEOUT_S`, `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `LLM_ADAPTER_URL`, `LLM_ADAPTER_TIMEOUT_S`, `LLM_ADAPTER_RETRY_S` (espera fija entre reintentos ante un `503` del adaptador, 5 s; A17), `RETRY_MAX_BACKOFF_S` y `LLM_BATCH_SIZE`, cuántas reseñas van en cada pedido a `llm-adapter`. Esta última se define una sola vez en el compose y la comparte el adaptador, que la usa como máximo por pedido.

---

## 3. Ciclo de vida (RF-SAN-01, RF-SAN-12)

Sigue a 02 §6:

```text
si existe la marca en curation:  terminar con código 0                  # warm start
si no:
    fijar el momento de referencia: el instante UTC actual, en milisegundos
    publicar curation_started (con confirmación)                         # T1
    fases F1 a F9 (§5)
    publicar curation_finished y esperar la confirmación                 # T2
    guardar la marca { "_id": "current", "finished_at": <ahora> }
    terminar con código 0
```

**Momento de referencia.** Es el instante en que arranca la curación, y es el mismo para todas las fases. F7 toma de ahí el año máximo de `year` (06 §2.2), y F4 y F8 lo usan para ajustar las fechas futuras (A15).

| # | Escenario | Dado | Entonces |
|---|---|---|---|
| C1 | Warm start | Existe la marca. | No publica nada (ni estado ni auditoría), no llama a `llm-adapter`, no escribe en Mongo y termina con código 0. |
| C2 | Cold start | Base recién cargada, sin marca. | Publica `curation_started`; corre F1–F9; publica `curation_finished` y, **recién con la confirmación del broker**, guarda la marca; termina con código 0. |
| C5 | Mongo o RabbitMQ no responden | — | Reintenta con backoff exponencial con tope (03 §6). No termina ni publica nada mientras tanto. |
| C6 | `llm-adapter` no responde o responde 503 | En F5. | Reenvía **el mismo lote** sin límite de tiempo (V2): ante un `503`, cada `LLM_ADAPTER_RETRY_S` (5 s, A17); ante un timeout o un error de red, con backoff exponencial con tope (03 §6). El lote no avanza ni se descarta, y el estado sigue en `curation_started`. |
| C7 | Error inesperado (bug, invariante rota) | — | Log `error` y termina con código distinto de 0. `restart: on-failure` lo vuelve a lanzar, pero retomar una curación cortada está fuera de alcance (§9): se arranca de cero con `docker compose down -v`. |

C3 (curación interrumpida) y C4 (corte entre `curation_finished` y la marca) se eliminaron con A16. Los demás escenarios conservan su número, que es el que usan los tests.

---

## 4. Propiedades transversales

Valen para todas las fases y son verificables con tests. P1 y P5 se eliminaron con A16; las demás conservan su número.

- **P2 — Publicar antes de aplicar** (04 §5.3). Ningún cambio llega a Mongo antes de que el broker confirme su registro. Se puede trabajar por lotes (publicar N registros, esperar las N confirmaciones, aplicar los N cambios).
- **P3 — Un registro por cambio real.** Hay registro solo si el valor guardado cambia (en valor o en tipo BSON, A10) o el documento se elimina. Un valor que era `null` y sigue `null` no genera registro. Como `record_id` se calcula con `(collection, document_id, field, category)` (04 §5.3), **cada combinación puede aparecer a lo sumo una vez**: ninguna regla puede cambiar dos veces el mismo campo con la misma categoría (ver F5).
- **P4 — No se toca lo que se va a borrar.** Un documento eliminado tiene un único registro, el de su eliminación, y su `before` es el documento tal como estaba en el dataset. Para eso todas las fases que pueden eliminar (F1–F6) corren antes que las que solo normalizan (F7, F8), y las decisiones que dependen de valores normalizados (por ejemplo, comparar fechas en F4) los calculan en memoria sin guardarlos. F6 elimina películas pero nunca reseñas.
- **P6 — Reglas compartidas.** Las funciones de normalización pasan el 100 % de [normalization-test-cases.json](../docs/contratos/normalization-test-cases.json), con el año de referencia inyectado. En producción es el año del momento de referencia (§3).
- **P7 — Registros completos.** Cada registro tiene los campos de 01 §3.4. `source = llm` si y solo si el cambio lo decidió el LLM, y en ese caso `justification` es la que devolvió `llm-adapter` y `llm_input` el texto que se le mandó (el `comment` de la reseña); si no, `justification` y `llm_input` son `null`. `before` y `after` usan las reglas de JSON (fechas ISO, IDs en hex). El `before` de un documento eliminado es el documento completo, **incluido `user_email`** en las reseñas: `/audit` es una vista de administración (A14).

---

## 5. Fases

El orden importa: cambia qué registros existen y cuántas llamadas al LLM se hacen.

| Fase | Qué hace | RF | Por qué en este lugar |
|---|---|---|---|
| F1 | Elimina reseñas de usuarios inválidos | 13 | No depende de nada y achica todo lo que sigue. |
| F2 | Elimina películas sin título | — (01 §3.1) | Antes de F3, para que sus reseñas se eliminen como huérfanas sin haber sido tocadas (P4). |
| F3 | Elimina reseñas huérfanas | 08 | Antes de comparar votos y de llamar al LLM, para no trabajar sobre reseñas que se borran. |
| F4 | Resuelve votos duplicados | 09 | Agrupa por película **canónica**, así que detecta también las colisiones que aparecerían al reasignar. |
| F5 | Imputa ratings con el LLM | 10, 13 | Después de las demás eliminaciones de reseñas, para no gastar llamadas en reseñas que se borran. Antes de F6 y F8 porque en esta fase el sanitizer elimina las reseñas que el LLM no pudo resolver (A7), y una reseña eliminada no puede tener cambios previos (P4). |
| F6 | Deduplica películas | 02 | Consolida, reasigna y elimina copias. No elimina reseñas. |
| F7 | Normaliza campos de `movies` | 03, 04, 05, 13 | Sobre las películas que sobreviven. |
| F8 | Normaliza campos de `reviews` y limpia comentarios basura | 06, 07, 13 | Sobre las reseñas que sobreviven. |
| F9 | Crea índices únicos y aplica el validador | 12 | Con los duplicados ya resueltos. |

Todas las fases publican sus registros con `source = rule`, salvo las imputaciones de F5 (`llm`).

### 5.1 F1 — Reseñas de usuarios inválidos (RF-SAN-13, D5, A12)

- **Detecta:** reseñas cuyo `user_id` no es un string entre `usr_0001` y `usr_2000`, el universo de usuarios que fija el enunciado. Incluye las anónimas (`"usr_0000"` y `""`) y cualquier otro ID fuera de rango, que se trata igual que un anónimo (A12). En el dataset solo hay anónimas.
- **Hace:** las elimina.
- **Registro:** `anonymous_review` · `deleted` · `field: null` · `before`: documento completo · `after: null`.

| Caso | Entrada | Resultado |
|---|---|---|
| F1.1 | `user_id: "usr_0000"` | Eliminada, un registro. |
| F1.2 | `user_id: ""` | Eliminada, un registro. |
| F1.3 | `user_id: "usr_4000"` | Eliminada, un registro. |
| F1.4 | `user_id: "usr_0001"` | Sin cambios. |

### 5.2 F2 — Películas sin título (A13)

- **Detecta:** películas cuyo `title` normalizado (06 §2.1) es `null` **y que no tienen otra copia con el mismo `imdb.id` que sí tenga título**. Si alguna copia tiene título, la película no se elimina acá: la resuelve F6 (si es la canónica, recibe el título de la copia; si no, se elimina como copia).
- **Hace:** las elimina. Sus reseñas quedan huérfanas y las elimina F3.
- **Registro:** `missing_title` (categoría nueva) · `deleted` · `collection: movies` · `field: null` · `before`: documento completo.
- En el dataset hay 0 casos.

| Caso | Entrada | Resultado |
|---|---|---|
| F2.1 | M1 con `title: "   "`, sin copias, con 3 reseñas | M1 eliminada (un registro); en F3 sus 3 reseñas se eliminan como `orphan_review`. |
| F2.2 | Canónica M1 con `title: ""`; copia M2 con `title: "Heat"` | No se elimina. F6 completa el título de M1 con `"Heat"`. |
| F2.3 | Canónica M1 con título; copia M2 con `title: null` | No se elimina en F2. F6 elimina M2 como copia. |
| F2.4 | Grupo M1, M2 sin título en ninguna copia | Se eliminan las dos, un registro `missing_title` cada una. |

### 5.3 F3 — Reseñas huérfanas (RF-SAN-08)

- **Detecta:** reseñas cuyo `movie_id` no existe en `movies`, incluidas las de películas eliminadas en F2.
- **Hace:** las elimina.
- **Registro:** `orphan_review` · `deleted` · `field: null` · `before`: documento completo.
- RF-SAN-08 pide eliminarlas "tras resolver deduplicaciones" para garantizar la integridad. Acá van antes porque F6 reasigna las reseñas antes de borrar cada copia, así que nunca crea huérfanas; la postcondición 7 verifica la integridad al final.

| Caso | Entrada | Resultado |
|---|---|---|
| F3.1 | `movie_id` inexistente | Eliminada, un registro. |
| F3.2 | `movie_id` de una copia duplicada (existe) | No es huérfana: la reasigna F6. |
| F3.3 | `movie_id` de una película eliminada en F2 | Eliminada, un registro. |

### 5.4 F4 — Votos duplicados (RF-SAN-09, A5)

- **Detecta:** grupos de dos o más reseñas con el mismo `user_id` y la misma **película canónica**: la que conservará F6, es decir, la de menor `_id` entre las que comparten `imdb.id` (A1). Así se detectan también las colisiones que crearía la reasignación: en el dataset son 23 grupos nuevos, además de los crudos.
- **Hace:** en cada grupo conserva una reseña y elimina las demás. La que queda se elige con estos criterios, en orden (A5):
  1. `date` más reciente, comparando las fechas normalizadas en memoria con 06 §2.9 y ajustadas al momento de referencia (A15). Una fecha irrecuperable pierde contra cualquier fecha válida.
  2. La que tiene `rating` válido después de 06 §2.8, sobre la que necesitaría el LLM.
  3. La que tiene un comentario que no es basura (§5.8).
  4. Mayor `_id`.
- **Registro (por cada eliminada):** `duplicate_vote` · `deleted` · `field: null` · `before`: documento completo.
- En el dataset hay 471 grupos (470 de 2 reseñas y 1 de 3) y 472 eliminaciones. En 4 grupos todas las fechas son irrecuperables y en otros 4 coinciden, así que la fecha sola no alcanza.

| Caso | Entrada | Resultado |
|---|---|---|
| F4.1 | A: `date` 2024-01-10; B: `date` 2024-03-02 | Queda B; A eliminada. |
| F4.2 | A: `date` `"yesterday"`; B: `date` 2023-05-01 | Queda B. |
| F4.3 | A y B con la misma fecha; A con `rating: null`, B con `rating: 4` | Queda B. |
| F4.4 | A y B con la misma fecha y rating válido; A con `comment: "ok"` | Queda B. |
| F4.5 | Todo igual salvo el `_id` | Queda la de mayor `_id`. |
| F4.6 | A sobre la canónica M1; B sobre la copia M2 del mismo `imdb.id` | Mismo grupo. Si queda B, F6 la reasigna a M1. |
| F4.7 | Grupo de 3 | Queda 1; 2 registros. |
| F4.8 | A y B con fechas futuras distintas; A con `rating: null` | Las dos cuentan como el momento de referencia: empatan en fecha y queda B (criterio 2). |

### 5.5 F5 — Imputación con el LLM (RF-SAN-10, RF-SAN-13, A4, A7)

- **Detecta:** reseñas cuyo `rating`, evaluado en memoria con 06 §2.8, no es un entero de 1 a 5:
  - `null` o ausente → `missing_rating` (928 en el dataset);
  - entero fuera de rango o string inválido → `rating_out_of_range` (1.211 en el dataset: `10`, `-1`, `999`, `100`, `0`, `6`). Todos van al LLM, sin reescalar (A4).
- Un string válido (`"4"`) no necesita el LLM: lo convierte F8.
- **Hace:** pide la nota a `llm-adapter` con el texto de `comment` y guarda `rating` y `rating_source: "llm"`.
- **Registro de imputación:** la categoría · `imputed` · `field: "rating"` · `before`: el valor original (`null`, `999`…) · `after`: la nota · `source: llm` · `justification`: la del adaptador · `llm_input`: el `comment` que se le mandó, para que en `/audit` se pueda juzgar la nota. El mismo registro cubre el cambio de `rating_source` (A2).
- **Un solo paso.** El rating fuera de rango **no** se guarda primero como `null`: eso daría dos registros con el mismo `(collection, document_id, field, category)` y por lo tanto el mismo `record_id`, y el auditor descartaría el segundo (P3).

**Reseñas que no se pueden imputar (A7).** `llm-adapter` no decide nada sobre los datos: devuelve una nota o informa que no pudo resolver la reseña. Es el sanitizer el que, al leer ese resultado, decide eliminarla. Se hace **un solo intento** por reseña, y el sanitizer elimina la reseña si:
- el adaptador responde `error: "invalid_output"` para ella;
- falta en la respuesta;
- la respuesta trae un `rating` que no es un entero de 1 a 5, o no trae `justification` (el adaptador no debería hacerlo, pero el sanitizer lo valida igual: sin justificación no hay registro válido, P7);
- no tiene texto útil: `comment` nulo, ausente o basura según §5.8. En ese caso no se envía al LLM (0 casos en el dataset).

El registro es la misma categoría · `deleted` · `field: null` · `before`: documento completo · `source: rule`. Con un solo intento, cada salida inválida del modelo es una reseña menos; la cantidad queda a la vista en `/audit`.

**Llamadas a `llm-adapter`:**
- Lotes de `LLM_BATCH_SIZE` reseñas (`id` = ID de la reseña, `text` = `comment`).
- Respuesta `200`: cada ítem se procesa por separado, según lo anterior.
- `503`: ningún modelo está disponible. Se reenvía **el mismo lote** cada `LLM_ADAPTER_RETRY_S` (5 s), sin límite y sin que cuente como intento (V2, A17): el lote no avanza ni se descarta ninguna de sus reseñas hasta que el adaptador lo resuelva. Que el adaptador no esté disponible no es una salida inválida.
- Timeout o error de red: también se reenvía el mismo lote sin límite, pero con backoff exponencial con tope (03 §6).
- Otro status (por ejemplo, `400`): es un bug; se aplica C7.

| Caso | Entrada | Resultado |
|---|---|---|
| F5.1 | `rating: null`; el adaptador responde 4 | `rating: 4`, `rating_source: "llm"`, un registro `missing_rating`/`imputed`. |
| F5.2 | `rating: 999`; responde 2 | `rating: 2`, un registro `rating_out_of_range`/`imputed` con `before: 999`. |
| F5.3 | `rating: null`; responde `invalid_output` | Reseña eliminada, un registro `missing_rating`/`deleted`. No se reintenta. |
| F5.4 | La reseña falta en la respuesta | Igual que F5.3. |
| F5.5 | El adaptador responde `rating: 7` (o sin `justification`) | Igual que F5.3. |
| F5.6 | `rating: 6`, `comment: "..."` | Se elimina sin llamar al LLM, un registro `rating_out_of_range`/`deleted`. |
| F5.7 | El adaptador responde 503 durante 10 minutos | Reenvía el mismo lote cada 5 s (unos 120 intentos, un `warn` por cada uno), sin pasar al siguiente ni eliminar reseñas; el estado sigue en `curation_started`. Al final, el resultado es el mismo que sin la demora. |
| F5.9 | `rating: "4"` | No se envía; la convierte F8. |

### 5.6 F6 — Películas duplicadas (RF-SAN-02, A1, A2)

- **Detecta:** grupos de películas con el mismo `imdb.id` (651 grupos, 697 copias de más). Nunca por título y año: hay 23 homónimos reales (01 anexo A).
- **Hace**, por grupo:
  1. **Canónica:** la de menor `_id`.
  2. **Huecos:** para cada campo cuyo valor normalizado en la canónica es `null` o `[]`, toma el primer valor normalizado no vacío de las otras copias, en orden de `_id`. Así se cumple "preservar la información más completa" (RF-SAN-02).
  3. **Conflictos** (dos valores no vacíos distintos): gana la canónica. Después de normalizar, 559 de 651 grupos tienen alguno, sobre todo en `imdb.votes` (555 grupos).
  4. Reasigna a la canónica las reseñas de las copias.
  5. Elimina las copias. Una copia se elimina solo cuando ya no le quedan reseñas.
- **Registros:**
  - Por cada campo completado en la canónica: `duplicate_movie` · `merged` · `collection: movies` · `document_id`: la canónica · `field`: el campo · `before`: el valor crudo de la canónica · `after`: el valor tomado de la copia (A2).
  - Por cada reseña reasignada: `duplicate_movie` · `reassigned` · `collection: reviews` · `field: "movie_id"` · `before`: ID de la copia · `after`: ID de la canónica.
  - Por cada copia eliminada: `duplicate_movie` · `merged` · `collection: movies` · `field: null` · `before`: documento completo · `after`: ID de la canónica (01 §3.4).

| Caso | Entrada | Resultado |
|---|---|---|
| F6.1 | M1 (menor `_id`) y M2 con el mismo `imdb.id`; R1 apunta a M2 | R1 → M1 (registro `reassigned`); M2 eliminada (registro `merged`). |
| F6.2 | M1 sin `fullplot`; M2 con `fullplot` | M1 queda con el `fullplot` de M2; registro `merged` con `field: "fullplot"`. |
| F6.3 | M1 `runtime: null`; M2 `runtime: "1h 30m"` | M1 queda con `runtime: 90` (valor normalizado de M2); registro `merged` con `field: "runtime"`. |
| F6.4 | M1 `imdb.votes: 3760`; M2 `imdb.votes: 3758` | M1 conserva 3760; sin registro por ese campo. |
| F6.5 | M1 `title: "communion"`; M2 `title: "Communion"` | M1 conserva `"communion"`. |
| F6.6 | Grupo sin reseñas (116 en el dataset) | Solo registros `merged`. |

### 5.7 F7 — Normalización de `movies` (RF-SAN-03, 04, 05, 13, A10)

Aplica a cada película que sobrevivió las reglas de 06 §2.1 a §2.6 y guarda el resultado si cambia.

| Campo | Regla | `category` |
|---|---|---|
| `title` | 06 §2.1 | `title_whitespace` |
| `year` | 06 §2.2 (incluida la recuperación desde `released`) | `invalid_year` |
| `runtime` | 06 §2.3 | `invalid_runtime` |
| `genres` | 06 §2.4 (si falta, se guarda `[]`) | `malformed_genres` |
| `imdb.rating` | 06 §2.5, guardado siempre como `double` (A10) | `invalid_imdb_rating` |
| `imdb.votes` | 06 §2.6 | `invalid_imdb_votes` |

- **Registro:** la categoría de la tabla · `normalized` · `field`: el campo (`"imdb.rating"` con punto) · `before`/`after`: valor crudo y normalizado.
- **Campos ausentes (A9):** no se materializan. Si a una película le falta `cast`, `fullplot`, `runtime` u otro campo, sigue sin tenerlo (06 §2.7). La única excepción es `genres`: si falta se guarda `[]`, con un registro `malformed_genres` con `before: null` (43 películas en el dataset).
- **`imdb.rating` entero en rango (A10):** un `7` guardado como `int` se convierte a `double` `7.0` y genera registro, aunque el valor numérico no cambie (1.892 películas en el dataset). El `double` tiene que escribirse de forma explícita: algunos drivers (por ejemplo, el de Node.js) guardan `7.0` como `int` si no se indica el tipo. Además, si algún servicio serializa los números sin distinguir enteros de decimales (como JavaScript), en `/audit` el cambio se va a ver como `7 → 7`.
- Los casos de entrada y salida son los de [normalization-test-cases.json](../docs/contratos/normalization-test-cases.json). Esta fase agrega solo lo propio de la curación:

| Caso | Entrada | Resultado |
|---|---|---|
| F7.1 | `year: "2010è"` | `year: 2010`, un registro `invalid_year`. |
| F7.2 | `year: null`, `released` 2001-06-29 | `year: 2001`, un registro. |
| F7.3 | `runtime: null` (irrecuperable) | Sin cambio ni registro (P3). |
| F7.4 | `year: "unknown"` y sin `released` | `year: null`, un registro (`before: "unknown"`). |
| F7.5 | `imdb.rating: 7` (`int`) | `imdb.rating: 7.0` (`double`), un registro `invalid_imdb_rating`. |
| F7.6 | `imdb.rating: 7.2` (`double`) | Sin cambio ni registro. |
| F7.7 | Película ya normalizada | Sin registros (P3). |
| F7.8 | Una película con `title` y `year` sucios | Dos registros, uno por campo. |
| F7.9 | Película sin el campo `genres` | `genres: []`, un registro `malformed_genres` con `before: null`. |
| F7.10 | Película sin el campo `cast` | Sigue sin `cast`; sin registro. |

### 5.8 F8 — Normalización de `reviews` y comentarios basura (RF-SAN-06, 07, 13, A3, A15)

| Campo | Regla | `category` |
|---|---|---|
| `rating` string válido (`"4"`) | 06 §2.8, paso 2 | `rating_wrong_type` |
| `date` | 06 §2.9 | `invalid_date` |
| `comment` basura | Lista cerrada (A3, abajo) | `spam_comment` |

- **Registro:** la categoría de la tabla · `normalized` · `field` · `before`/`after`. En `spam_comment`, `after: null` y el `rating` se conserva (D3).
- `rating_wrong_type` no cambia `rating_source`: la nota sigue viniendo del dataset (D6).
- **Campos ausentes (A9):** no se materializan. En particular, `rating_source` solo se escribe en las reseñas que imputa F5; en las demás sigue faltando (06 §2.10).
- **Comentario basura (A3):** lo es si, después de `trim` y pasarlo a minúsculas, está en `{"", "...", "???", "1234", "none", "ok", "no comment", "idk", "asdf", "nice", "good", "movie", "asdfghjkl", "n/a", "test"}`. Cubre los 17 valores medidos (06 §3, regla 4; 1.576 reseñas en el dataset). No hay ningún otro comentario de 12 caracteres o menos, así que no hace falta una heurística.
- **Fechas futuras (A15):** una `date` posterior al momento de referencia (§3) se reemplaza por ese momento. Es parte de la misma regla de `date`: un solo registro `invalid_date`, con `before` la fecha original (en texto o fecha BSON) y `after` el momento de referencia. En el dataset hay 23, la última del 2027-04-11.

| Caso | Entrada | Resultado |
|---|---|---|
| F8.1 | `rating: "4"` | `rating: 4`, un registro `rating_wrong_type`. |
| F8.2 | `date: 1707057516000` | `date`: 2024-02-04T14:38:36Z, un registro. |
| F8.3 | `date: "06/04/2024"` | 2024-04-06T00:00:00Z, un registro. |
| F8.4 | `date: "yesterday"` | `date: null`, un registro (D4). |
| F8.5 | `date`: 2027-04-11 (fecha BSON); momento de referencia 2026-12-04T10:00:00Z | `date`: 2026-12-04T10:00:00Z, un registro `invalid_date` (`before`: 2027-04-11). |
| F8.6 | `comment: "N/A"`, `rating: 3` | `comment: null`, `rating: 3`, un registro. |
| F8.7 | `comment: "  OK "` | `comment: null`, un registro. |
| F8.8 | `date: "2027-01-05"` (texto, futura) | `date`: el momento de referencia; un solo registro, con `before: "2027-01-05"`. |
| F8.9 | `date` igual al momento de referencia | Sin cambio ni registro. |

### 5.9 F9 — Índices y validador (RF-SAN-12, 01 §6)

- Crea los índices únicos `reviews {user_id: 1, movie_id: 1}` y `movies {"imdb.id": 1}`. Crear uno que ya existe con la misma definición no es un error.
- Se conserva el índice no único `{movie_id: 1, user_id: 1}` del script de la cátedra (01 §3.2 permite que convivan).
- Aplica a `movies` y `reviews` el validador `$jsonSchema` de [06 §3.1](../docs/contratos/06-reglas-de-curacion.md), con `collMod`, `validationLevel: "strict"` y `validationAction: "error"` (A8).
- Si un índice único falla por duplicados, una fase anterior tiene un bug: se aplica C7.
- No publica registros: no cambia datos.

**Qué es el validador (A8).** Es una regla que Mongo guarda en la colección. Desde que se aplica, cada inserción o actualización se compara con el esquema y, si el documento resultante no lo cumple, Mongo rechaza la escritura. No revisa los documentos que ya estaban. Es la versión ejecutable del modelo canónico: después de la curación, ni siquiera un bug de `catalog-api` puede guardar una reseña con `rating: 7`.

El esquema se deriva de 01 §3.1 y §3.2: el tipo de cada campo, `null` solo donde 01 lo permite, rangos y enumerados, `imdb.rating` como `double` (A10) y `user_id` limitado a `usr_0001`–`usr_2000` (A12). Como los campos ausentes no se materializan (A9), `required` incluye solo los campos no nulos que están en todos los documentos curados; las listas opcionales, si están, tienen que ser arreglos de strings.

| Caso | Dado | Entonces |
|---|---|---|
| F9.1 | Curación terminada | `db.getCollectionInfos()` muestra el validador en `movies` y `reviews`, con `validationLevel: "strict"`. |
| F9.2 | Se intenta insertar una reseña con `rating: 7` | Mongo la rechaza. |
| F9.3 | Se intenta insertar una reseña con `user_id: "usr_4000"` | Mongo la rechaza. |
| F9.4 | Se inserta una reseña nueva como la que guarda `catalog-api` (`rating_source: "user"`, `date` como fecha BSON) | Mongo la acepta. |

---

## 6. Mensajes que publica

| Mensaje | Cuándo | Contrato |
|---|---|---|
| `system.state` con `state: "curation_started"` | Al empezar la curación, en cada corrida sin marca. | 04 §5.1 |
| `system.state` con `state: "curation_finished"` | Al terminar F9. Hasta que el broker lo confirma no se guarda la marca. | 04 §5.1 |
| `curation.change_applied` | Uno por registro, antes de aplicar el cambio (P2). | 04 §5.3 |

- Campos comunes: `message_id` (UUID aleatorio), `schema_version: 1`, `emitted_by: "sanitizer"`, `emitted_at`.
- `record_id`: UUID determinista de `(collection, document_id, field, category)`, con `field` vacío para los documentos eliminados. El espacio de nombres y el formato exacto se fijan en el plan y no cambian entre versiones, porque eso rompería la idempotencia del auditor.

## 7. Logs

Una línea JSON por evento (03 §7), con `ts`, `level`, `service: "sanitizer"` y `msg`. Como mínimo:
- `info`: arranque (con o sin marca), inicio y fin de cada fase con la cantidad de registros por categoría, y avance de F5 (imputadas / eliminadas / pendientes) para seguir el cold start con `docker compose logs`;
- `warn`: cada reintento por una dependencia que no responde y cada reseña eliminada por salida inválida del LLM;
- `error`: el error que causa C7.

---

## 8. Postcondiciones (criterios de aceptación)

Al terminar una curación en frío sobre el dataset completo, una verificación independiente (consultas a Mongo, sin código del sanitizer) comprueba:

**`movies`**
1. No hay dos documentos con el mismo `imdb.id`, y existe el índice único.
2. `title`: string no vacío, sin espacios al inicio o al final ni espacios dobles, en todas las películas.
3. `year`: `int` en `1870..año actual`, o `null`.
4. `runtime`: `int` mayor que 0, o `null`.
5. `genres`: arreglo de valores del catálogo cerrado, sin repetidos, en todas las películas.
6. `imdb.rating`: `double` en `0..10` con un decimal, o `null`. `imdb.votes`: `int` ≥ 0, o `null`.

**`reviews`**
7. Todo `movie_id` existe en `movies`.
8. `user_id` en `usr_0001..usr_2000`.
9. `rating`: `int` en `1..5`. Ninguno nulo.
10. No hay dos reseñas con el mismo `(user_id, movie_id)`, y existe el índice único.
11. `date`: fecha BSON o `null`.
12. Ningún `comment` es basura según §5.8.
13. `rating_source` es `"llm"` o no está (A9); nunca `"user"` ni `null`.

**Sistema y auditoría**
14. `movies` y `reviews` tienen el validador con `validationLevel: "strict"`.
15. Existe la marca en `curation` y `system.state` tiene un `curation_finished` posterior al último `curation_started`.
16. Cada documento eliminado y cada campo cambiado respecto del dataset tiene exactamente un registro en `audit_records`, y no hay registros sin cambio correspondiente. Ningún campo que faltaba en el dataset aparece después de la curación (A9), salvo tres casos: `genres` (F7), el `rating_source` de las imputadas (F5) y los campos de una canónica completados desde una copia (F6, registro `duplicate_movie`/`merged` con `field`).
17. Cada reseña a la que el sanitizer le imputó la nota tiene un registro `imputed` con `source: llm` y `justification` no vacía.
18. Los conteos por `(category, action)` coinciden con los esperados del anexo (§10), corriendo con el `llm-adapter` falso de los tests y un momento de referencia fijo.
19. Ninguna `date` de `reviews` es posterior al momento de referencia de la curación (A15).

---

## 9. Fuera de alcance

- Borrar un solo volumen (02 §1).
- Retomar una curación que se cortó a mitad (Ctrl+C, un error inesperado o un contenedor que se cae): se arranca de cero con `docker compose down -v` (02 §1, A16).
- Varias instancias del sanitizer a la vez.
- Volver a curar después de terminar: con la marca puesta, no hace nada aunque cambien los datos.
- Detectar el idioma de los comentarios (RF-SAN-10 habla de comentarios en inglés; en el dataset lo son todos).
- Eliminar o reemplazar los índices del script de la cátedra.

---

## 10. Anexo — Conteos esperados

Registros de auditoría que produce una curación completa del dataset (19.842 películas, 61.488 reseñas) con momento de referencia `2026-12-04T00:00:00Z` y el `llm-adapter` falso de los tests, que responde `invalid_output` para una fracción fija de reseñas (≈ 2 %). Son los de `tests/dataset/expected_counts.json`, que verifica la postcondición 18: si una regla cambia, se regeneran a propósito y se actualiza esta tabla. En total, 14.246 registros.

Son **cambios aplicados**, no anomalías detectadas. Por eso son menores que lo que muestra el anexo A de 01 (A11): las copias que F6 elimina y las reseñas que F1–F5 eliminan no se normalizan antes (P4), y un `null` que sigue `null` no genera registro (P3).

| `category` | `action` | Anexo A de 01 | Esperado | Notas |
|---|---|---:|---:|---|
| `anonymous_review` | `deleted` | 459 | 459 | Sin otros `user_id` fuera de rango (A12). |
| `missing_title` | `deleted` | — | 0 | Categoría nueva (A13); no hay casos en el dataset. |
| `orphan_review` | `deleted` | 350 | 350 | — |
| `duplicate_vote` | `deleted` | 458 pares | 472 | 471 grupos. El anexo cuenta los pares crudos: al agrupar por película canónica aparecen 23 grupos nuevos (uno de 3), y 10 pares crudos desaparecen porque incluyen reseñas anónimas o huérfanas. |
| `missing_rating` | `imputed` | 928 | 909 | 928 menos 5 que elimina F4. La división entre `imputed` y `deleted` depende del LLM (A7). |
| `missing_rating` | `deleted` | — | 14 | Salidas inválidas del LLM falso. |
| `rating_out_of_range` | `imputed` | 1.211 | 1.179 | 1.211 menos 5 que elimina F4. |
| `rating_out_of_range` | `deleted` | — | 27 | Salidas inválidas del LLM falso. |
| `duplicate_movie` | `merged` | 697 | 705 | 697 copias eliminadas + 8 campos de la canónica completados desde una copia (A2). |
| `duplicate_movie` | `reassigned` | 4.734 en grupos | 2.286 | Solo las reseñas de copias no canónicas que sobreviven a F1–F5. |
| `title_whitespace` | `normalized` | 417 | 396 | El resto está en copias eliminadas. |
| `invalid_year` | `normalized` | 434 | 499 | Strings, negativos y `null` recuperados de `released`. Los `null` sin `released` no cambian (P3). |
| `invalid_runtime` | `normalized` | 424 | 324 | Strings y negativos. Los `null` no cambian (P3). |
| `malformed_genres` | `normalized` | 421 | 648 | Strings, listas con espacios u otros problemas, y ausentes que pasan a `[]` (A9). |
| `invalid_imdb_rating` | `normalized` | 403 | 2.215 | Valores inválidos (strings, `-1`, escalados por 10, centinela `14.5`) + enteros en rango pasados a `double` (A10). |
| `invalid_imdb_votes` | `normalized` | 424 | 407 | — |
| `rating_wrong_type` | `normalized` | 873 | 871 | — |
| `invalid_date` | `normalized` | 910 | 924 | 902 fechas en texto o en milisegundos + 22 fechas futuras que pasan al momento de referencia (A15). La fecha futura restante es de una reseña que se elimina antes (P4). |
| `spam_comment` | `normalized` | 1.397 | 1.561 | Lista cerrada de A3. |

---

## 11. Decisiones

Todas quedaron reflejadas también en los contratos, en el lugar que indica la última columna.

| # | Tema | Decisión | Sección | En los contratos |
|---|---|---|---|---|
| A1 | Película canónica | La de menor `_id`. Los huecos se completan desde las copias en orden de `_id`; en un conflicto gana la canónica. | F6 | 06 §3, regla 3 |
| A2 | Registros que la taxonomía no cubre | Campo completado desde una copia: `duplicate_movie` / `merged` con `field`. `rating_source` no tiene registro propio: lo cubre el `imputed` de `rating`. | F5, F6 | 01 §3.4, §3.4.1 |
| A3 | Comentarios basura | Lista cerrada, comparando después de `trim` y minúsculas. | F8 | 06 §3, regla 4 |
| A4 | Ratings fuera de rango | Todos al LLM, sin reescalar. | F5 | 06 §3, regla 5 |
| A5 | Desempate de votos duplicados | Fecha más reciente → rating válido → comentario no basura → mayor `_id`. | F4 | 06 §3, regla 6 |
| A6 | Fechas futuras | ~~Se conservan.~~ Reemplazada por A15 el 2026-12-04. | F8 | — |
| A7 | Reseña que no se puede imputar | El adaptador solo informa; el sanitizer decide. Un solo intento: si la salida es inválida, falta en la respuesta, trae un `rating` fuera de `1..5` o sin `justification`, o la reseña no tiene texto útil, el sanitizer la elimina (misma categoría, `deleted`, `source: rule`). La falta de disponibilidad no cuenta como intento. | F5 | 06 §3, regla 8; 01 §3.4, §3.4.1; 02 V2; 05 §5; RF-SAN-10 |
| A8 | Esquema del validador | El de 06 §3.1, derivado del modelo canónico (01 §3.1 y §3.2). | F9 | 06 §3.1, 01 §6 |
| A9 | Campos ausentes | No se materializan, salvo `genres`, que pasa a `[]` y se audita como `malformed_genres`. | F7, F8 | 06 §2.4, §2.7, §2.10; 01 §3.1, §3.2 |
| A10 | `imdb.rating` entero en rango | Se convierte a `double` y se audita como `invalid_imdb_rating`. | F7 | 06 §2.5; 01 §3.4, §3.4.1 |
| A11 | Anexo A de 01 | Describe anomalías, no registros esperados; las copias duplicadas sí difieren. Los conteos esperados viven en esta spec. | §10 | 01 §7 |
| A12 | `user_id` fuera de `usr_0001..usr_2000` | Se trata como anónimo: se elimina con `anonymous_review`. | F1 | 06 §3, regla 1; 01 §2.2, §3.4.1, D5; RF-SAN-13 |
| A13 | Título irrecuperable | Se elimina la película si ninguna copia de su `imdb.id` tiene título; categoría nueva `missing_title`. Sus reseñas se eliminan como huérfanas. | F2 | 06 §3, regla 2; 01 §3.4.1; RF-SAN-13 |
| A14 | `user_email` en el `before` de las reseñas eliminadas | Se incluye: `/audit` es una vista de administración, y es lógico que quien audita vea el documento completo. La prohibición de 01 vale para las lecturas públicas. | P7 | 01 §3.2, §3.4 |
| A15 | Fechas futuras (reemplaza a A6) | Una `date` posterior al momento de referencia (el instante en que arranca la curación) se reemplaza por ese momento, con un registro `invalid_date`. F4 desempata con la fecha ya ajustada. Motivo: con la fecha futura, `catalog-api` descartaba en silencio el voto nuevo de ese usuario sobre esa película, porque la reseña guardada parecía más reciente. | §3, F4, F8 | 06 §3, reglas 6 y 7; 01 §3.2, §3.4.1, §7 |
| A16 | Curación interrumpida | Fuera de alcance: si la curación se corta a mitad, se arranca de cero con `docker compose down -v`. Se eliminaron P1 (determinismo), P5 (idempotencia), C3, C4, F5.8, F6.7 y F9.5, con sus tests. P2 (publicar antes de aplicar) se mantiene porque lo exige RF-SAN-11. | §3, §4, §9 | 02 §1, §3, §5, §8; 04 §5.3; RF-CIC |
| A17 | Espera ante un `503` de `llm-adapter` | Fija, de `LLM_ADAPTER_RETRY_S` (5 s, igual al `Retry-After` del adaptador), sin límite de intentos y sin tope de tiempo: un `503` dice que ningún modelo está disponible, y con una espera corta el lote sale apenas vuelve el modelo, en vez de esperar hasta 30 s. Timeouts y errores de red siguen con el backoff de 03 §6. (2026-12-08) | §3 (C6), F5 | 03 §5, §6; 06 §3, regla 8 |

## 12. Trazabilidad

| RF | Dónde |
|---|---|
| RF-SAN-01 | §3 (C1) |
| RF-SAN-02 | F6 |
| RF-SAN-03 | F7 (`year`, `runtime`) |
| RF-SAN-04 | F7 (`genres`) |
| RF-SAN-05 | F7 (`imdb.rating`, `title`) |
| RF-SAN-06 | F8 (`spam_comment`) |
| RF-SAN-07 | F8 (`date`) |
| RF-SAN-08 | F3 |
| RF-SAN-09 | F4 |
| RF-SAN-10 | F5 |
| RF-SAN-11 | §4 (P2, P3, P7), §6 |
| RF-SAN-12 | §3 (C2), F9 |
| RF-SAN-13 | F1, F5 (`rating_out_of_range`), F7 (`imdb.votes`), F8 (`rating_wrong_type`) |
| — (01 §3.1, `title` no nulo) | F2 |
