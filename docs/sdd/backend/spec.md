# Spec Delta

## Purpose

Define el contrato observable del microservicio `backend` (`RF-BE-01` a `RF-BE-06`), punto único de entrada HTTP (`/api/*`) para `frontend`, encargado de seguir el estado del sistema en RabbitMQ, servir la lista fija de 2.000 usuarios y el catálogo cerrado de géneros, mediar consultas hacia `catalog-api` y `auditor`, orquestar e hidratar recomendaciones desde `recommender` y validar/publicar reseñas asincrónicas (`review.submitted`) con confirmación del broker.

## ADDED Requirements

### Requirement: Servidor HTTP, healthcheck, ruteo y sobre uniforme de errores
El servicio SHALL escuchar peticiones HTTP en el puerto `8000` (configurable mediante `PORT`) y MUST exponer `GET /health` (fuera del prefijo `/api`) respondiendo `200 OK` con `Content-Type: application/json` y cuerpo `{"status": "ok"}` siempre que el proceso esté activo, independientemente del estado del sistema o de la disponibilidad de RabbitMQ, `catalog-api`, `recommender` o `auditor`. Todas las rutas funcionales de API SHALL servirse bajo el prefijo `/api` sin número de versión. Todas las respuestas de error HTTP MUST usar el sobre JSON `{"error": {"code": "...", "message": "...", "details": ...}}` con los códigos de contrato (`invalid_request`, `not_found`, `not_ready`, `dependency_unavailable`, `internal_error`). Toda respuesta `503` MUST incluir la cabecera `Retry-After` (en segundos). Una ruta no definida MUST responder `404 Not Found` en JSON con `error.code: "not_found"`, y una ruta definida invocada con un método HTTP no permitido MUST responder `405 Method Not Allowed` en JSON con cabecera `Allow` y `error.code: "invalid_request"` (nunca respuestas en texto plano).

#### Scenario: Healthcheck independiente de dependencias
- **WHEN** un cliente invoca `GET /health` mientras RabbitMQ o cualquiera de los servicios internos no responde
- **THEN** el servicio responde `200 OK` con `Content-Type: application/json` y cuerpo `{"status": "ok"}`

#### Scenario: Ruta inexistente o método HTTP no permitido
- **WHEN** un cliente invoca `GET /api/unknown` o `DELETE /api/movies`
- **THEN** `GET /api/unknown` responde `404 Not Found` con `error.code: "not_found"` en JSON, y `DELETE /api/movies` responde `405 Method Not Allowed` con cabecera `Allow: GET` y `error.code: "invalid_request"` en JSON

### Requirement: Seguimiento del stream system.state y exposición de GET /api/status
El servicio SHALL suscribirse de forma pasiva al stream `system.state` de RabbitMQ desde `x-stream-offset: "first"` con `basic.qos` > 0 y confirmación manual (`Ack`), sin declarar ni modificar exchanges, colas ni bindings en el broker. Ante desconexiones o indisponibilidad de RabbitMQ, MUST reconectar dentro del proceso con backoff exponencial acotado por `RETRY_MAX_BACKOFF_S` sin terminar el proceso. El estado inicial MUST ser `initializing`; el servicio MUST ignorar (registrando advertencia y confirmando `Ack`) mensajes malformados, con `schema_version != 1` o estados desconocidos, deduplicar por `message_id` y nunca retroceder una vez alcanzado el estado `indexed`. El servicio MUST exponer `GET /api/status` en todo momento respondiendo `200 OK` con `{"state": "<estado>", "features": {"vote": <bool>, "recommendations": <bool>}}`, donde `features.vote` es `true` únicamente en `curation_finished` e `indexed`, y `features.recommendations` es `true` únicamente en `indexed`.

#### Scenario: Progresión de estados en Cold Start reflejada en GET /api/status
- **WHEN** el stream `system.state` está vacío, luego recibe `curation_started`, luego `curation_finished` y finalmente `indexed`
- **THEN** `GET /api/status` devuelve sucesivamente `initializing` (`vote: false, recommendations: false`), `curation_started` (`vote: false, recommendations: false`), `curation_finished` (`vote: true, recommendations: false`) e `indexed` (`vote: true, recommendations: true`)

#### Scenario: Reconexión resiliente ante caída de RabbitMQ sin retroceso desde indexed
- **WHEN** el servicio alcanzó el estado `indexed` y pierde la conexión con RabbitMQ o recibe un mensaje repetido o con `schema_version: 2`
- **THEN** el servicio mantiene `state: "indexed"`, reconecta con backoff exponencial acotado por `RETRY_MAX_BACKOFF_S` y no termina el proceso

### Requirement: Lista fija de 2.000 usuarios (D2/D9), GET /api/users y GET /api/genres
El servicio SHALL cargar en memoria una lista fija y determinista de los `2.000` usuarios válidos (`usr_0001` a `usr_2000`, excluyendo `usr_0000` y cadenas vacías), generada automáticamente a partir de `dataset/dataset/reviews.json.gz` y ordenada por `user_id`, manteniendo cada `user_id` asociado a su `user_name` y `user_email`. El servicio MUST exponer `GET /api/users` en todos los estados respondiendo `200 OK` con `{"items": [{"user_id": "...", "user_name": "..."}]}` ordenado por `user_id` y MUST NOT exponer `user_email` en la respuesta. El servicio MUST exponer `GET /api/genres` en todos los estados respondiendo `200 OK` con `{"items": [...]}` conteniendo los 25 géneros del catálogo cerrado (`Action`, `Adventure`, `Animation`, `Biography`, `Comedy`, `Crime`, `Documentary`, `Drama`, `Family`, `Fantasy`, `Film-Noir`, `History`, `Horror`, `Music`, `Musical`, `Mystery`, `News`, `Romance`, `Sci-Fi`, `Short`, `Sport`, `Talk-Show`, `Thriller`, `War`, `Western`).

#### Scenario: Consulta del selector de usuarios sin exposición de email
- **WHEN** un cliente invoca `GET /api/users` en cualquier estado del sistema
- **THEN** el servicio responde `200 OK` con los 2.000 usuarios en `items`, cada uno con `user_id` y `user_name` únicamente, sin el campo `user_email`

#### Scenario: Consulta del catálogo cerrado de géneros
- **WHEN** un cliente invoca `GET /api/genres` en cualquier estado del sistema
- **THEN** el servicio responde `200 OK` con `items` conteniendo exactamente los 25 géneros del catálogo cerrado

### Requirement: Mediación de consultas de catálogo y reseñas hacia catalog-api
El servicio SHALL exponer en todos los estados del sistema (incluido *Cold Start* durante `initializing` y `curation_started`): `GET /api/movies`, `GET /api/movies/{movie_id}`, `GET /api/movies/{movie_id}/reviews` y `GET /api/users/{user_id}/reviews`, delegando las consultas a `catalog-api` con timeout `CATALOG_API_TIMEOUT_S`. Para `GET /api/movies?q=&genre=&page=&page_size=`, MUST validar que `genre` (si está presente y no es vacío) pertenezca al catálogo cerrado de 25 géneros, que `page` sea entero `>= 1` (por defecto `1`) y `page_size` entero entre `1` y `100` (por defecto `24`), e ignorar cualquier parámetro `ids` en la consulta pública. Para rutas con `{movie_id}`, MUST validar el formato `^[0-9a-f]{24}$` respondiendo `400 invalid_request` si es inválido. Para `GET /api/users/{user_id}/reviews`, MUST validar el formato `^usr_[0-9]{4}$` respondiendo `400 invalid_request` si es inválido y verificar que el `user_id` exista en la lista fija de 2.000 usuarios respondiendo `404 not_found` si no pertenece a la lista. Ante `404` de `catalog-api` MUST responder `404 not_found`; ante timeout, error de red o respuesta `5xx` de `catalog-api` MUST responder `503 dependency_unavailable` con cabecera `Retry-After`.

#### Scenario: Listado de películas con género inválido o parámetro ids ignorado
- **WHEN** un cliente invoca `GET /api/movies?genre=Cyberpunk`
- **THEN** el servicio responde `400 Bad Request` con `error.code: "invalid_request"` y `details.field: "genre"` sin invocar a `catalog-api`

#### Scenario: Historial de reseñas para usuario con formato válido pero inexistente en ruta
- **WHEN** un cliente invoca `GET /api/users/usr_0000/reviews` o `GET /api/users/usr_9999/reviews`
- **THEN** el servicio responde `404 Not Found` con `error.code: "not_found"` sin invocar a `catalog-api`

#### Scenario: Indisponibilidad o timeout de catalog-api
- **WHEN** un cliente invoca `GET /api/movies/{movie_id}` con ID hexadecimal válido y `catalog-api` no responde dentro de `CATALOG_API_TIMEOUT_S` o devuelve `503`
- **THEN** el servicio responde `503 Service Unavailable` con cabecera `Retry-After` y `error.code: "dependency_unavailable"`

### Requirement: Validación y publicación asincrónica de reseñas en POST /api/movies/{movie_id}/reviews
El servicio SHALL exponer `POST /api/movies/{movie_id}/reviews`. Mientras el estado del sistema sea `initializing` o `curation_started`, MUST rechazar la petición con `503 Service Unavailable`, cabecera `Retry-After`, `error.code: "not_ready"` y `error.details.state` con el estado actual. Desde `curation_finished` (inclusive en `indexed`), MUST validar: `movie_id` de ruta (`^[0-9a-f]{24}$`, si falla `400 invalid_request`), cuerpo JSON estricto sin datos sobrantes, `user_id` presente en la lista fija de 2.000 usuarios (si falta o no existe en la lista, `400 invalid_request` con `details.field: "user_id"`), `rating` entero estricto entre `1` y `5` (rechazando flotantes, cadenas, booleanos o nulos con `400 invalid_request`), y `comment` cadena cuya longitud tras recortar espacios iniciales y finales esté entre `1` y `2000` caracteres (`400 invalid_request` en caso contrario). Superada la validación local, MUST verificar la existencia de la película en `catalog-api` (`GET /v1/movies/{movie_id}`): si no existe responder `404 not_found`, y si `catalog-api` falla o agota su timeout responder `503 dependency_unavailable`. Luego MUST completar `user_name` y `user_email` desde la lista fija de usuarios, generar `message_id` (UUID) y marcas `submitted_at` y `emitted_at` en formato ISO-8601 UTC con `Z`, y publicar el mensaje `review.submitted` (`schema_version: 1`, `emitted_by: "backend"`, `comment` recortado, `delivery_mode: 2`, `content_type: "application/json"`) en el exchange `reviews` con routing key `review.submitted` esperando *publisher confirm* dentro de `RABBITMQ_TIMEOUT_S`. El servicio MUST responder `202 Accepted` con `{"message_id": "<uuid>"}` únicamente tras recibir confirmación del broker; si RabbitMQ rechaza o no confirma dentro del timeout, MUST responder `503 dependency_unavailable` con cabecera `Retry-After`. El servicio MUST NOT escribir ni consultar MongoDB directamente.

#### Scenario: Bloqueo de emisión de reseñas durante la curación
- **WHEN** el estado del sistema es `curation_started` y se envía `POST /api/movies/{movie_id}/reviews`
- **THEN** el servicio responde `503 Service Unavailable` con cabecera `Retry-After`, `error.code: "not_ready"` y `error.details.state: "curation_started"`

#### Scenario: Usuario fuera de lista o rating no entero en el cuerpo de reseña
- **WHEN** el estado es `curation_finished` y se envía `POST /api/movies/{movie_id}/reviews` con `user_id: "usr_0000"`, `rating: "4"`, `rating: 4.5` o `comment: "   "`
- **THEN** el servicio responde `400 Bad Request` con `error.code: "invalid_request"` indicando el campo inválido en `details` y no publica ningún mensaje en RabbitMQ

#### Scenario: Publicación confirmada por RabbitMQ en estado curation_finished
- **WHEN** el estado es `curation_finished`, la película existe en `catalog-api`, los datos son válidos y RabbitMQ confirma la publicación de `review.submitted` con `user_name` y `user_email` completados
- **THEN** el servicio responde `202 Accepted` con `{"message_id": "<uuid>"}`

#### Scenario: Fallo o timeout de publisher confirm en RabbitMQ
- **WHEN** RabbitMQ no está disponible o no confirma el mensaje dentro de `RABBITMQ_TIMEOUT_S`
- **THEN** el servicio responde `503 Service Unavailable` con cabecera `Retry-After` y `error.code: "dependency_unavailable"`

### Requirement: Orquestación e hidratación de recomendaciones y películas similares
El servicio SHALL exponer `GET /api/users/{user_id}/recommendations?limit=` y `GET /api/movies/{movie_id}/similar?limit=`. Mientras el estado del sistema sea `initializing`, `curation_started` o `curation_finished`, MUST rechazar ambas peticiones con `503 Service Unavailable`, cabecera `Retry-After`, `error.code: "not_ready"` y `error.details.state` con el estado actual. En estado `indexed`, MUST validar `limit` (entero `1..50`, por defecto `10`), `user_id` en ruta (`400` si formato inválido, `404` si no está en la lista fija de 2.000 usuarios) o `movie_id` en ruta (`^[0-9a-f]{24}$`, `400` si inválido), y consultar respectivamente `/v1/users/{user_id}/recommendations?limit=...` o `/v1/movies/{movie_id}/similar?limit=...` en `recommender` con timeout `RECOMMENDER_TIMEOUT_S`. Si `recommender` responde `404` (película fuera del modelo en `/similar`), MUST responder `404 not_found`. Si `recommender` responde `503` (incluido `503 not_ready` mientras recarga el modelo en *Warm Start*), `5xx`, cuerpo inválido o agota su timeout, el backend MUST NOT reenviar `503 not_ready` y MUST responder `503 dependency_unavailable` con cabecera `Retry-After`. Con los ítems devueltos por `recommender`, si la lista es vacía MUST devolverla sin consultar a `catalog-api`; si contiene ítems, MUST hidratarlos invocando `catalog-api GET /v1/movies?ids=...` con timeout `CATALOG_API_TIMEOUT_S`, conservando el orden y `score` devueltos por `recommender`, omitiendo limpiamente los IDs que `catalog-api` no devuelva, y retornando `{"strategy": "...", "items": [...]}` en recomendaciones de usuario o `{"items": [...]}` en películas similares. Si `catalog-api` falla o agota su timeout durante la hidratación, MUST responder `503 dependency_unavailable` con cabecera `Retry-After`.

#### Scenario: Recomendaciones bloqueadas hasta alcanzar estado indexed
- **WHEN** el estado del sistema es `curation_finished` y se invoca `GET /api/users/usr_0001/recommendations` o `GET /api/movies/573a13a4f29313caabd10527/similar`
- **THEN** el servicio responde `503 Service Unavailable` con cabecera `Retry-After`, `error.code: "not_ready"` y `error.details.state: "curation_finished"`

#### Scenario: Traducción de 503 not_ready del recomendador en Warm Start
- **WHEN** el estado del sistema es `indexed` y `recommender` responde `503 not_ready` porque aún está cargando el modelo desde su volumen
- **THEN** el backend responde `503 Service Unavailable` con cabecera `Retry-After` y `error.code: "dependency_unavailable"` (nunca `not_ready`)

#### Scenario: Hidratación exitosa preservando orden, strategy y score
- **WHEN** el estado es `indexed`, `recommender` devuelve `strategy: "personalized"` con ítems `[m2 (0.95), m1 (0.80)]` y `catalog-api /v1/movies?ids=m2,m1` devuelve los resúmenes de `m1` y `m2`
- **THEN** el servicio responde `200 OK` con `strategy: "personalized"` y `items` en el orden `[m2, m1]`, cada uno combinando los campos de `MovieSummary` con su `score`

### Requirement: Proxy de consultas de auditoría hacia auditor
El servicio SHALL exponer `GET /api/audit/summary` y `GET /api/audit/records` en todos los estados del sistema, delegando en `auditor` (`/v1/summary` y `/v1/records` reenviando los parámetros de consulta) con timeout `AUDITOR_TIMEOUT_S`. MUST preservar las respuestas `200 OK` y `400 invalid_request` de `auditor`, y responder `503 dependency_unavailable` con cabecera `Retry-After` ante timeouts, fallos de red o respuestas `5xx` de `auditor`.

#### Scenario: Reenvío de métricas y filtros de auditoría
- **WHEN** un cliente invoca `GET /api/audit/records?source=llm&page=1&page_size=24`
- **THEN** el servicio consulta `auditor /v1/records?source=llm&page=1&page_size=24` y devuelve `200 OK` con la página de registros recibida, o `400 invalid_request` si `auditor` rechaza los parámetros

### Requirement: Configuración por entorno, logs JSON y aislamiento de datos
El servicio SHALL leer toda su configuración desde variables de entorno (`PORT` por defecto `8000`, `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S`, `CATALOG_API_URL`, `CATALOG_API_TIMEOUT_S`, `RECOMMENDER_URL`, `RECOMMENDER_TIMEOUT_S`, `AUDITOR_URL`, `AUDITOR_TIMEOUT_S`) con valores por defecto compatibles con `docker-compose.yml` sin requerir `.env`. Los logs MUST emitirse por `stdout` en una línea JSON por evento con al menos `ts`, `level` (`debug`/`info`/`warn`/`error`), `service: "backend"` y `msg`. El servicio MUST NOT importar ni conectarse a MongoDB.

#### Scenario: Formato de logs estructurados en stdout
- **WHEN** el servicio inicia, actualiza `system.state` o registra una falla de dependencia
- **THEN** emite una línea JSON válida en `stdout` con `ts` (ISO-8601 UTC), `level` en minúscula, `service: "backend"` y `msg`
