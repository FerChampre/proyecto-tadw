# Tasks

## 1. Configuración, logging y carga defensiva de datos

- [x] 1.1 Inicializar `recommender/` (`app/config.py`, `app/logging_config.py`, `app/__main__.py`) leyendo todas las variables de entorno con defaults de contrato y configurando logs JSON en `stdout` también para `uvicorn.access` y `uvicorn.error`.
- [x] 1.2 Implementar `app/data/validation.py` (`OBJECT_ID_RE`, `is_valid_user_id`, `parse_timestamp`, parsing defensivo de NDJSON canónico y Extended JSON crudo, descarte de reseñas anónimas/huérfanas y deduplicación por timestamp más reciente), `catalog_client.py` (streaming NDJSON con backoff exponencial) y `local_loader.py` para `LOCAL_DEV_MODE=true`.
- [x] 1.3 Verificar parsing, casos sucios y deduplicación en `tests/test_validation.py`.

## 2. Motor híbrido en RAM y persistencia atómica

- [x] 2.1 Implementar `app/engine/baseline.py` (IMDb Weighted Rating normalizado y `popular_fallback`) y `app/engine/content_model.py` (TF-IDF multi-campo por lotes con `batch_size=1024`, reordenamiento Top-120 con `0.85 * sim + 0.15 * wr_norm` y Top-50 en `int32`/`float32`).
- [x] 2.2 Implementar `app/engine/collaborative_model.py` (ALS explícito regularizado con sesgos en NumPy/SciPy, `24` factores latentes, evaluación RMSE y `fold_in_user`).
- [x] 2.3 Implementar `app/engine/hybrid.py` (`HybridRecommender` thread-safe con `RLock`, exclusión de películas vistas y `apply_review` idempotente por timestamp) y `app/engine/storage.py` (persistencia atómica `*.tmp` + `fsync` + `os.replace` sin `pickle`, más log append-only `online_reviews.ndjson`).
- [x] 2.4 Verificar similitud, exclusión de vistas, fallback, persistencia atómica y *fold-in* en `tests/test_engine.py`.

## 3. Orquestación RabbitMQ, máquina de estados y API HTTP

- [x] 3.1 Implementar `app/messaging/rabbitmq.py` (`SystemStateClient` sobre `system.state` desde `x-stream-offset: "first"` con publicación de `indexed` usando confirms), `review_consumer.py` (`recommender.review-updates` con validación estricta y rechazo a DLQ) y `state_machine.py` (`RecommenderCoordinator` para Cold Start, Warm Start, recuperación ante artefacto corrupto y reintento si catálogo vacío).
- [x] 3.2 Implementar `app/api/{routes.py,schemas.py,errors.py}` y `app/main.py` (`GET /health`, `GET /v1/users/{user_id}/recommendations`, `GET /v1/movies/{movie_id}/similar`, conversión `422 -> 400`, `404` y `503 not_ready` con `Retry-After`).
- [x] 3.3 Verificar máquina de estados y contratos HTTP en `tests/test_state_machine.py` y `tests/test_api.py`.

## 4. Benchmark y empaquetado inicial

- [x] 4.1 Implementar `recommender/benchmark.py` midiendo RMSE 80/20 (< `1.0`), tiempos de Cold/Warm Start, RSS, p50/p95/p99 HTTP (< `100 ms`) y latencia *fold-in*.
- [x] 4.2 Crear `recommender/Dockerfile`, `.dockerignore` y `.gitignore` exponiendo `:8000` con `HEALTHCHECK` HTTP y verificar `pytest -v`.
