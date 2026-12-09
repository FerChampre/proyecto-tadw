# Proposal

## Why

`DCIC-Flix26` requiere el microservicio interno `recommender` (`RF-REC-01` a `RF-REC-05`) para servir recomendaciones personalizadas por usuario y películas similares en **`< 100 ms`** operando aislado en la red interna `app_net` (sin acceso a MongoDB, sin internet y sin GPU). Implementarlo con un motor híbrido en memoria RAM (TF-IDF basado en contenido + ALS explícito regularizado + baseline IMDb) alimentado por la exportación NDJSON de `catalog-api`, persistido atómicamente en `/data/model` y sincronizado asincrónicamente con `system.state` y `review.stored`, garantiza respuestas sub-10 ms tanto en *Cold Start* como en *Warm Start* sin degradar la disponibilidad al reiniciar.

## What Changes

- Se implementa el microservicio **`recommender/`** en **Python** dentro de `recommender/`, reemplazando el `Dockerfile` provisorio por una imagen HTTP escuchando en el puerto interno `8000` con `GET /health` y `HEALTHCHECK` HTTP.
- Se implementa la carga y validación defensiva (`app/data/`) del catálogo exportado por `catalog-api` (`GET /v1/export/movies` y `GET /v1/export/ratings` en NDJSON con tolerancia a Extended JSON crudo, descarte de anónimas/huérfanas y deduplicación por fecha más reciente), además del loader local para `LOCAL_DEV_MODE=true` y `benchmark.py`.
- Se implementa el motor híbrido en RAM (`app/engine/`):
  - **Baseline IMDb (`baseline.py`):** rating ponderado normalizado (`wr_norm`) y orden `popular_fallback`.
  - **Filtrado basado en contenido (`content_model.py`):** TF-IDF multi-campo calculado por lotes (`batch_size=1024`), reordenamiento Top-120 (`0.85` coseno + `0.15` IMDb WR) y almacenamiento Top-50 (`int32` + `float32`).
  - **Filtrado colaborativo (`collaborative_model.py`):** factorización ALS explícita regularizada con sesgos (`24` factores latentes, `12` iteraciones) sobre ratings observados `1..5` + *fold-in* analítico ante reseñas nuevas.
  - **Orquestador híbrido (`hybrid.py`):** combinación `85/15` con exclusión estricta de películas vistas y soporte thread-safe para `apply_review`.
- Se implementa la persistencia atómica sin `pickle` (`storage.py`, `*.tmp` + `fsync` + `os.replace`, `manifest.json` escrito al final) en `/data/model` más el log append-only `online_reviews.ndjson` para recuperar mutaciones en *Warm Start*.
- Se implementa la orquestación de ciclo de vida y mensajería RabbitMQ (`app/messaging/`): suscripción pasiva al stream `system.state` (`x-stream-offset: "first"`), entrenamiento automático tras `curation_finished` y publicación de `indexed` con *publisher confirms*, consumidor idempotente de `recommender.review-updates` (`review.stored`) con rechazo a DLQ en cargas inválidas, y logs JSON estructurados unificados (incluyendo `uvicorn.access` y `uvicorn.error` desde `app/__main__.py`).
- Se exponen los endpoints internos `GET /health`, `GET /v1/users/{user_id}/recommendations?limit=` y `GET /v1/movies/{movie_id}/similar?limit=` (`FastAPI` + manejo uniforme de errores JSON convirtiendo `422 -> 400`, y `503 not_ready` con `Retry-After` mientras el modelo no está listo), junto con `benchmark.py` y suite completa de tests en `tests/`.

## Capabilities

### New Capabilities
- `recommender`: Microservicio interno de recomendaciones híbridas en RAM para `DCIC-Flix26` con entrenamiento *Cold Start* desde `catalog-api`, recarga instantánea en *Warm Start* desde `/data/model`, actualización incremental en vivo ante `review.stored` y latencia `< 100 ms`.

### Modified Capabilities

## Impact

- **Código nuevo (estrictamente acotado):** directorio `recommender/` (`app/{api,data,engine,messaging}`, `app/{config,logging_config,main,__main__}.py`, `tests/`, `benchmark.py`, `Dockerfile`, `.dockerignore`, `.gitignore`).
- **Aislamiento de red y datos:** conectado únicamente a `app_net` (`internal: true`) con volumen persistente `recommender_model:/data/model`. **Cero acceso a MongoDB ni a internet.**
- **Dependencias externas:** consume `GET /v1/export/{movies,ratings}` de `catalog-api`, sigue `system.state` y `recommender.review-updates` en `rabbitmq` (definidos en `rabbitmq/definitions.json`, sin declarar ni alterar topología).
- **Configuración por entorno:** lee `PORT`, `LOG_LEVEL`, `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `CATALOG_API_URL`, `CATALOG_API_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S`, `MODEL_DIR`, `MIN_USER_RATINGS`, `LOCAL_DEV_MODE`, `LOCAL_DATA_DIR`, `ENABLE_REVIEW_CONSUMER` e hiperparámetros (`CONTENT_*`, `ALS_*`, `HYBRID_COLLAB_WEIGHT`).
