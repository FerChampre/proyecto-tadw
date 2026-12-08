# 01 — Modelo de datos canónico

**Estado:** decisiones D1 a D10 cerradas (ver §8).

El modelo canónico es **la forma que tienen los datos después de la curación**. Es el contrato del que dependen todos los demás:

- el **objetivo** del sanitizador (lo que tiene que garantizar al terminar),
- lo que **devuelve** `catalog-api`,
- lo que se **exporta** al recomendador,
- lo que **viaja** en los mensajes.

Es independiente del lenguaje: cada servicio lo implementa con las herramientas que elija, pero respetando estos tipos, nombres e invariantes.

---

## 1. Decisiones ya tomadas

| Tema | Decisión |
|---|---|
| Escritura de `movies` | El sanitizador la escribe durante la curación. Después queda **de solo lectura**: `catalog-api` la lee y ningún servicio la escribe (D10). |
| Índice único `(user_id, movie_id)` | Lo crea **el sanitizador al terminar la curación**, después de resolver los votos duplicados. |
| Email del usuario | Se guarda con la reseña y **nunca se expone en las lecturas**. El frontend no lo envía: **el backend lo completa** desde una lista fija de usuarios (D2, §3.3). |
| Idioma de los identificadores | Campos, colecciones y valores enumerados en **inglés `snake_case`**, como ya vienen en el dataset (D7). Renombrar 80.000 documentos no aporta nada y mezclar idiomas es la inconsistencia que penaliza la rúbrica. La documentación queda en español. |

---

## 2. Identificadores

### 2.1 Películas y reseñas: ¿cómo viaja el `ObjectId`?

En Mongo, `_id` y `movie_id` son `ObjectId`: 12 bytes que contienen un timestamp, un valor aleatorio y un contador. La pregunta es cómo representarlos fuera de la base.

| Alternativa | Ejemplo | A favor | En contra |
|---|---|---|---|
| **A. String hex de 24 caracteres, opaco** | `"573a13a4f29313caabd10527"` | Lo soportan todos los lenguajes y drivers con una línea. Sirve en URLs (`/movies/{id}`). Es único desde el primer segundo, incluso con los datos sucios. | Un consumidor podría "saber" que es un ObjectId y depender de eso. Se evita declarándolo **opaco**: solo se compara por igualdad. |
| B. Extended JSON de Mongo | `{"$oid": "573a13a4..."}` | Conserva el tipo sin pérdida; es el formato del dataset (`mongoimport`). | **Filtra Mongo a todos los consumidores**: el frontend y el recomendador quedarían atados a una convención de la base. No sirve en URLs, así que igual hace falta A. |
| C. Clave natural de IMDb | `imdb.id = 168856` → `"tt0168856"` | Tiene significado, es estable y no depende de Mongo. | **No es única mientras dura el cold start**: hay 651 películas duplicadas con el mismo `imdb.id`, y `catalog-api` tiene que servir el catálogo sucio. Además, las reseñas referencian el `ObjectId`, así que habría que traducir en cada frontera. |
| D. ID de dominio propio | `"mov_000123"` (estilo `usr_0001`) | Consistente con los usuarios y desacoplado de Mongo. | Alguien tiene que generarlo y migrar las 61.000 reseñas. No justifica el costo a 8 días de la entrega. |
| E. Codificaciones compactas | base64url de los 12 bytes: `"Vzo...BSc"` | Más corto. | No es estándar y no tiene ventaja real. |

**Decisión (D1): A.** En la base sigue siendo `ObjectId`; en JSON (APIs y mensajes) es un string de 24 caracteres hex en minúscula, **opaco**. Cada frontera que lo recibe valida el formato `^[0-9a-f]{24}$` y responde 400 si no lo cumple, en vez de dejar que el driver tire un error 500.

> Efecto de la deduplicación: los ID de las películas duplicadas que se eliminan dejan de existir. Una URL vieja con ese ID devuelve 404. La auditoría guarda a qué película se fusionó, por si se quiere redirigir.

### 2.2 Usuarios

`user_id` es un string con formato `usr_NNNN`. **Válidos: `usr_0001` a `usr_2000`** (2.000 usuarios, según el enunciado). El dataset trae además `usr_0000` y `""`, ambos como "Anonymous" y sin email. Esas reseñas **se eliminan** en la curación, igual que las de cualquier otro `user_id` fuera de rango (D5).

---

## 3. Entidades

Notación de tipos: `string`, `int`, `double`, `date` (BSON Date, UTC), `array<T>`, `objectId`. La columna **Nulo** indica si el valor puede ser `null` **después** de la curación.

### 3.1 Película — colección `movies`

Dueño: el sanitizador. Después de la curación nadie la escribe: `catalog-api` solo la lee (D10).

| Campo | Tipo | Nulo | Invariante después de la curación |
|---|---|---|---|
| `_id` | objectId | no | Identidad. En JSON se expone como `id` (§2.1). |
| `title` | string | no | No vacío, sin espacios al inicio o al final ni espacios dobles. |
| `year` | int | sí | `1870 ≤ year ≤ año actual`. `null` solo si no se puede recuperar. |
| `runtime` | int | sí | Minutos, `> 0`. `null` solo si no se puede recuperar. |
| `genres` | array\<string\> | no | Puede estar vacío. Cada valor pertenece al catálogo cerrado (§3.1.1) y no se repite. |
| `plot` | string | no | — |
| `fullplot` | string | sí | — |
| `poster` | string | sí | URL. |
| `cast` | array\<string\> | no | Vacío si falta. |
| `directors` | array\<string\> | no | Vacío si falta. |
| `writers` | array\<string\> | no | Vacío si falta. |
| `countries` | array\<string\> | no | Vacío si falta. |
| `languages` | array\<string\> | no | Vacío si falta. |
| `released` | date | sí | — |
| `rated` | string | sí | Clasificación por edad (`R`, `PG-13`…). |
| `type` | string | no | `movie` \| `series`. |
| `imdb.id` | int | no | **Único** (índice único creado por el sanitizador al terminar). |
| `imdb.rating` | double | sí | `0 ≤ x ≤ 10`, un decimal. |
| `imdb.votes` | int | sí | `≥ 0`. |

**Campos ausentes:** la curación no agrega a la base los campos que el dataset no trae; "Vacío si falta" y los `null` de la tabla describen cómo se leen y cómo viajan en JSON (§4). La única excepción es `genres`, que se guarda como `[]` si falta ([06-reglas-de-curacion.md](06-reglas-de-curacion.md) §2.7).

**Campos fuera del contrato:** `awards`, `tomatoes`, `metacritic`, `lastupdated` y `num_mflix_comments` se conservan en la base, pero **ningún servicio los expone ni depende de ellos** (decisión D8). `num_mflix_comments` en particular es un contador del dataset original y no tiene relación con nuestras reseñas.

#### 3.1.1 Catálogo cerrado de géneros (25)

`Action`, `Adventure`, `Animation`, `Biography`, `Comedy`, `Crime`, `Documentary`, `Drama`, `Family`, `Fantasy`, `Film-Noir`, `History`, `Horror`, `Music`, `Musical`, `Mystery`, `News`, `Romance`, `Sci-Fi`, `Short`, `Sport`, `Talk-Show`, `Thriller`, `War`, `Western`.

Sale del dataset: son todos los valores distintos una vez que se quitan los espacios, y cubre también todos los tokens de los géneros guardados como string. Es la lista que usa el filtro del frontend.

### 3.2 Reseña — colección `reviews`

Dueño: el sanitizador durante la curación, después `catalog-api` (por el consumidor de la cola de reseñas).

| Campo | Tipo | Nulo | Invariante después de la curación |
|---|---|---|---|
| `_id` | objectId | no | Identidad. En JSON se expone como `id`. |
| `movie_id` | objectId | no | **Existe en `movies`**: integridad referencial. |
| `user_id` | string | no | `usr_0001` a `usr_2000`. |
| `user_name` | string | no | Es el mismo en todas las reseñas de un mismo `user_id`. |
| `user_email` | string | no | Es el mismo en todas las reseñas de un mismo `user_id`. **Nunca se expone en las lecturas públicas** (`PublicReview`). Sí aparece en el `before` de las reseñas eliminadas en `/audit`, que es una vista de administración (§3.4). En las reseñas nuevas lo completa el backend (D2). |
| `rating` | int | no | `1..5`. |
| `rating_source` | string | sí | `llm`: la nota la imputó el LLM. `user`: la puso el usuario en una reseña nueva, emitida desde la aplicación. `null`: la nota viene del dataset y el LLM no la tocó; durante el cold start todas están así (decisión D6). En la base esas reseñas no tienen el campo: la curación no lo agrega. |
| `comment` | string | sí | `null` si el comentario original era basura y se quitó (decisión D3). |
| `date` | date | sí | UTC. `null` si la fecha original no se puede recuperar (decisión D4). Una fecha del dataset posterior al momento de la curación se reemplaza por ese momento (06 §3). |

**Unicidad:** a lo sumo una reseña por `(user_id, movie_id)`. Lo garantiza un índice único creado por el sanitizador.

> El script de init de la cátedra crea un índice **no único** `{movie_id: 1, user_id: 1}`. El único va con el orden `{user_id: 1, movie_id: 1}`: como es otro patrón de clave, los dos pueden convivir. También se puede reemplazar el viejo; eso queda para la implementación.

**Reseñas nuevas** (las que llegan por la cola):
- `rating` obligatorio, entero de 1 a 5. `comment` obligatorio y no vacío (RF-BE-04). `rating_source = user`.
- El frontend envía solo `user_id`. **El backend agrega `user_name` y `user_email`** (D2, D9) desde su lista de usuarios antes de publicar el mensaje. Un `user_id` que no está en la lista se rechaza con 400.
- `date` es **el momento en que el backend acepta la reseña**, no el momento en que `catalog-api` la persiste: el mensaje puede pasar un rato en la cola.
- Si ya existe una reseña para el mismo `(user_id, movie_id)`, gana la de `date` más reciente. Esto hace que el consumidor sea idempotente aunque los mensajes lleguen dos veces o desordenados.

### 3.3 Usuario (entidad derivada, sin colección propia)

| Campo | Tipo | Notas |
|---|---|---|
| `user_id` | string | `usr_0001` a `usr_2000` |
| `user_name` | string | Se muestra en el selector y en las reseñas. |
| `user_email` | string | Solo se guarda. |

No tiene colección en Mongo. Verificado en el dataset: cada `user_id` tiene **un único nombre y un único email**, y todos los usuarios válidos tienen entre 10 y 231 reseñas, así que ninguno queda afuera.

**Lista de usuarios del backend (D2).** El backend tiene una lista fija `user_id → user_email` y la usa para completar el email de las reseñas nuevas. Esa lista **se genera automáticamente a partir del dataset; no se escribe a mano.** Si el email de un usuario no coincide con el que ya tienen sus reseñas, se rompe la invariante de "un email por usuario". La forma de generarla (un script que la extrae del dataset) se define junto con el esqueleto.

### 3.4 Registro de auditoría — colección `audit_records`

Dueño: `auditor`. Reemplaza al nombre `registros-auditoria`: con guiones, en mongosh hay que escribir `db["registros-auditoria"]`, y además mezcla idiomas.

| Campo | Tipo | Nulo | Descripción |
|---|---|---|---|
| `_id` | string | no | Identidad **del registro**, no de la película o reseña afectada (esa va en `document_id`). Es el `record_id` que **genera el sanitizador**: un UUID determinista ([04-mensajes.md](04-mensajes.md) §5.3), porque el registro no viene del dataset y no tiene `ObjectId`. En JSON se expone como `record_id` (§4). El auditor inserta de forma idempotente: si el mensaje llega dos veces, no se duplica. |
| `category` | string | no | Qué estaba mal. Taxonomía cerrada (§3.4.1). |
| `action` | string | no | Qué se hizo: `normalized` \| `deleted` \| `merged` \| `reassigned` \| `imputed`. |
| `collection` | string | no | `movies` \| `reviews`. |
| `document_id` | string | no | ID de la película o reseña afectada (según `collection`), como string hex de 24 caracteres (§2.1). Es el mismo `id` que usan las APIs. |
| `field` | string | sí | Campo afectado; `null` si la acción es sobre el documento entero. |
| `before` | cualquiera | sí | Valor original (`null` si el campo no existía), o el documento completo si se eliminó, incluido `user_email` en las reseñas: `/audit` es una vista de administración. |
| `after` | cualquiera | sí | Valor nuevo, o `null` si se eliminó. En el `merged` de una película eliminada, el ID hex de la película que se conserva. |
| `source` | string | no | `rule` \| `llm`. Es `llm` solo si la nota la imputó el LLM; si el sanitizador elimina una reseña porque el LLM no pudo resolverla, es `rule`. |
| `justification` | string | sí | **Obligatoria si `source = llm`.** |
| `llm_input` | string | sí | Texto que evaluó el LLM: el `comment` de la reseña imputada. **Obligatorio si `source = llm`**; `null` si no. Permite juzgar la nota en `/audit`, sobre todo cuando la justificación es el texto fijo del modelo local. |
| `occurred_at` | date | no | Momento del cambio en el sanitizador. |

Granularidad: **un registro por cada campo cambiado o documento eliminado**. Un cambio de tipo sin cambio de valor también cuenta (por ejemplo, `imdb.rating` de `7` a `7.0`). Única excepción: cuando el LLM imputa una nota, el registro de `rating` cubre también el cambio de `rating_source`, para que el conteo de imputaciones no se duplique. Son unos pocos miles de registros, un volumen trivial. Las métricas macro de `/audit` son un `group by category, action` sobre esta colección, así que cuadran por construcción con el detalle (lo exige RF-AUD).

#### 3.4.1 Taxonomía de anomalías (`category`)

Es un vocabulario compartido entre el sanitizador, que lo produce, y el auditor y `/audit`, que lo agrupan y muestran. Es una lista cerrada, acordada con las reglas de curación ([06-reglas-de-curacion.md](06-reglas-de-curacion.md) §3).

| `category` | Colección | Acciones posibles |
|---|---|---|
| `duplicate_movie` | movies, reviews | `merged`: la película sobrante (`field: null`) o un campo de la canónica completado desde una copia (`field`: el campo). `reassigned`: sus reseñas. |
| `missing_title` | movies | `deleted`: el título no se puede recuperar y ninguna copia lo tiene. |
| `invalid_year` | movies | `normalized` |
| `invalid_runtime` | movies | `normalized` |
| `malformed_genres` | movies | `normalized` (incluye `genres` ausente, que pasa a `[]`) |
| `invalid_imdb_rating` | movies | `normalized` (incluye los enteros en rango, que pasan a `double`) |
| `invalid_imdb_votes` | movies | `normalized` |
| `title_whitespace` | movies | `normalized` |
| `spam_comment` | reviews | `normalized`: el comentario pasa a `null` y se conserva la reseña (D3) |
| `invalid_date` | reviews | `normalized` (incluye las fechas futuras, que pasan al momento de la curación) |
| `orphan_review` | reviews | `deleted` |
| `duplicate_vote` | reviews | `deleted` |
| `anonymous_review` | reviews | `deleted` (D5): `usr_0000`, `""` o cualquier `user_id` fuera de `usr_0001`–`usr_2000` |
| `rating_wrong_type` | reviews | `normalized` (`"4"` → `4`) |
| `rating_out_of_range` | reviews | `imputed` (LLM) o `deleted` (el LLM no pudo resolverla) |
| `missing_rating` | reviews | `imputed` (LLM) o `deleted` (el LLM no pudo resolverla) |

En `/audit`, el frontend traduce estos códigos a etiquetas en español.

---

## 4. Representación en JSON (APIs y mensajes)

Son las reglas mínimas que el modelo necesita; el documento de convenciones las amplía.

- **Identidad:** `_id` se expone como **`id`** (string hex, §2.1). Las referencias mantienen su nombre (`movie_id`, `document_id`). Única excepción: el `_id` de los registros de auditoría es un UUID y se expone como `record_id` (§3.4).
- **Fechas:** ISO-8601 en UTC con `Z`, por ejemplo `"2024-03-10T00:01:43Z"`.
- **Nulos explícitos:** un campo del contrato sin valor se envía como `null`; no se omite.
- **Nombres:** los mismos que en la base (`snake_case`, en inglés). Los subdocumentos **no se aplanan**: `imdb.rating` significa `{"imdb": {"rating": 7.2}}`, igual que en la base.

Vistas que usan las APIs (los endpoints se definen en el documento de API):

| Vista | Campos |
|---|---|
| `MovieSummary` (listados) | `id`, `title`, `year`, `genres`, `poster`, `imdb.rating` |
| `MovieDetail` (ficha) | Todos los de la §3.1, salvo los que quedan fuera del contrato. |
| `PublicReview` | `id`, `movie_id`, `user_id`, `user_name`, `rating`, `rating_source`, `comment`, `date`. **Sin `user_email`.** |
| `UserReview` (reseñas del usuario en backend) | Todos los campos de `PublicReview` más `movie` (`MovieSummary \| null`). **Sin `user_email`.** |
| `User` (selector) | `user_id`, `user_name` |
| `AuditRecord` (`/audit`) | `record_id`, `category`, `action`, `collection`, `document_id`, `field`, `before`, `after`, `source`, `justification`, `llm_input`, `occurred_at` |

---

## 5. Lecturas durante la curación (estados `initializing` y `curation_started`)

El enunciado exige poder navegar el catálogo mientras se curan los datos, así que `catalog-api` sirve datos sucios durante un rato. Para eso:

- La **forma** del JSON es siempre la canónica. Lo que no se puede interpretar sale como `null`, nunca como error 500 (RF-CAT-01).
- `catalog-api` normaliza al leer lo que es seguro normalizar (`"1994"` → `1994`, `"Action, Drama"` → `["Action", "Drama"]`, espacios en el título), aplicando **las mismas reglas de normalización** que el sanitizador. Como cada servicio elige su lenguaje, no hay código compartido: las reglas se definen una sola vez en el documento de reglas de curación, junto con un **archivo de casos de prueba comunes** (entrada → salida esperada) que los dos servicios corren como test. Esa lectura tolerante no persiste nada.
- **Invariantes que no valen todavía:** puede haber películas duplicadas visibles, reseñas huérfanas, votos duplicados y `rating` en `null`. El frontend tiene que tolerarlo.

---

## 6. Cómo se hace cumplir

Todas las invariantes de la §3 son verificables. Al terminar, el sanitizador:

1. crea los índices únicos `reviews (user_id, movie_id)` y `movies (imdb.id)`;
2. aplica un validador `$jsonSchema` con `collMod` y `validationLevel: "strict"` sobre `movies` y `reviews` (esquema exacto en [06-reglas-de-curacion.md](06-reglas-de-curacion.md) §3.1).

A partir de ahí Mongo rechaza cualquier escritura que no cumpla el contrato, incluidas las de `catalog-api`. El validador es la **versión ejecutable** de este documento, y las mismas invariantes sirven como tests de aceptación del sanitizador (los criterios de RF-SAN).

---

## 7. Anexo A — Anomalías medidas en el dataset

Medido sobre `dataset/dataset/*.json.gz`: 19.842 películas y 61.488 reseñas. Las marcadas con ⚠ **no están en la lista del enunciado**.

**Describe las anomalías, no los registros de auditoría que produce la curación.** Las filas cuentan con criterios distintos (por ejemplo, algunas incluyen valores que quedan en `null` sin cambiar), así que no sirven como conteo esperado para `/audit`. Los conteos esperados están en [docs/sdd/sanitizer/spec.md](../sdd/sanitizer/spec.md) §10.

| Anomalía | Casos | Ejemplos y observaciones |
|---|---:|---|
| Películas duplicadas | 651 grupos (697 documentos de más) | Hay que agruparlas **por `imdb.id`, no por título + año**: hay **23 homónimos reales** (mismo título y año, distinta película) que se fusionarían por error. Un grupo tiene títulos distintos ("Cross of Iron" / "The Cross of Iron"). Las copias **no** son idénticas: después de normalizar, 559 de 651 grupos tienen algún valor distinto entre copias, sobre todo `imdb.votes` (555 grupos); la regla de consolidación está en 06 §3. **4.734 reseñas** apuntan a películas de grupos duplicados. |
| `year` inválido | 434 | `"2010è"`, `"circa 2013"`, `"2008"`, `null` (113). ⚠ **Enteros negativos** (`-2004`). Los `null` se pueden recuperar de `released`. |
| `runtime` inválido | 424 | `"1h 30m"`, `"100 min"`, `"95"`, negativos, `null` (91). |
| `genres` mal formado | 421 | `"Comedy\|Drama"`, `"Drama / Romance"`, `"Comedy, Drama"`, `null`. ⚠ También hay **listas con valores con espacios** (`" Drama "`, `" Comedy "`; más de 400 valores). |
| `imdb.rating` inválido | 403 | Strings (`"7.2"`, `""`), `-1` (57), escalados por 10 (`70.0`, `65.0`…). ⚠ `14.5` en 61 casos: parece un valor centinela, no se puede reescalar. |
| ⚠ `imdb.votes` como string | 424 | `"1,234"` (con separador de miles), `""`. |
| Título con espacios | 417 | `"   Jean de Florette"`, `"Midnight Express "`. |
| `rating` de reseña `null` | 928 | **Todas tienen comentario largo**: son el caso de imputación con el LLM. |
| ⚠ `rating` fuera de rango | 1.211 | `10`, `-1`, `999`, `100`, `0`, `6`. **Todas tienen comentario largo**, así que el LLM las puede resolver. Se imputan todas (06 §3): el LLM procesa hasta 2.139 reseñas. |
| ⚠ `rating` como string | 873 | `"4"`, `"3"`… Todas numéricas. |
| Comentario basura | 1.397 | `"..."`, `""`, `"???"`, `"1234"`, `"none"`, `"ok"`, `"idk"`, `"asdf"`, `"nice"`, `"good"`, `"movie"`, `"n/a"`, `"test"`, `"no comment"`, `"asdfghjkl"`. ⚠ **Todas tienen un rating válido** (decisión D3). |
| Fecha como string o número | 910 | `"yesterday"` (197), `"circa 2023"` (184), `"dd/mm/yyyy"` (179; es día/mes, verificado), `"yyyy-mm-dd"` (173), ⚠ **epoch en milisegundos** como int (177). |
| ⚠ Fechas futuras | 23 | Hasta `2027-04-11`. Se reemplazan por el momento en que corre la curación (06 §3). |
| Reseñas huérfanas | 350 | `movie_id` inexistente. |
| Votos duplicados | 458 pares | Todos de 2 reseñas. En 227 el comentario es idéntico; en 216 la nota es distinta. |
| ⚠ Reseñas anónimas | 459 | `usr_0000` (231) y `user_id: ""` (228). Todas con nombre "Anonymous" y sin email. |

---

## 8. Decisiones

### 8.1 Cerradas

| # | Pregunta | Decisión |
|---|---|---|
| **D1** | ¿Cómo viaja el `ObjectId`? | **String hex opaco** (§2.1). |
| **D2** | ¿Cómo llega el email a una reseña nueva sin exponerlo en las lecturas? | **El backend tiene una lista fija `user_id → user_email`** (generada desde el dataset) y lo completa antes de publicar. El frontend envía solo `user_id` (§3.2, §3.3). |
| **D3** | Comentario basura con rating válido (1.397 casos). | **Se conserva la reseña con `comment = null`.** El voto es una señal válida; lo que se descarta es el texto. |
| **D4** | Fechas irrecuperables (`"yesterday"`, `"circa 2023"`). | **`date = null`**, con el valor original guardado en la auditoría. |
| **D5** | Reseñas anónimas (459). | **Se eliminan** (`anonymous_review`), igual que las de cualquier `user_id` fuera de `usr_0001`–`usr_2000` (0 en el dataset). |
| **D6** | ¿Campo `rating_source` (`user` / `llm`)? | **Sí**, y puede ser `null`: así quedan las notas que vienen del dataset sin pasar por el LLM (§3.2). |
| **D7** | ¿Identificadores en inglés `snake_case`? | **Sí.** |
| **D8** | Campos fuera del contrato (`tomatoes`, `awards`…). | **Se conservan en la base sin exponerlos.** |
| **D9** | ¿La lista de usuarios del backend incluye el nombre? | **Sí: `user_id → {user_name, user_email}`**, generada desde el dataset. El backend completa los dos campos en las reseñas nuevas y sirve el selector desde esa lista, sin consultar a `catalog-api`. |
| **D10** | ¿Se guarda en `movies` un resumen de las reseñas (cantidad y promedio)? | **No.** El enunciado no lo pide: los listados y la ficha muestran el rating de IMDb (`imdb.rating`) y la ficha lista las reseñas. Así `movies` queda de solo lectura después de la curación y `catalog-api` solo escribe en `reviews`. |

Las decisiones que no cambian la forma de los datos, como qué hacer con `imdb.rating = 14.5`, si los ratings fuera de rango se imputan con el LLM o se reescalan, o el criterio para elegir la película canónica de un grupo duplicado, están en el documento de **reglas de curación** ([06-reglas-de-curacion.md](06-reglas-de-curacion.md) §3).
