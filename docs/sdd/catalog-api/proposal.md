## Why

`DCIC-Flix26` requiere un microservicio dedicado de catálogo e ingesta (`catalog-api`) que aísle el acceso a las colecciones `movies` y `reviews` de MongoDB detrás de una API HTTP interna de baja latencia y un consumidor asincrónico de RabbitMQ. Dado que el equipo trabaja en paralelo por microservicio sobre contratos ya cerrados (`docs/contratos/01..06`), implementar `catalog-api` de forma autónoma en `catalog-api/` desbloquea la integración con `backend` y `recommender` sin interferir con la infraestructura compartida ni con otros servicios.

## What Changes

- Se crea el microservicio `catalog-api` en Go 1.24 dentro de `catalog-api/`, con `Dockerfile` multi-stage ejecutándose como usuario no-root (`appuser`, UID `10001`), `.dockerignore` mínimo, puerto interno `8000`, `GET /health`, flag `-healthcheck`, `recoverMiddleware` y respuestas JSON estándar para `404` y `405`.
- Se implementan los endpoints HTTP `/v1` de consulta de películas (`GET /v1/movies` con `q`, filtro tolerante de `genre` para arreglos canónicos y cadenas sin curar en *Cold Start*, paginación y búsqueda por lote `ids`; `GET /v1/movies/{movie_id}`) y de reseñas (`GET /v1/movies/{movie_id}/reviews`, `GET /v1/users/{user_id}/reviews`) sin exponer `user_email` ni campos fuera de contrato.
- Se implementa la capa de lectura tolerante en vuelo para soportar el *Cold Start* sin errores `500`, siguiendo exactamente las reglas compartidas de `docs/contratos/06-reglas-de-curacion.md` §2 (dejando `reviews.comment` intacto hasta la curación del `sanitizer`) y validada contra `docs/contratos/normalization-test-cases.json`.
- Se implementan los endpoints de exportación en streaming NDJSON (`GET /v1/export/movies` y `GET /v1/export/ratings`), habilitados únicamente en los estados `curation_finished` e `indexed`.
- Se implementa el lector del stream `system.state` de RabbitMQ (`x-stream-offset: first`, ack manual y reconexión con backoff) para gobernar el estado operativo del servicio.
- Se implementa el consumidor de `catalog-api.review-ingest` (`review.submitted`), activo solo en `curation_finished` e `indexed`, con validación de esquema/película (DLQ ante errores permanentes), upsert atómico idempotente en `reviews` por `(user_id, movie_id)` mediante `FindOneAndUpdate` preservando el `submitted_at` más reciente con precisión de milisegundos, reintentos en proceso con backoff ante fallos transitorios y publicación del evento `review.stored` con *publisher confirms* cada vez que la reseña almacenada coincide con el mensaje procesado.

## Capabilities

### New Capabilities
- `catalog-api`: Microservicio interno de catálogo de películas, consulta de reseñas con lectura tolerante en *Cold Start*, exportación NDJSON para el recomendador e ingesta asincrónica idempotente de reseñas coordinada por la máquina de estados del sistema.

### Modified Capabilities

## Impact

- **Código nuevo (estrictamente acotado):** directorio `catalog-api/` (`cmd/`, `internal/`, `go.mod`, `go.sum`, `Dockerfile`, `.dockerignore` y tests unitarios).
- **Sin cambios en infraestructura compartida:** no modifica `rabbitmq/`, `dataset/` ni los contratos existentes en `docs/contratos/` (los tests consumen `docs/contratos/normalization-test-cases.json` en modo solo lectura).
- **Dependencias externas del servicio:** MongoDB (`peliculas-proyectos`, colecciones `movies` en solo lectura y `reviews` en lectura/escritura) y RabbitMQ (stream `system.state`, cola quorum `catalog-api.review-ingest`, exchange `reviews` para publicación de `review.stored`).
- **Configuración por entorno:** consume `MONGO_URI`, `MONGO_TIMEOUT_S`, `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S` y `PORT` (default `8000`).
