# `sanitizer` — Plan técnico

**Estado:** borrador, sin puntos abiertos. La decisión que surgió al planificar está en la §10.

Este plan dice **cómo** se implementa lo que pide [spec.md](spec.md). No agrega comportamiento: si al implementar aparece algo que la spec no resuelve, primero se actualiza la spec (y el contrato que corresponda) y después el código.

Fuera de esta carpeta, el plan cambia una sola cosa: la variable `LLM_BATCH_SIZE` del `docker-compose.yml`, que comparte con `llm-adapter` (§5.10).

---

## 1. Stack

| Componente | Elección | Por qué |
|---|---|---|
| Lenguaje | Python 3.13 | Comparación hecha antes de este plan. Lee datos heterogéneos con tipos nativos, distingue `int` de `float` (A10), tiene regex con *lookbehind* (06 §2.2), fechas estrictas y UUID v5 en la biblioteca estándar. |
| Dependencias y entorno | `uv` (`pyproject.toml` + `uv.lock`) | Un solo archivo de lock con versiones fijas, instalación rápida y el mismo comando en desarrollo y en el Dockerfile. |
| MongoDB | `pymongo` 4 (sincrónico) | Driver oficial. Devuelve tipos nativos (`int`, `float`, `str`, `datetime`, `None`, `ObjectId`) y escribe `float` como `double`. |
| RabbitMQ | `pika` 1.3 (`BlockingConnection`) | Cliente AMQP 0.9.1 de referencia. Soporta *publisher confirms* y publicar en un stream (es publicar en el exchange por defecto). |
| HTTP | `httpx` (sincrónico) | Timeouts explícitos y errores de red tipados, que es lo que necesita la política de reintentos. |
| Tests | `pytest`, `pytest-httpserver`, `testcontainers` | Unitarios, `llm-adapter` falso con HTTP real, y Mongo y RabbitMQ en contenedores efímeros. |
| Calidad | `ruff` (lint y formato) | Una sola herramienta. Se usan *type hints* en todo el código, pero no se exige un chequeo de tipos estricto. |

Las versiones exactas quedan en `uv.lock`. Todo es sincrónico: el trabajo es secuencial por fases, y el único punto lento es el LLM (§5.6).

---

## 2. Estructura del código

La idea central es separar un **núcleo puro** (reglas y planificación de cambios, sin entrada/salida) de la **infraestructura** (Mongo, RabbitMQ, HTTP). El núcleo se prueba con tests unitarios rápidos, y la infraestructura con Testcontainers.

```text
sanitizer/
├── Dockerfile
├── .dockerignore
├── pyproject.toml
├── uv.lock
├── spec.md · plan.md · tasks.md
├── src/sanitizer/
│   ├── __main__.py          # python -m sanitizer → lifecycle.main()
│   ├── lifecycle.py         # Ciclo de vida (spec §3): marca, estados, orden de fases, códigos de salida
│   ├── config.py            # Variables de entorno → Config (§5.10)
│   ├── logs.py              # Logs JSON de una línea (§5.11)
│   ├── retry.py             # Backoff exponencial con tope (§5.7)
│   ├── model.py             # Change, AuditRecord, Category, Action, MISSING (§3)
│   ├── record_id.py         # UUID v5 del registro (§5.4)
│   ├── serialization.py     # before/after → JSON (§5.5)
│   ├── executor.py          # Publica registros y aplica cambios en orden (§5.2)
│   ├── rules/               # Núcleo puro: reglas de 06
│   │   ├── normalize.py     #   06 §2: title, year, runtime, genres, imdb.rating, imdb.votes, rating, date
│   │   ├── spam.py          #   06 §3 regla 4
│   │   ├── users.py         #   06 §3 regla 1 (usr_0001..usr_2000)
│   │   ├── dates.py         #   06 §3 regla 7 (fechas futuras → momento de referencia)
│   │   └── compare.py       #   Igualdad que distingue tipos BSON (7 ≠ 7.0)
│   ├── phases/              # Núcleo puro: una función por fase, snapshot → lista de Change
│   │   ├── canonical.py     #   Grupos por imdb.id y película canónica (F2, F4, F6)
│   │   ├── f1_invalid_users.py
│   │   ├── f2_missing_title.py
│   │   ├── f3_orphans.py
│   │   ├── f4_duplicate_votes.py
│   │   ├── f5_imputation.py #   Selección de reseñas y traducción de respuestas a Change (sin HTTP)
│   │   ├── f6_duplicate_movies.py
│   │   ├── f7_movies.py
│   │   └── f8_reviews.py
│   ├── infra/               # Infraestructura
│   │   ├── mongo.py         #   Snapshots, bulk writes, marca, índices, validador
│   │   ├── publisher.py     #   RabbitMQ: confirms, reconexión
│   │   └── llm_client.py    #   POST /v1/rating-inference
│   └── schemas/
│       ├── movies.json      # Copia exacta del validador de 06 §3.1
│       └── reviews.json
└── tests/
    ├── unit/
    ├── integration/
    ├── dataset/
    ├── fixtures/
    └── support/             # postconditions.py, fake_llm.py, rabbit_reader.py
```

Reglas de dependencia: `rules/` no importa nada del proyecto; `phases/` importa `rules/` y `model.py`; solo `lifecycle.py`, `executor.py` e `infra/` tocan la red.

---

## 3. Modelo interno

Una fase no escribe nada: **planifica**. Recibe un snapshot de las colecciones y devuelve una lista ordenada de `Change`. El `executor` es el único que publica y escribe.

```python
MISSING = object()   # Campo ausente, distinto de null (A9)

@dataclass(frozen=True)
class AuditRecord:                      # Campos de 01 §3.4
    record_id: str
    category: Category                  # enum con la taxonomía de 01 §3.4.1
    action: Action                      # normalized | deleted | merged | reassigned | imputed
    collection: str                     # "movies" | "reviews"
    document_id: str                    # hex
    field: str | None
    before: Any                         # ya serializado a JSON (§5.5)
    after: Any
    source: str                         # "rule" | "llm"
    justification: str | None
    llm_input: str | None               # el comment que evaluó el LLM; solo si source = "llm"
    occurred_at: datetime               # se completa al publicar

@dataclass(frozen=True)
class Change:
    collection: str
    document_id: ObjectId
    kind: Literal["set", "delete"]
    set_fields: Mapping[str, Any]       # vacío si kind == "delete"; puede tener varios campos (F5: rating + rating_source)
    record: AuditRecord
```

- `record_id` se calcula al crear el `Change`, con `(collection, document_id, field, category)`. Así el mismo cambio da siempre el mismo ID, y el auditor descarta un mensaje repetido.
- Una fase que necesita orden (F6: completar campos → reasignar reseñas → borrar copias) lo expresa en el orden de la lista. El `executor` lo respeta (§5.2).

---

## 4. Ejecución (spec §3)

```text
main():
    config = Config.from_env()
    mongo = conectar (reintenta, C5)
    si mongo.existe_marca():  log "warm start"; exit 0                              # C1
    publisher = conectar a RabbitMQ (reintenta, C5)
    ahora = momento de referencia: datetime.now(UTC) truncado a milisegundos      # spec §3
    publisher.publish_state("curation_started")                                     # T1

    para cada fase en [F1, F2, F3, F4]:
        executor.apply(fase.plan(mongo.snapshot(), ahora))                          # P2

    F5:  para cada lote de f5_imputation.select(mongo.snapshot()):
             respuesta = llm_client.infer(lote)                 # reintenta 503/timeout (C6)
             executor.apply(f5_imputation.to_changes(lote, respuesta))

    para cada fase en [F6, F7, F8]:
        executor.apply(fase.plan(mongo.snapshot(), ahora))

    mongo.crear_indices(); mongo.aplicar_validador(schemas/)                         # F9
    publisher.publish_state("curation_finished")  # espera el confirm                # T2
    mongo.guardar_marca(finished_at=ahora)
    exit 0
```

Todas las fases reciben el mismo momento de referencia: F7 usa su año (06 §2.2) y F4 y F8 ajustan con él las fechas futuras (A15). F5 aplica **lote por lote**, así el avance queda guardado y se puede seguir en los logs. Las reseñas sin texto útil se eliminan en el primer lote, sin pasar por el LLM.

- **Snapshot por fase:** cada fase vuelve a leer de Mongo lo que necesita, en vez de arrastrar estado en memoria. Las fases quedan independientes: cada una ve el resultado de las anteriores tal como quedó en Mongo.
- **Códigos de salida:** `0` al terminar o en warm start; `1` ante cualquier excepción no prevista, con log `error` (C7). Una dependencia caída nunca termina el proceso: se reintenta (§5.7).

---

## 5. Decisiones técnicas

### 5.1 Lectura de Mongo y tipos

- `MongoClient(MONGO_URI, tz_aware=True, serverSelectionTimeoutMS=MONGO_TIMEOUT_S*1000)`. Con `tz_aware=True` las fechas vuelven en UTC con zona. Sin eso, `pymongo` devuelve fechas sin zona, que se comparan mal con las que se normalizan.
- **Campo ausente vs `null`:** se lee con `doc.get(campo, MISSING)`. Las reglas reciben `MISSING` o el valor, porque A9 los trata distinto: un ausente que normaliza a su valor por defecto no se escribe, salvo `genres`.
- **Booleanos:** en Python `bool` es subclase de `int`. Las reglas usan `type(v) is int` (o excluyen `bool` explícitamente), nunca `isinstance(v, int)` a secas (06 §2, caso `boolean_ignored`).
- **Comparar valores (`rules/compare.py`):** en Python `7 == 7.0` es `True`, y con eso A10 nunca detectaría el cambio. Para decidir si hay cambio se usa `same_value(a, b)`: compara valor **y** tipo (`int`, `float`, `str`, `datetime`, `list` elemento por elemento, `None`, `MISSING`).

### 5.2 Escritura: el `executor` (P2)

```text
apply(changes):
    para cada tramo de cambios consecutivos de la misma colección (máximo 500):
        para cada cambio del tramo: publisher.publish_record(cambio.record)   # bloquea hasta el confirm
        mongo.bulk_write(colección, [UpdateOne/$set | DeleteOne], ordered=True)
```

- **P2:** un cambio se escribe recién cuando su registro está confirmado (RF-SAN-11).
- **Orden:** los tramos se arman solo con cambios **consecutivos** de la misma colección. Así se respeta el orden que pidió la fase (en F6, las reseñas se reasignan antes de borrar la copia, y una copia nunca queda borrada con reseñas apuntándole).
- `$set` usa la ruta con punto para los subdocumentos (`"imdb.rating"`). Un `float` de Python se guarda como `double`, así que A10 no necesita nada especial.

### 5.3 RabbitMQ (`infra/publisher.py`)

- Una conexión y un canal con `confirm_delivery()`. Con eso, `basic_publish` bloquea hasta que el broker confirma. Son unos 16.000 registros; con confirms de a uno alcanza.
- `mandatory=True`: si el mensaje no llega a ninguna cola (topología mal cargada), `pika` lanza `UnroutableError`. Es un error de configuración y se trata como C7.
- Propiedades: `delivery_mode=2`, `content_type="application/json"`, `message_id` UUID v4 aleatorio. Cuerpos según 04 §3 y §5.
- Estado: `basic_publish(exchange="", routing_key="system.state", ...)`. Registros: `exchange="curation"`, `routing_key="curation.change_applied"`.
- **Reconexión:** ante `AMQPConnectionError`, `StreamLostError`, un canal cerrado o un `NackError`, se loguea `warn`, se espera con backoff, se reconecta y se reintenta **el mismo mensaje**. Un duplicado no importa: el auditor deduplica por `record_id`, y un estado repetido no cambia el estado.
- **Heartbeats:** una llamada al LLM puede durar más que el heartbeat de AMQP (60 s). La reconexión de arriba lo cubre, y además se llama a `connection.process_data_events()` entre lotes de F5 para mantener viva la conexión.

### 5.4 `record_id` (04 §5.3)

```python
NAMESPACE = uuid.UUID("db12375a-2a19-5b22-a7f8-0c00761227b8")
# = uuid5(NAMESPACE_URL, "urn:dcic-flix26:sanitizer:audit-record")

def record_id(collection, document_id, field, category) -> str:
    return str(uuid.uuid5(NAMESPACE, f"{collection}|{document_id}|{field or ''}|{category}"))
```

Vectores de prueba (quedan en `tests/unit/test_record_id.py`; fijan el formato: si cambiara, el mismo cambio tendría otro `record_id` según la versión del sanitizer):

| `collection` | `document_id` | `field` | `category` | `record_id` |
|---|---|---|---|---|
| `reviews` | `6af3753e68313c9a2da138a5` | `rating` | `missing_rating` | `66a36015-6826-5f3b-8de6-4e4e488afb84` |
| `movies` | `573a13a4f29313caabd10527` | `null` | `duplicate_movie` | `9c4505c3-87b7-56db-aa6a-3673474e59b7` |

### 5.5 Serialización de `before` y `after`

Sigue las reglas de JSON de 03 §3 y 04 §5.3, con un `json.JSONEncoder` propio:
- `ObjectId` → hex; `datetime` → ISO-8601 UTC con `Z` (con milisegundos solo si no son cero); `MISSING` → `null`.
- `float` se emite tal cual: `json.dumps(7.0)` da `7.0`, que es lo que hace visible A10.
- `NaN` e `Infinity` no son JSON válido: se emiten como los strings `"NaN"` e `"Infinity"` (no hay casos en el dataset).
- Documento completo (eliminaciones): se aplica la regla de 01 §4, `_id` → `id`. Se incluyen todos los campos, también `user_email` (spec A14).
- Un tipo que el encoder no conoce es un bug: excepción y C7.

### 5.6 `llm-adapter` (`infra/llm_client.py`)

- `httpx.Client(base_url=LLM_ADAPTER_URL, timeout=LLM_ADAPTER_TIMEOUT_S)`.
- **Lotes secuenciales** de `LLM_BATCH_SIZE` reseñas (el máximo lo fija la misma variable en el adaptador): son unas 107 llamadas. Con un LLM local, las llamadas en paralelo no aceleran porque el modelo las procesa de a una. Con una API externa sí ayudarían, y se agregaría una variable de concurrencia, pero la spec no lo pide.
- **Reintento sin límite del mismo lote** (`warn` en cada uno) ante `503`, timeout o error de red. Ante un `503` la espera es fija, de `LLM_ADAPTER_RETRY_S` (5 s, spec A17); ante un timeout o un error de red, backoff (§5.7). Ante cualquier otro status: excepción y C7.
- **Validación de la respuesta** (spec F5, en `f5_imputation.to_changes`, código puro):
  - Imputar solo si `type(rating) is int`, `1 <= rating <= 5` y `justification` es un string no vacío.
  - Eliminar la reseña si falta en la respuesta, si trae `error` o si no cumple lo anterior. Cada eliminación se loguea con `warn` (spec §7): `review_id`, `category` y `reason` (`invalid_output`, `missing_from_response`, `invalid_rating` o `missing_justification`), sin el texto de la reseña.
  - Un `id` que no se pidió se ignora con `warn`.

### 5.7 Reintentos (`retry.py`)

Un helper de unas 20 líneas, sin dependencias: `retry_forever(fn, is_transient, log)`. Espera 1 s, 2 s, 4 s… con tope `RETRY_MAX_BACKOFF_S` (03 §6) y reintenta mientras `is_transient(exc)`. Con `fixed_wait_s(exc)` opcional, una excepción puede pedir una espera fija: se usa esa, sin tope, y el backoff no avanza. El cliente de `llm-adapter` la usa para el `503` (§5.6). Para Mongo son transitorias `ConnectionFailure` (incluye `AutoReconnect`) y `ServerSelectionTimeoutError`. Cualquier otra excepción sube y termina en C7.

### 5.8 Detalles por fase

| Fase | Notas de implementación |
|---|---|
| Común | `canonical.py` arma `imdb.id → [películas ordenadas por _id]`. `ObjectId` se puede ordenar, así que la canónica es `min(_id)`. Lo usan F2, F4 y F6. |
| F1 | `rules/users.py`: `type(v) is str` y `^usr_(\d{4})$` con valor en `1..2000`. |
| F2 | Normaliza el `title` de todas las copias del grupo; se elimina el grupo entero solo si ninguna tiene título. |
| F3 | Conjunto de `_id` de `movies` leído **después** de F2. |
| F4 | Agrupa por `(user_id, canonical[movie_id])`. Ordena con la clave `(fecha is not None, fecha, rating_válido, comentario_no_basura, _id)`, donde `fecha` es la normalizada y pasada por `clamp_future` (A15), y conserva el máximo. Todo en memoria, sin escribir nada salvo las eliminaciones. |
| F5 | `select` usa `normalize_review_rating(raw) is None`. Las reseñas sin texto útil generan su `Change` de eliminación sin pasar por el LLM. `set_fields` de una imputación: `{"rating": n, "rating_source": "llm"}`. |
| F6 | Por grupo, en este orden: los `set` de campos completados en la canónica (se toma el valor **normalizado** de la copia), los `set` de `movie_id` de las reseñas, y los `delete` de las copias. Campos que se pueden completar: todos los de 01 §3.1 salvo `_id` e `imdb.id`. "Vacío" es `MISSING`, `None` o `[]`. |
| F7 | Por campo: si `same_value(raw, normalizado)`, no hay cambio. Si el campo está ausente y el normalizado es `None` (o `[]` en las listas), tampoco: no se materializa (A9). La excepción es `genres`: ausente → `[]` con registro. |
| F8 | `rating` string válido, `date` y `comment` basura. La fecha nueva es `clamp_future(normalize_review_date(raw), ahora)`: una sola regla y un solo registro `invalid_date` (A15). `clamp_future` vive en `rules/dates.py` y no en `normalize.py`, porque `normalize.py` implementa 06 §2, compartida con `catalog-api`, y esta regla es solo del sanitizer. Las fechas se comparan como `datetime` con zona. |

### 5.9 Validador e índices (F9)

- `create_index([("user_id", 1), ("movie_id", 1)], unique=True, name="uniq_user_movie")` y `create_index("imdb.id", unique=True, name="uniq_imdb_id")`. Crear un índice que ya existe con la misma definición no falla.
- `db.command("collMod", coll, validator=<schemas/coll.json>, validationLevel="strict", validationAction="error")`.
- `schemas/*.json` es una copia del JSON de 06 §3.1. Un test unitario extrae los bloques JSON de `docs/contratos/06-reglas-de-curacion.md` y verifica que sean idénticos a los archivos. Si alguien cambia el contrato sin actualizar el código (o al revés), el test falla.

### 5.10 Configuración

| Variable | Default (compose) | Uso |
|---|---|---|
| `MONGO_URI` | `mongodb://mongo:27017/peliculas-proyectos` | La base sale del URI. |
| `MONGO_TIMEOUT_S` | `10` | `serverSelectionTimeoutMS`. |
| `RABBITMQ_URI` | `amqp://app:app@rabbitmq:5672/` | `pika.URLParameters`. |
| `RABBITMQ_TIMEOUT_S` | `10` | Timeout de conexión de `pika`. |
| `LLM_ADAPTER_URL` | `http://llm-adapter:8000` | |
| `LLM_ADAPTER_TIMEOUT_S` | `90` | Timeout de `httpx`. |
| `LLM_ADAPTER_RETRY_S` | `5` | Espera fija entre reintentos ante un `503` de `llm-adapter` (spec A17). Número mayor que 0. |
| `RETRY_MAX_BACKOFF_S` | `30` | Tope del backoff. |
| `LLM_BATCH_SIZE` | `20` | Entero mayor o igual que 1. Se define una sola vez en el compose (ancla `x-llm-batch`) y la comparte `llm-adapter`, que la usa como máximo por pedido. |

`Config.from_env()` valida tipos y rangos al arrancar. Un valor inválido es un error de configuración: log `error` y `exit 1`.

### 5.11 Logs

`logging` de la biblioteca estándar con un `Formatter` propio que emite una línea JSON con `ts`, `level`, `service: "sanitizer"`, `msg` y los campos extra que se pasen (por ejemplo `phase`, `counts`). Qué se loguea está en spec §7.

### 5.12 Memoria y tiempos

- Cada fase carga como máximo una colección completa: unos 300 MB de diccionarios en el peor caso (`movies` con `fullplot`). Alcanza sin optimizar. Si hiciera falta, F1–F4 pueden leer con proyecciones y traer el documento completo solo para lo que se elimina.
- Fuera de F5, la curación tarda segundos: unos 16.000 confirms y bulk writes de 500. F5 depende del LLM, unas 107 llamadas.

---

## 6. Estrategia de tests

Tres niveles, con marcadores de `pytest`:

| Nivel | Marcador | Necesita | Qué cubre |
|---|---|---|---|
| Unitarios | *(ninguno)* | Nada | Reglas, planificación de cada fase, `record_id`, serialización, validación de respuestas del LLM, sincronía de los esquemas. |
| Integración | `integration` | Docker | Ciclo de vida (C1–C7), `executor` con P2, `publisher`, F9 contra Mongo real y el mini-dataset de punta a punta. |
| Dataset completo | `dataset` | Docker, unos minutos | Postcondiciones 1–17 y conteos (18) sobre los 81.330 documentos. |

### 6.1 Unitarios

- **Casos compartidos (P6):** `test_normalization_shared.py` carga `docs/contratos/normalization-test-cases.json` (por ruta relativa al repo), inyecta `reference_year` y convierte `released` a `datetime`. Genera un test por caso con su nombre: `title[leading_spaces]`, `year[negative_recoverable]`… Tiene que pasar el 100 %.
- **Un test por caso de la spec:** cada fila de las tablas de casos (F1.1 … F9.4) es un test con el mismo ID (`test_F4_3_...`). Así se ve qué casos de la spec están cubiertos. Los casos de F1–F8 se prueban contra las funciones de planificación con documentos armados en el test, sin Mongo.
- Vectores de `record_id` (§5.4), serialización (`7.0`, fechas, `ObjectId`, `NaN`) y `same_value` (`7` vs `7.0`, `True` vs `1`).

### 6.2 Integración (Testcontainers)

- **Mongo:** contenedor `mongo:8.0`, la misma imagen que el compose.
- **RabbitMQ:** contenedor `rabbitmq:4` con `rabbitmq/rabbitmq.conf` y `rabbitmq/definitions.json` montados igual que en el compose. Así los tests usan **exactamente** la topología del contrato 04, sin declarar nada a mano.
- **`llm-adapter` falso:** `pytest-httpserver` levanta un servidor HTTP real en el proceso de test, con respuestas programables por reseña: nota válida, `invalid_output`, omitida, `rating: 7`, sin `justification`, `503` durante las primeras N llamadas, o demora mayor que el timeout.
- **El sanitizer corre en el proceso de test** (`lifecycle.run(config)`), apuntando a los contenedores. Es más rápido que construir la imagen en cada test.
- **Lectura de lo publicado** (`support/rabbit_reader.py`): consume `auditor.curation-changes` y lee el stream `system.state` desde `first` (prefetch y ack manual, 02 §4).
- **Mini-dataset** (`tests/fixtures/mini/`): `movies.json` y `reviews.json` en Extended JSON, el mismo formato que el dataset, con al menos un documento por caso de la spec. Al lado, el resultado esperado: estado final de las colecciones y la lista de registros como `(category, action, collection, document_id, field)`.

| Test | Cómo |
|---|---|
| C1 warm start | Se inserta la marca; se verifica que no se publicó nada y que las colecciones no cambiaron. |
| C2 cold start | Mini-dataset de punta a punta; se compara con el resultado esperado y se corren las postcondiciones. |
| C5 | Se pausa el contenedor de RabbitMQ (`docker pause`) en medio de una fase y se reanuda: la curación termina igual. |
| C6 | El falso responde `503` las primeras N veces: termina igual, sin eliminar reseñas de más. |
| F9 | Los casos F9.1–F9.4 contra Mongo real, incluida una reseña como la que escribe `catalog-api`. |

### 6.3 Dataset completo

- Mongo se inicializa como en el compose: se monta `dataset/dataset` y se usa el `mongo-init.sh` de la cátedra.
- El `llm-adapter` falso es determinista sobre las 2.129 reseñas que llegan a F5: la nota sale de un hash del ID y una fracción fija de IDs responde `invalid_output`, para ejercitar también las eliminaciones.
- `support/postconditions.py` verifica las postcondiciones 1–17 con consultas a Mongo (`$type`, `$regex`, agregaciones). **No importa código del sanitizer**, para que la verificación sea independiente. Contra la base del compose no se puede correr desde el host, porque `mongo` solo está en `data_net`, que es interna; ahí se verifica con `docker compose exec mongo mongosh`.
- **Conteos (postcondición 18):** la primera corrida genera `tests/dataset/expected_counts.json`. Se revisa contra el anexo de la spec (§10) y se versiona. Desde ahí, el test compara exacto. Si un cambio de reglas mueve un conteo, se regenera a propósito y se actualiza la spec.

---

## 7. Docker

- Base `python:3.13-slim`. `uv` se copia desde su imagen oficial. Primero se instalan las dependencias desde `uv.lock` y después se copia `src/`, para aprovechar la caché de capas.
- Usuario sin privilegios. `CMD ["python", "-m", "sanitizer"]` dentro del entorno virtual.
- `.dockerignore` excluye `tests/`, los `.md` y `.venv/`. La imagen no lleva tests.
- Sin `EXPOSE` ni healthcheck: es un worker sin HTTP. El compose ya lo declara así.
- Cambio en `docker-compose.yml`: `LLM_BATCH_SIZE` se define en el ancla `x-llm-batch`, que usan `sanitizer` y `llm-adapter`.

## 8. Comandos de desarrollo

```sh
cd sanitizer
uv sync                                   # instala dependencias de desarrollo
uv run pytest                             # unitarios
uv run pytest -m integration              # necesita Docker
uv run pytest -m dataset                  # lento; dataset completo
uv run ruff check . && uv run ruff format --check .
```

---

## 9. Riesgos conocidos

| Riesgo | Mitigación |
|---|---|
| `7 == 7.0` en Python esconde el cambio de A10. | `same_value` compara tipos; tiene tests propios. |
| `bool` es un `int` en Python. | `type(v) is int` en las reglas; caso compartido `boolean_ignored`. |
| La conexión AMQP se cae durante una llamada larga al LLM (heartbeat). | Reconexión con reintento del mismo mensaje; `process_data_events()` entre lotes. |
| Un LLM lento hace largo el cold start (unas 107 llamadas secuenciales). | `LLM_BATCH_SIZE` configurable; si hiciera falta, concurrencia en F5 sin cambiar la spec. |
| En `/audit` puede verse `7 → 7` aunque el sanitizer emita `7.0`. | Depende del lenguaje del `auditor`; está avisado en la spec (F7). |
| El contrato y la copia del validador divergen. | Test de sincronía (§5.9). |
| `pika` 1.5 marca `BlockingConnection` como deprecada; se elimina en `pika` 2.0. | `pyproject.toml` acota `pika<2`. Si hubiera que migrar, el cambio queda encerrado en `infra/publisher.py`. |

---

## 10. Decisiones tomadas al planificar

| # | Tema | Decisión |
|---|---|---|
| P1 | `user_email` en el `before` de las reseñas eliminadas | Se incluye. `/audit` es una vista de administración y es lógico que quien audita vea el documento completo. La prohibición de 01 §3.2 vale para las lecturas públicas. Quedó en la spec como A14 y en 01 §3.2 y §3.4. |

---

## 11. Trazabilidad

| Spec | Módulos | Tests |
|---|---|---|
| §3 Ciclo de vida (C1, C2, C5–C7) y momento de referencia | `lifecycle.py`, `retry.py` | Integración C1, C2, C5–C7 |
| P2 Publicar antes de aplicar | `executor.py`, `infra/publisher.py` | Unitarios del executor (orden publicar → escribir) |
| P3, A10 Cambio real | `rules/compare.py` | Unitarios de `same_value` y F7.5–F7.6 |
| P4 Lo que se borra no se toca | Orden de fases en `lifecycle.py` | Integración C2 (cada eliminado tiene un solo registro) |
| P6 Reglas compartidas | `rules/normalize.py` | `test_normalization_shared.py` |
| P7, §6 Registros y mensajes | `model.py`, `serialization.py`, `infra/publisher.py` | Unitarios de serialización; integración C2 |
| F1–F8 | `phases/f1…f8` | Un test por caso de la spec |
| F9, A8 | `infra/mongo.py`, `schemas/` | Sincronía con 06 §3.1; integración F9.1–F9.4 |
| §8 Postcondiciones | — | `support/postconditions.py` (integración y dataset) |
