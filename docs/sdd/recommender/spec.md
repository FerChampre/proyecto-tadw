# Spec Delta

## Purpose

Define el contrato observable del microservicio interno `recommender` (`RF-REC-01` a `RF-REC-05`), encargado de entrenar y mantener en memoria un modelo híbrido de recomendaciones (contenido TF-IDF + ALS explícito + IMDb WR), coordinar el ciclo de vida vía `system.state` hasta publicar `indexed`, persistir el modelo en `/data/model` para *Warm Start*, consumir actualizaciones incrementales `review.stored` y responder recomendaciones y películas similares en `< 100 ms`.

## ADDED Requirements

### Requirement: Servidor HTTP interno, `/health` y sobre estándar de errores
El servicio SHALL escuchar en `:8000` (configurable mediante `PORT`), exponer `GET /health` devolviendo siempre `200 OK` con `{"status": "ok"}` independientemente de RabbitMQ, `catalog-api` o de si el modelo está cargado, y emitir todos los errores HTTP en el sobre JSON `{"error": {"code", "message", "details"}}` (convirtiendo errores `422` de validación de parámetros en `400 invalid_request`). Mientras `coordinator.engine` sea `None`, los endpoints funcionales (`/v1/*`) MUST responder `503 Service Unavailable`, cabecera `Retry-After: 5`, `error.code: "not_ready"` y `error.details.state` con el estado actual.

#### Scenario: Healthcheck activo mientras el modelo aún no está listo
- **WHEN** el servicio está inicializando o entrenando y se consulta `GET /health` y `GET /v1/users/usr_0001/recommendations`
- **THEN** `/health` responde `200 {"status": "ok"}` y `/recommendations` responde `503` con `error.code: "not_ready"`, cabecera `Retry-After` y `details.state`

### Requirement: Máquina de estados (`system.state`), Cold Start y Warm Start
El servicio SHALL suscribirse al stream `system.state` desde `x-stream-offset: "first"` con reconexión por backoff exponencial acotado por `RETRY_MAX_BACKOFF_S`.
- **Cold Start:** al alcanzar `curation_finished` sin artefacto válido en `MODEL_DIR` (`/data/model`), MUST exportar películas y reseñas desde `catalog-api` (`/v1/export/movies` y `/v1/export/ratings` en streaming NDJSON), entrenar el modelo híbrido, guardarlo atómicamente en `MODEL_DIR` (`manifest.json` escrito al final, `allow_pickle=False`) **antes** de publicar el evento `indexed` en `system.state` con *publisher confirms*.
- **Warm Start:** si `MODEL_DIR` ya contiene un artefacto válido y compatible al iniciar, MUST cargarlo desde disco sin re-exportar ni reentrenar, reproducir el log append-only `online_reviews.ndjson` y evitar republicar un `indexed` redundante si el stream ya contiene `indexed`. Si la carga desde disco falla o el artefacto está corrupto, MUST degradar automáticamente al flujo completo de entrenamiento.
- Si `catalog-api` devuelve un catálogo vacío en *Cold Start*, MUST reintentar con backoff antes de publicar `indexed`.

#### Scenario: Cold Start completo con persistencia previa a indexed
- **WHEN** `system.state` llega a `curation_finished` con `/data/model` vacío
- **THEN** `recommender` exporta desde `catalog-api`, entrena el modelo, persiste atómicamente los artefactos en `/data/model` y recién entonces publica `indexed` en `system.state`

#### Scenario: Warm Start desde volumen existente sin reentrenar
- **WHEN** `recommender` reinicia con un artefacto válido en `/data/model` y `system.state` ya registró `indexed`
- **THEN** carga los artefactos desde `/data/model`, reproduce `online_reviews.ndjson`, queda listo para servir y no republica `indexed`

### Requirement: Recomendaciones personalizadas y fallback (`GET /v1/users/{user_id}/recommendations`)
El servicio SHALL exponer `GET /v1/users/{user_id}/recommendations?limit=` (`1 <= limit <= 50`, por defecto `10`), respondiendo en `< 100 ms` con `{"strategy": "personalized"|"popular_fallback", "items": [{"movie_id": "...", "score": <float>}]}`.
- Si el usuario tiene al menos `MIN_USER_RATINGS` (`5`) reseñas válidas, MUST usar `strategy: "personalized"` combinando ALS normalizado (`0.85`) + IMDb WR (`0.15`).
- Si el usuario tiene menos de `MIN_USER_RATINGS` reseñas o no existe en el entrenamiento inicial, MUST usar `strategy: "popular_fallback"` ordenado por IMDb WR.
- En ambas estrategias MUST excluir estrictamente las películas que el usuario ya calificó.

#### Scenario: Usuario con historial vs usuario nuevo (popular_fallback)
- **WHEN** se consulta `/v1/users/usr_0001/recommendations?limit=10` (con `>= 5` votos) y `/v1/users/usr_9999/recommendations?limit=5` (sin historial)
- **THEN** `usr_0001` recibe hasta 10 ítems con `strategy: "personalized"` sin ninguna película ya vista, y `usr_9999` recibe 5 ítems con `strategy: "popular_fallback"`

### Requirement: Películas similares basadas en contenido y calidad (`GET /v1/movies/{movie_id}/similar`)
El servicio SHALL exponer `GET /v1/movies/{movie_id}/similar?limit=` (`1 <= limit <= 50`, por defecto `10`) validando `movie_id` contra `^[0-9a-f]{24}$` (`400 invalid_request` si falla). Si la película no existe en el índice, MUST responder `404 not_found`. Para películas válidas, MUST responder en `< 100 ms` con `{"items": [{"movie_id": "...", "score": <float>}]}` desde los vecinos Top-50 precomputados combinando similitud coseno TF-IDF (`0.85`) e IMDb WR (`0.15`), funcionando incluso para películas con 0 reseñas.

#### Scenario: Película inexistente o ID inválido en /similar
- **WHEN** se invoca `/v1/movies/abc/similar` o `/v1/movies/ffffffffffffffffffffffff/similar`
- **THEN** responde `400 invalid_request` para `"abc"` y `404 not_found` para el ObjectID inexistente

### Requirement: Consumo idempotente de `review.stored` y actualización en vivo (*fold-in*)
El servicio SHALL consumir mensajes de la cola `recommender.review-updates` con `prefetch_count` acotado y confirmación manual (`Ack`). MUST validar estrictamente `schema_version == 1`, `movie_id` (`OBJECT_ID_RE`), `user_id` (`usr_NNNN`), `rating` entero (`1..5`) y campo `date` obligatorio parseable; todo mensaje malformado o inválido MUST rechazarse con `reject(requeue=False)` hacia la DLQ. Para mensajes válidos, MUST aplicar deduplicación idempotente por `date` (ignorando reentregas o reseñas más antiguas para el mismo `(user_id, movie_id)`), excluir inmediatamente la película votada, recalcular el vector del usuario mediante *fold-in* analítico y persistir el delta en `online_reviews.ndjson`.

#### Scenario: Mensaje review.stored válido actualiza recomendaciones y rechaza payload corrupto a DLQ
- **WHEN** llega un evento `review.stored` válido de `usr_0001` sobre una película `M`, y luego un mensaje sin `date`
- **THEN** `M` queda excluida de futuras recomendaciones de `usr_0001` (con preferencias recalculadas vía *fold-in* y delta guardado en `online_reviews.ndjson`) y el mensaje sin `date` se rechaza hacia la DLQ sin reencolar

### Requirement: Calidad del modelo, logs JSON, configuración y aislamiento
El entrenamiento ALS en split aleatorio 80/20 sobre el dataset semilla MUST alcanzar `test_rmse < 1.0` superando al baseline de media global. Todos los logs (incluidos `uvicorn.access` y `uvicorn.error`) MUST emitirse por `stdout` en líneas JSON con `ts`, `level`, `service: "recommender"` y `msg`. El servicio SHALL configurarse por variables de entorno y MUST NOT importar drivers de MongoDB ni conectarse fuera de `app_net`.
