# `recommender` — Cambio 01: Búsqueda TF-IDF (`/v1/search`), precomputación Top-50, optimización y endurecimiento

**Estado:** implementado en `97e0b65` (`/v1/search` + artefacto v2) y `7478b89` (`SearchIndex` CSC, Top-50 precomputado O(1), durable-first `review.stored`, event loop no bloqueado y usuario no-root).  
**Cómo se lee.** Este documento describe **únicamente lo que cambia o se agrega** respecto de la especificación base ([spec.md](../../spec.md)).

---

## 1. Requisitos añadidos o modificados

### Requirement: Búsqueda híbrida en memoria (`GET /v1/search`) con `SearchIndex` CSC y artefacto v2
El servicio SHALL exponer `GET /v1/search?q=&genre=&year_from=&year_to=&limit=` (`limit` entre `1` y `50`, por defecto `8`) resuelto en `< 50 ms` desde memoria RAM sin consultar a MongoDB ni a `catalog-api`:
- **Validación de consulta:** `q` es opcional (`default=""`, hasta `300` caracteres) siempre que se envíe al menos uno de `{q, genre, year_from, year_to}`; si todos faltan o están vacíos responde `400 invalid_request` (`details.field: "q"`). `genre` debe pertenecer al catálogo cerrado de **25 géneros** (sin `reality-tv`; `400 invalid_request` si no coincide). `year_from` y `year_to` aceptan enteros en `1870..2100` con `year_from <= year_to`.
- **`SearchIndex` CSC y relevancia:** indexa hasta `50.000` términos en inglés (`stop_words=None` en el vectorizador para preservar títulos compuestos por *stopwords* como `"Up"` o `"It"`, y filtrado de *stopwords* inglesas únicamente en consultas de varias palabras) almacenando matriz **CSC** L2-normalizada en `float32`, aplicando máscara por género y rango `[year_from, year_to]`, y combinando similitud textual (`0.85`) + calidad IMDb WR (`0.15`), o ordenando por IMDb WR cuando `q == ""`.
- **Persistencia v2 sin `pickle`:** `ARTIFACT_SCHEMA_VERSION` sube de `1` a `2`, guardando `search_data`, `search_indices`, `search_indptr`, `search_idf` y `movie_years` en `model_arrays.npz` (`allow_pickle=False`), más `search_vocab` y `movie_genres` en `model_meta.json`. Un volumen v1 existente hace que `has_valid_model` devuelva `False` y regenere el modelo automáticamente en *Warm Start* sin disparar `sanitizer`.

#### Scenario: Búsqueda temática con filtros y relajación con `q=""`
- **WHEN** `chatbot` solicita `/v1/search?q=space+dream&genre=Sci-Fi&limit=8` o relaja a `/v1/search?genre=Sci-Fi&year_from=1990&year_to=1999&limit=8`
- **THEN** `recommender` responde `200 OK` en `< 50 ms` con hasta 8 `movie_id` válidos del catálogo cerrado `Sci-Fi` sin errores de validación

### Requirement: Precomputación Top-50 por usuario y handlers HTTP no bloqueantes
- Al finalizar `HybridRecommender.__init__` (tanto tras `fit` en *Cold Start* como tras `load_model` en *Warm Start*), `_build_user_top_cache` MUST precomputar por lotes (`mu + bu + bi + P @ Q.T`) el **Top-50** personalizado por usuario elegible para que `GET /v1/users/{user_id}/recommendations` responda en **O(1)** sin multiplicación matricial por petición. Ante `apply_review`, se refresca únicamente la entrada del usuario afectado.
- Todos los endpoints HTTP en `app/api/routes.py` SHALL declararse como funciones síncronas (`def`) para que FastAPI los ejecute en el *threadpool* y cómputo NumPy/SciPy nunca bloquee el *event loop* de Uvicorn; además `app/main.py` MUST NOT instanciar `create_app()` al momento de importarse el módulo.

### Requirement: Persistencia durable-first de `review.stored`, AMQP y transiciones monotónicas
- **Persistencia previa al estado en RAM (`review_consumer.py` / `hybrid.py`):** ante un mensaje `review.stored` válido, `apply_review` MUST ejecutar `append_online_review` (persistencia en `online_reviews.ndjson`) **antes** de confirmar la mutación en memoria, recalcular el vector del usuario (con `reg_bias` consistente en `fold_in_user`) y emitir `Ack` en RabbitMQ; si falla la persistencia en disco, aborta atómicamente sin alterar RAM ni hacer `Ack`.
- **Resiliencia de cola quorum (`x-delivery-limit: 5`):** si `engine is None` al llegar un mensaje en `recommender.review-updates`, el consumidor MUST esperar en proceso (`asyncio.sleep(0.25)`) en lugar de rechazar con `nack(requeue=True)` para no agotar `delivery-limit` y enviar mensajes válidos a la DLQ. Todo `finally` de cierre de conexión AMQP (`rabbitmq.py`, `review_consumer.py`) MUST envolver `await connection.close()` con `try/except Exception:`.
- **Máquina de estados monotónica (`state_machine.py`):** `_STATE_ORDER` MUST ignorar transiciones regresivas (por ejemplo `curation_finished` -> `curation_started` tras reconexiones o replays del stream), manteniendo `settle_warm_s = 0.5`.

### Requirement: Contenedor no-root y configuración de `pytest`
- `recommender/Dockerfile` MUST crear `appuser` (`uid 10001`, `gid 10001`) con propiedad sobre `/app` y `/data/model`, ejecutando bajo `USER appuser`.
- `recommender/pyproject.toml` MUST definir `[tool.pytest.ini_options]` (`testpaths = ["tests"]`, `pythonpath = ["."]`, `asyncio_mode = "auto"`, `asyncio_default_fixture_loop_scope = "function"`).
