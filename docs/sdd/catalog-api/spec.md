## Purpose

Define el contrato observable del microservicio interno `catalog-api`, responsable de exponer consultas de películas y reseñas sobre MongoDB (con lectura tolerante durante el *Cold Start*), exportar el catálogo curado en formato NDJSON para el recomendador e ingerir de forma asincrónica e idempotente nuevas reseñas desde RabbitMQ según la máquina de estados del sistema.

## ADDED Requirements

### Requirement: Endpoint de salud, seguridad de contenedor y servidor HTTP interno
El servicio SHALL escuchar peticiones HTTP en el puerto `8000` (configurable mediante `PORT`) ejecutándose como usuario no-root (`appuser`, UID `10001`), y MUST exponer `GET /health` devolviendo `200 OK` con `{"status": "ok"}` siempre que el proceso esté activo, independientemente del estado del sistema o de la disponibilidad temporal de MongoDB o RabbitMQ.

#### Scenario: Healthcheck con el servicio activo durante indisponibilidad de dependencias
- **WHEN** un cliente invoca `GET /health` mientras MongoDB o RabbitMQ no responden o el sistema está en estado `initializing`
- **THEN** el servicio responde `200 OK` con `Content-Type: application/json` y cuerpo `{"status": "ok"}`

### Requirement: Consulta paginada y filtrado del catálogo de películas
El servicio SHALL exponer `GET /v1/movies` con los parámetros opcionales `q`, `genre`, `page` y `page_size` devolviendo `Page<MovieSummary>` (`{"items": [...], "page": N, "page_size": M, "total": T}`). Cada `MovieSummary` MUST contener exactamente `id`, `title`, `year`, `genres`, `poster` e `imdb: {"rating": ...}` con nulos explícitos y `id` en formato hexadecimal de 24 caracteres en minúscula. El valor por defecto de `page` MUST ser `1`, el de `page_size` MUST ser `24` y su máximo MUST ser `100`. Los resultados paginados MUST ordenarse de forma determinista por `title` ascendente con desempate por `_id` ascendente para garantizar estabilidad entre páginas. El parámetro `q` SHALL buscar coincidencias de subcadena sin distinguir mayúsculas/minúsculas sobre `title`, y `genre` SHALL validarse contra el catálogo cerrado de 25 géneros y filtrarse de forma tolerante mediante coincidencia exacta por token delimitado (`^`, `$`, `,`, `|`, `/` y espacios laterales) sobre `genres`, de modo que coincida tanto con arreglos canónicos como con cadenas sucias durante el *Cold Start* sin generar falsos positivos por subcadena (por ejemplo `Music` no debe coincidir con `Musical`).

#### Scenario: Listado paginado con valores por defecto
- **WHEN** se invoca `GET /v1/movies` sin parámetros de consulta
- **THEN** el servicio responde `200 OK` con `page: 1`, `page_size: 24`, el total de documentos coincidentes y hasta 24 elementos en formato `MovieSummary`

#### Scenario: Filtrado por texto en título y género válido en arreglos o cadenas sin curar
- **WHEN** se invoca `GET /v1/movies?q=matrix&genre=Sci-Fi&page=1&page_size=10` durante operación normal o *Cold Start* (por ejemplo con `genres: ["Action", "Sci-Fi"]` o `genres: "Action | Sci-Fi"`)
- **THEN** el servicio responde `200 OK` con las películas cuyo título contiene `"matrix"` (sin distinguir mayúsculas) y cuyo campo `genres` contiene el token exacto `"Sci-Fi"`, sin incluir falsos positivos cuando un género sea prefijo de otro (`Music` vs `Musical`)

#### Scenario: Género fuera del catálogo cerrado o paginación inválida
- **WHEN** se invoca `GET /v1/movies?genre=InvalidGenre` o `GET /v1/movies?page=0` o `GET /v1/movies?page_size=101`
- **THEN** el servicio responde `400 Bad Request` con código de error `invalid_request` indicando el parámetro inválido en `details`

### Requirement: Consulta de películas por lote de identificadores
El servicio SHALL soportar `GET /v1/movies?ids=id1,id2,...` devolviendo `{"items": [MovieSummary]}` para hasta 100 identificadores en el mismo orden de primera aparición en que fueron solicitados, deduplicando identificadores repetidos, omitiendo los identificadores con formato válido que no existan en `movies` e ignorando cualquier otro parámetro de consulta (`q`, `genre`, `page`, `page_size`).

#### Scenario: Consulta por lote preserva el orden, deduplica y omite inexistentes
- **WHEN** se invoca `GET /v1/movies?ids=<idB>,<idInexistente>,<idA>,<idB>&genre=InvalidGenre`
- **THEN** el servicio ignora `genre`, responde `200 OK` y devuelve `{"items": [<MovieSummary de idB>, <MovieSummary de idA>]}` sin duplicados y en ese orden exacto

#### Scenario: Parámetro ids vacío, excedido o con formato inválido
- **WHEN** se invoca `GET /v1/movies?ids=` o con más de 100 identificadores o con algún identificador que no cumpla `^[0-9a-f]{24}$`
- **THEN** el servicio responde `400 Bad Request` con código de error `invalid_request`

### Requirement: Consulta de ficha de detalle de película
El servicio SHALL exponer `GET /v1/movies/{movie_id}` devolviendo `MovieDetail` con todos los campos canónicos del contrato (`id`, `title`, `year`, `runtime`, `genres`, `plot`, `fullplot`, `poster`, `cast`, `directors`, `writers`, `countries`, `languages`, `released`, `rated`, `type`, `imdb: {"id", "rating", "votes"}`). Los arreglos faltantes MUST devolverse como `[]`, los campos opcionales faltantes MUST devolverse como `null`, y los campos fuera del contrato (`awards`, `tomatoes`, `metacritic`, `lastupdated`, `num_mflix_comments`) MUST NOT exponerse.

#### Scenario: Película existente con campos opcionales faltantes
- **WHEN** se invoca `GET /v1/movies/{movie_id}` para una película existente que omite `fullplot`, `rated`, `writers` y conserva `tomatoes` en MongoDB
- **THEN** el servicio responde `200 OK` con `fullplot: null`, `rated: null`, `writers: []`, fechas en ISO-8601 UTC con `Z` y sin incluir `tomatoes` ni ningún campo fuera de contrato

#### Scenario: Identificador inválido o película inexistente
- **WHEN** se invoca `GET /v1/movies/no-es-hex`
- **THEN** el servicio responde `400 Bad Request` con código `invalid_request`

#### Scenario: Película no encontrada
- **WHEN** se invoca `GET /v1/movies/573a13a4f29313caabd99999` y ese identificador no existe en `movies`
- **THEN** el servicio responde `404 Not Found` con código `not_found`

### Requirement: Consulta paginada de reseñas por película y por usuario
El servicio SHALL exponer `GET /v1/movies/{movie_id}/reviews` y `GET /v1/users/{user_id}/reviews` devolviendo `Page<PublicReview>` ordenado por `date` descendente (con las fechas `null` al final y desempate estable por `_id` descendente). Cada `PublicReview` MUST incluir `id`, `movie_id`, `user_id`, `user_name`, `rating`, `rating_source`, `comment` y `date`, y MUST NEVER incluir `user_email`. `GET /v1/movies/{movie_id}/reviews` MUST verificar la existencia de la película en `movies` y responder `404 Not Found` si no existe. `GET /v1/users/{user_id}/reviews` MUST validar que `user_id` cumpla el formato de usuario válido del modelo canónico (`usr_0001` a `usr_2000`, rechazando `usr_0000` y valores fuera de rango) devolviendo `400 Bad Request` si no coincide, y MUST devolver una página vacía si el usuario válido no tiene reseñas.

#### Scenario: Reseñas de una película ordenadas por fecha con nulos al final y sin email
- **WHEN** se invoca `GET /v1/movies/{movie_id}/reviews?page=1&page_size=24` para una película existente con reseñas fechadas y reseñas con `date: null`
- **THEN** el servicio responde `200 OK` con las reseñas fechadas primero en orden descendente, las de `date: null` al final, `rating_source` explícito (`"llm"`, `"user"` o `null`) y sin el campo `user_email`

#### Scenario: Reseñas de una película inexistente
- **WHEN** se invoca `GET /v1/movies/{movie_id}/reviews` con un `movie_id` hexadecimal válido que no existe en `movies`
- **THEN** el servicio responde `404 Not Found` con código `not_found`

#### Scenario: Reseñas de un usuario con formato inválido o anónimo
- **WHEN** se invoca `GET /v1/users/invalid/reviews` o `GET /v1/users/usr_0000/reviews` o `GET /v1/users/usr_2001/reviews`
- **THEN** el servicio responde `400 Bad Request` con código `invalid_request`

#### Scenario: Usuario con formato válido sin reseñas registradas
- **WHEN** se invoca `GET /v1/users/usr_1999/reviews` y no existen documentos en `reviews` para ese usuario
- **THEN** el servicio responde `200 OK` con `{"items": [], "page": 1, "page_size": 24, "total": 0}`

### Requirement: Lectura tolerante durante el arranque en frío
El servicio SHALL leer documentos crudos o parcialmente saneados de `movies` y `reviews` durante los estados `initializing` y `curation_started` sin devolver errores `500` ni modificar la colección `movies`. La normalización en vuelo MUST cumplir exactamente las reglas determinísticas de `docs/contratos/06-reglas-de-curacion.md` §2 (`title`, `year` con fallback a `released`, `runtime`, `genres`, `imdb.rating`, `imdb.votes`, `reviews.rating`, `reviews.date`) y pasar el 100% de los casos definidos en `docs/contratos/normalization-test-cases.json`. El fallback de `year` desde `released` MUST aplicarse de forma consistente en listados (`MovieSummary`), detalle (`MovieDetail`) y exportación (`/v1/export/movies`) sin exponer `released` en las vistas donde no pertenece al contrato. El campo `reviews.comment` MUST devolverse tal cual proviene de MongoDB sin aplicar filtrado de spam en `catalog-api`.

#### Scenario: Película con year nulo recuperado desde released en listados y exportación
- **WHEN** MongoDB contiene una película con `year: null` y `released: 2001-06-29T00:00:00Z` y se consulta en `GET /v1/movies`, `GET /v1/movies?ids=...` o `GET /v1/export/movies`
- **THEN** el servicio devuelve `year: 2001` sin incluir el campo `released` en el JSON resultante

#### Scenario: Película con tipos sucios leída durante Cold Start
- **WHEN** MongoDB contiene una película con `title: "  Beastly"`, `year: -2004`, `runtime: "1h 30m"`, `genres: "Comedy|Drama"`, `imdb.rating: 70.0` e `imdb.votes: "1,208"`
- **THEN** el servicio devuelve en JSON `title: "Beastly"`, `year: 2004`, `runtime: 90`, `genres: ["Comedy", "Drama"]`, `imdb.rating: 7.0` e `imdb.votes: 1208` sin escribir en MongoDB

#### Scenario: Reseña con rating fuera de rango, fecha en milisegundos y comentario basura durante Cold Start
- **WHEN** MongoDB contiene una reseña con `rating: 999`, `date: 1707057516000`, `comment: "asdf"` y sin campo `rating_source`
- **THEN** el servicio devuelve `rating: null`, `date: "2024-02-04T14:38:36Z"`, `comment: "asdf"` y `rating_source: null`

### Requirement: Seguimiento del estado del sistema en el stream de RabbitMQ
El servicio SHALL consumir el stream `system.state` de RabbitMQ desde `x-stream-offset: first` utilizando `basic.qos` con prefetch mayor que cero y confirmación manual (`Ack`), sin declarar ni modificar la topología del broker. El estado inicial MUST ser `initializing` mientras el stream esté vacío y MUST actualizarse al campo `state` de cada mensaje válido con `schema_version: 1` (`curation_started`, `curation_finished`, `indexed`). Una vez alcanzado el estado `indexed`, este MUST ser terminal e irreversible (el servicio MUST NOT retroceder a estados anteriores). Ante pérdidas de conexión con RabbitMQ, el servicio MUST reconectar en segundo plano usando backoff exponencial con tope en `RETRY_MAX_BACKOFF_S` sin terminar el proceso, manteniendo `x-stream-offset: first` e ignorando mensajes cuyo `message_id` ya haya sido procesado en el proceso para evitar transiciones espurias o pausas innecesarias del consumidor de reseñas.

#### Scenario: Reconexión a RabbitMQ en estado indexed sin retroceso ni pausa
- **WHEN** el servicio ya se encuentra en estado `indexed`, pierde la conexión con RabbitMQ y al reconectar recibe nuevamente desde `first` el historial `curation_started` → `curation_finished` → `indexed` con los mismos `message_id`
- **THEN** el servicio confirma con `Ack` sin retroceder el estado ni detener el consumidor de reseñas y mantiene disponibles `/v1/export/*` en todo momento

#### Scenario: Arranque en frío con stream vacío y transiciones sucesivas
- **WHEN** el servicio inicia con el stream `system.state` vacío y luego llegan los mensajes `curation_started`, `curation_finished` e `indexed`
- **THEN** el estado interno progresa `initializing` → `curation_started` → `curation_finished` → `indexed`, confirmando cada mensaje con `Ack` manual

#### Scenario: Arranque en caliente con historial previo en el stream
- **WHEN** el servicio inicia y el stream `system.state` ya contiene los mensajes históricos terminando en `indexed`
- **THEN** el servicio reproduce desde `first`, adopta el estado `indexed` y habilita inmediatamente la exportación y el consumidor de reseñas

### Requirement: Exportación en streaming NDJSON para el recomendador
El servicio SHALL exponer `GET /v1/export/movies` y `GET /v1/export/ratings` con `Content-Type: application/x-ndjson`, escribiendo un objeto JSON canónico por línea en streaming sin cargar la colección completa en memoria. El streaming completo MUST regirse por el contexto y cancelación de la petición HTTP del cliente y MUST NOT abortarse por el límite de timeout de operaciones puntuales (`MONGO_TIMEOUT_S`). Ambos endpoints MUST estar disponibles únicamente cuando el estado del sistema sea `curation_finished` o `indexed`; en `initializing` o `curation_started` MUST responder `503 Service Unavailable` con código `not_ready`, cabecera `Retry-After` y `details.state` igual al estado actual.

#### Scenario: Exportación bloqueada durante la curación
- **WHEN** `recommender` invoca `GET /v1/export/movies` o `GET /v1/export/ratings` mientras el estado es `initializing` o `curation_started`
- **THEN** el servicio responde `503 Service Unavailable` con `Retry-After`, `error.code: "not_ready"` y `error.details.state` reflejando el estado actual

#### Scenario: Exportación NDJSON de películas y calificaciones tras la curación
- **WHEN** el estado es `curation_finished` o `indexed` y se invocan `GET /v1/export/movies` y `GET /v1/export/ratings`
- **THEN** el servicio responde `200 OK` con `Content-Type: application/x-ndjson`, emitiendo en `/v1/export/movies` líneas con `id`, `title`, `year`, `genres`, `directors`, `cast`, `writers`, `countries`, `languages`, `plot`, `imdb: {"rating", "votes"}`, `type`, y en `/v1/export/ratings` líneas con `user_id`, `movie_id`, `rating`, `date`

### Requirement: Ingesta asincrónica idempotente de reseñas desde RabbitMQ
El servicio SHALL consumir mensajes `review.submitted` de la cola `catalog-api.review-ingest` únicamente mientras el estado del sistema sea `curation_finished` o `indexed`, manteniendo el consumidor detenido o pausado en `initializing` y `curation_started`. Por cada mensaje, el consumidor MUST validar JSON válido, `schema_version == 1`, `movie_id` hexadecimal de 24 caracteres, `user_id` en el rango `usr_0001`..`usr_2000`, `user_name` y `user_email` no vacíos, `rating` entero `1..5`, `comment` recortado de 1 a 2000 caracteres y `submitted_at` RFC 3339 válido (conservando precisión de milisegundos), además de verificar que `movie_id` exista en `movies`. Ante un error permanente, MUST rechazar sin reencolar (`Nack`/`Reject` con `requeue: false`) para derivar el mensaje a `catalog-api.review-ingest.dlq`. Si es válido, MUST ejecutar un upsert atómico e idempotente en `reviews` por `(user_id, movie_id)` (`FindOneAndUpdate` con pipeline `$replaceWith`) que solo inserte o actualice cuando no exista reseña previa, su `date` sea `null` o su `date` sea estrictamente menor que `submitted_at`, persistiendo `date` como BSON Date UTC (milisegundos) y `rating_source: "user"`, y confirmando con `Ack` manual recién después de persistir. Ante errores transitorios de MongoDB, MUST reintentar dentro del proceso con backoff exponencial hasta `RETRY_MAX_BACKOFF_S` sin hacer `Ack` ni descartar el mensaje.

#### Scenario: Consumidor detenido durante curación y activado al finalizar
- **WHEN** existen mensajes en `catalog-api.review-ingest` mientras el estado es `curation_started` y luego llega `curation_finished`
- **THEN** el servicio no procesa ningún mensaje durante `curation_started` y comienza a consumir y persistir automáticamente al transitar a `curation_finished`

#### Scenario: Upsert idempotente ante mensaje más reciente y mensaje obsoleto
- **WHEN** ya existe una reseña para `(usr_0042, movieA)` con `date: 2026-12-02T10:00:00.500Z` y llega un mensaje `review.submitted` con `submitted_at: 2026-12-01T10:00:00.000Z` (más viejo)
- **THEN** el servicio no sobrescribe el documento existente en `reviews`, no emite `review.stored` y confirma el mensaje con `Ack` manual

#### Scenario: Mensaje inválido o película inexistente enviado a DLQ
- **WHEN** llega a `catalog-api.review-ingest` un mensaje con `schema_version: 2`, JSON corrupto, `rating: 6`, `comment` vacío o un `movie_id` que no existe en `movies`
- **THEN** el servicio registra el error en logs y rechaza el mensaje con `requeue: false` para que RabbitMQ lo enrute a `catalog-api.review-ingest.dlq`

#### Scenario: Error transitorio de MongoDB durante la ingesta
- **WHEN** MongoDB falla por timeout o desconexión temporal al intentar persistir una reseña válida
- **THEN** el servicio no hace `Ack` ni envía a DLQ, reintenta dentro del proceso con backoff exponencial acotado por `RETRY_MAX_BACKOFF_S` y hace `Ack` recién cuando la persistencia tiene éxito

### Requirement: Publicación del evento review.stored con tolerancia a reentrega tras caída
Cuando un upsert de `review.submitted` deja en `reviews` el estado correspondiente al mensaje recibido (tanto en inserción/actualización inicial como en una reentrega cuyo `date` y `rating` almacenados coinciden tras una caída previa antes de confirmar al broker), el servicio MUST publicar el evento `review.stored` (`schema_version: 1`, `emitted_by: "catalog-api"`, `movie_id`, `user_id`, `rating`, `date` en `RFC3339Nano` truncado a milisegundos, `emitted_at` con milisegundos) en el exchange `reviews` con `delivery_mode: 2` y *publisher confirms*, esperando la confirmación del broker antes de hacer `Ack` del mensaje `review.submitted`. Si el mensaje recibido resulta obsoleto (existe una reseña con `date` posterior o mismo timestamp y distinto rating), el servicio MUST hacer `Ack` sin publicar `review.stored`.

#### Scenario: Publicación tras inserción o reentrega recuperada y omisión ante mensaje obsoleto
- **WHEN** llega una reseña nueva o reentregada cuyo estado persistido coincide en `date` (al milisegundo) y `rating`
- **THEN** el servicio publica `review.stored` con *publisher confirms* antes de hacer `Ack`; si la reseña almacenada corresponde a un voto más reciente, hace `Ack` sin publicar `review.stored`

### Requirement: Errores estándar, protección contra panics, configuración por entorno y logs estructurados
Todas las respuestas de error HTTP MUST usar el sobre JSON `{"error": {"code": "...", "message": "...", "details": ...}}` con los códigos de contrato (`invalid_request`, `not_found`, `not_ready`, `dependency_unavailable`, `internal_error`). Una ruta desconocida MUST responder `404 Not Found` con `error.code: "not_found"`, un método HTTP distinto de `GET` sobre rutas definidas MUST responder `405 Method Not Allowed` con cabecera `Allow: GET` y `error.code: "invalid_request"`, y cualquier panic en un handler MUST ser capturado devolviendo `500 Internal Server Error` con `error.code: "internal_error"` sin exponer texto plano ni detalles internos. Ante indisponibilidad o timeout de MongoDB en peticiones HTTP, el servicio MUST responder `503 Service Unavailable` con código `dependency_unavailable` y cabecera `Retry-After`. Toda la configuración MUST leerse de variables de entorno (`MONGO_URI`, `MONGO_TIMEOUT_S`, `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S`, `PORT`) con valores por defecto funcionales sin requerir archivo `.env`. Los logs MUST emitirse por `stdout` en formato de una línea JSON por evento incluyendo al menos `ts`, `level`, `service: "catalog-api"` y `msg`.

#### Scenario: Ruta inexistente, método no permitido o panic en handler HTTP
- **WHEN** un cliente invoca `GET /v1/unknown`, `POST /v1/movies` o ocurre un panic inesperado durante la atención de un endpoint
- **THEN** el servicio responde siempre JSON con el sobre estándar (`404 not_found`, `405 invalid_request` con `Allow: GET`, y `500 internal_error` registrando el evento de error en `stdout`)

#### Scenario: Timeout o caída de MongoDB en una consulta HTTP
- **WHEN** se invoca `GET /v1/movies` y MongoDB no responde dentro de `MONGO_TIMEOUT_S`
- **THEN** el servicio responde `503 Service Unavailable` con cabecera `Retry-After`, `error.code: "dependency_unavailable"` y registra un evento JSON en `stdout` con `service: "catalog-api"` y `level: "error"`
