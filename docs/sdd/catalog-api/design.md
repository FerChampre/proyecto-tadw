## Context

`catalog-api` es el microservicio interno de lectura del catálogo e ingesta asincrónica de reseñas de **DCIC-Flix26** (ver `proposal.md` y `spec.md`). Convive en las redes internas `app_net` y `data_net` junto con MongoDB (`peliculas-proyectos`), RabbitMQ (topología predeclarada por `rabbitmq/definitions.json`), `backend` y `recommender`.

Restricciones técnicas clave del entorno:
- No existe código compartido entre servicios (cada microservicio elige su lenguaje); la consistencia con `sanitizer` se garantiza ejecutando `docs/contratos/normalization-test-cases.json`.
- El cambio está acotado estrictamente a `catalog-api/`; no modifica `rabbitmq/definitions.json` ni `dataset/`.
- Durante el *Cold Start*, MongoDB contiene datos crudos heterogéneos y el `sanitizer` modifica `movies` y `reviews` en paralelo, por lo que `catalog-api` debe tolerar tipos mixtos en lectura (incluyendo `genres` en cadena) y abstenerse de consumir `catalog-api.review-ingest` hasta `curation_finished`.
- El `Dockerfile` debe escuchar en `:8000` como usuario no-root (`appuser`, UID `10001`) y ofrecer un mecanismo autocontenido para healthchecks de Docker Compose.

## Goals / Non-Goals

**Goals:**
- Baja latencia y alta concurrencia en lecturas HTTP (`GET /v1/movies`, detalle, hidratación por `ids` y reseñas), incluso con filtros de género durante el *Cold Start*.
- Streaming NDJSON de `/v1/export/movies` y `/v1/export/ratings` con consumo de memoria constante $O(1)$ sobre ~80.000 documentos.
- Coordinación segura y sin condiciones de carrera entre el servidor HTTP, el suscriptor al stream `system.state` y el consumidor condicional de `catalog-api.review-ingest` dentro de un único binario/contenedor.
- Persistencia atómica e idempotente de reseñas en MongoDB 8.0 compatible con el validador `$jsonSchema` estricto aplicado tras la curación, preservando precisión de milisegundos y mitigando la ventana dual-write de `review.stored`.
- 100% de cobertura determinística sobre `docs/contratos/normalization-test-cases.json` y pruebas unitarias ejecutables vía contenedor oficial de Go.

**Non-Goals:**
- No implementa limpieza persistente de `movies`, detección de spam en `reviews.comment` ni auditoría (responsabilidad de `sanitizer` y `auditor`).
- No declara ni modifica exchanges, colas o streams en RabbitMQ (los carga `definitions.json`).
- No incluye autenticación de MongoDB ni generación de `rabbitmq/` (fuera del alcance del servicio).
- No implementa caché en memoria del catálogo (las lecturas van directo a MongoDB para reflejar cambios del `sanitizer` y nuevas reseñas de inmediato).

## Decisions

### 1. Stack en Go con librería estándar HTTP y drivers oficiales
- **Decisión:** Go 1.24, servidor `net/http`, `log/slog` con `JSONHandler` a `stdout`, `go.mongodb.org/mongo-driver/v2` y `github.com/rabbitmq/amqp091-go`.
- **Justificación:** Minimiza latencia en lecturas, evita frameworks innecesarios, produce un binario estático liviano y resuelve limpiamente concurrencia entre HTTP + 2 flujos AMQP con goroutines y `context.Context`.
- **Alternativas descartadas:** Python/FastAPI (mayor overhead de CPU/memoria en lectura de alto volumen y manejo más delicado de streams AMQP) y Node.js/Fastify (Go ofrece mejor predictibilidad de latencia y menor huella de contenedor).

### 2. Estructura modular y abstracción de interfaces para testabilidad
- **Decisión:** Organizar `catalog-api/` en:
  - `cmd/catalog-api/main.go`: parseo de flag `-healthcheck`, wiring de dependencias, inicio de servidor HTTP y supervisores RabbitMQ, apagado ordenado con `SIGINT`/`SIGTERM`.
  - `internal/config`: carga y validación de `MONGO_URI`, `MONGO_TIMEOUT_S`, `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S` y `PORT` (default `8000`).
  - `internal/logging`: configuración de `slog` con claves `ts` (renombrando `time`), `level` (en minúscula), `service: "catalog-api"` y `msg`.
  - `internal/state`: máquina de estados thread-safe (`sync.RWMutex` + canal de notificación no bloqueante de tamaño 1) con valor inicial `initializing`, estado `indexed` terminal/irreversible y registro de `message_id` ya procesados para evitar *flapping* en reconexiones.
  - `internal/normalizer`: mapeo puro desde `bson.M` crudo hacia `MovieSummary`, `MovieDetail`, `PublicReview`, `ExportMovie` y `ExportRating`, aplicando las reglas de `docs/contratos/06-reglas-de-curacion.md` §2.
  - `internal/repository`: repositorio MongoDB detrás de interfaces (`CatalogReader`, `ReviewWriter`) para permitir tests unitarios sin depender de Mongo vivo.
  - `internal/messaging`: supervisor de conexión AMQP con backoff exponencial, lector del stream `system.state`, gestor start/stop del consumidor `catalog-api.review-ingest` y publicador de `review.stored`.
  - `internal/httpapi`: router HTTP con middleware de recuperación de panics y respuestas JSON `404`/`405`, handlers HTTP, validación estricta de parámetros, paginación y streaming NDJSON.
- **Justificación:** Desacopla HTTP y lógica de dominio de los drivers de red, permitiendo probar cada capa aisladamente y compartir exactamente el mismo `normalizer` en todas las lecturas y exportaciones.

### 3. Consultas en MongoDB optimizadas y matching tolerante de género en *Cold Start*
- **Decisión:**
  - `GET /v1/movies?q=&genre=`: filtro de `genres` mediante regex delimitado por frontera de token `(?:^|[,|/])\s*` + `regexp.QuoteMeta(genre)` + `\s*(?:$|[,|/])`, filtro `{ title: { $regex: regexp.QuoteMeta(q), $options: "i" } }` escapando metacaracteres para evitar inyección de regex, y `sort: { title: 1, _id: 1 }` determinista (aprovechando el índice `{ title: 1 }` de `mongo-init.sh`). La proyección de `MovieSummary` incluye internamente `released: 1` exclusivamente para el fallback de `year` sin serializar `released` en la respuesta JSON.
  - `GET /v1/movies?ids=...`: deduplica los IDs solicitados preservando su orden de primera aparición, ejecuta una sola consulta `{ _id: { $in: objectIDs } }` (proyectando también `released: 1` internamente) y reordena en memoria por mapa `id → MovieSummary`.
  - `GET /v1/movies/{movie_id}/reviews`: primero verifica existencia en `movies` con `FindOne` proyectando solo `_id` (devolviendo `404` si no existe), y luego pagina `reviews` con proyección excluyendo `user_email` (`{ user_email: 0 }`) y `sort: { date: -1, _id: -1 }`.
  - `GET /v1/users/{user_id}/reviews`: valida el rango de formato canónico `usr_0001..usr_2000` (rechazando `usr_0000` y valores fuera de rango con `400`) en la capa HTTP y pagina `reviews` excluyendo `user_email` en la proyección con `sort: { date: -1, _id: -1 }`.
  - **Propagación de timeouts:** todas las operaciones puntuales (`Find`, `FindOne`, `CountDocuments`, `FindOneAndUpdate`) usan `context.WithTimeout(r.Context(), MONGO_TIMEOUT_S)`, heredando la cancelación del cliente (p. ej. 5 s desde `backend`).
- **Justificación:** En MongoDB `$regex` se evalúa tanto sobre cadenas escalares como sobre elementos de arreglos, por lo que el regex delimitado recupera películas curadas (`["Action", "Sci-Fi"]`) y películas sin curar (`"Action | Sci-Fi"`, `"Drama, Sci-Fi"`) alineado con `NormalizeGenres` y sin falsos positivos entre `Music` y `Musical`. El orden descendente de tipos BSON coloca `Date` arriba y `Null`/ausente al final sin aggregation pipelines costosos.
- **Alternativas descartadas:** Igualdad exacta `{ genres: <genre> }` (omitía ~780 películas durante el *Cold Start*), `$regex` sin delimitadores (confundía `Music` con `Musical`), o `sort: { _id: 1 }` en `GET /v1/movies`.

### 4. Decodificación tolerante sobre `bson.M` sin structs rígidos de entrada
- **Decisión:** Leer documentos crudos de `movies` y `reviews` en `bson.M` (o `bson.Raw`) en lugar de deserializarlos directo a structs tipados de Go, y pasarlos por `internal/normalizer`.
- **Justificación:** `mongo-driver` falla al decodificar un string `"2010è"` en un campo Go `int` o un `int64` epoch ms en `time.Time`. Leer en `bson.M` garantiza que ningún tipo inesperado dispare un error `500` durante el *Cold Start*.
- **Validación cruzada:** Un test dedicado (`internal/normalizer/shared_cases_test.go`) carga `docs/contratos/normalization-test-cases.json` (resuelto desde la raíz del repo o vía variable `NORMALIZATION_TEST_CASES`) y ejecuta los 99 casos usando `reference_year: 2026`.

### 5. Streaming NDJSON con cursor, `http.Flusher` y timeouts desacoplados
- **Decisión:** `/v1/export/movies` y `/v1/export/ratings` verifican primero `state.CanExport()` (`curation_finished` o `indexed`). Abren el cursor de MongoDB atado directamente a `r.Context()` (sin capar el stream entero a `MONGO_TIMEOUT_S=10s`), con proyección restringida a los campos exportados más `released: 1` en `/v1/export/movies` (solo para fallback de `year`, sin exponer `released` en JSON) y sin `user_email` en `/v1/export/ratings`. En `http.Server` se configuran `ReadHeaderTimeout` e `IdleTimeout` sin un `WriteTimeout` global corto, y los handlers de exportación limpian explícitamente el write deadline mediante `http.NewResponseController(w).SetWriteDeadline(time.Time{})`. Fijan `Content-Type: application/x-ndjson` y escriben cada documento normalizado con `json.NewEncoder(w)` haciendo `Flush()` periódico (cada 100 documentos y al final).
- **Justificación:** Mantiene el uso de memoria constante, evita cortes prematuros al exportar ~80.000 documentos bajo carga (respetando `CATALOG_API_TIMEOUT_S=120` del `recommender`) y cancela el cursor de inmediato si el cliente cierra la conexión.

### 6. Upsert atómico idempotente de reseñas con `FindOneAndUpdate`, `$replaceWith` y milisegundos
- **Decisión:** Al procesar `review.submitted`, tras validar payload (aceptando `submitted_at` con milisegundos) y verificar existencia de `movie_id` en `movies`, ejecutar una única operación `reviews.FindOneAndUpdate` con `upsert: true`, `ReturnDocument: options.After`, proyección `{ date: 1, rating: 1 }` y pipeline de una etapa `$replaceWith` condicional sobre `{ user_id, movie_id }`:
  1. Evalúa condición `($type($date) == "missing") || ($date == null) || ($date < submittedAt)`.
  2. Si es verdadera, reemplaza el documento preservando `_id` cuando ya existe (`_id: "$_id"`, que en inserción queda ausente para que Mongo genere un nuevo `ObjectId`) y fijando el documento canónico completo (`movie_id`, `user_id`, `user_name`, `user_email`, `rating`, `rating_source: "user"`, `comment` recortado y `date: submittedAt`).
  3. Si es falsa (mensaje duplicado u obsoleto), devuelve `$$ROOT` intacto sin campos auxiliares ni `$unset`.
  4. Determina si corresponde publicar `review.stored` mediante `IsStoredReviewCurrent(after.Date, after.Rating, input)`: devuelve `true` cuando el documento final en Mongo coincide en timestamp (resolución de milisegundos de `bson.DateTime`) y `rating` con la entrega actual.
- **Justificación:** Mantiene un único round-trip atómico inmune a carreras y errores `E11000`, evita que dos reseñas dentro del mismo segundo se pisen por truncamiento, y mitiga la ventana dual-write: si el proceso cae después de persistir en Mongo y antes de confirmar `review.stored` en RabbitMQ, la reentrega de `review.submitted` detecta `IsStoredReviewCurrent == true` y completa la publicación de `review.stored` antes de emitir `Ack`.
- **Alternativas descartadas:** `UpdateOne` comprobando `UpsertedCount > 0 || ModifiedCount > 0` (si el proceso caía antes del publish de `review.stored`, la reentrega obtenía `ModifiedCount == 0` y perdía el evento); leer-comparar-escribir en dos queries (susceptible a carreras).

### 7. Coordinación de goroutines AMQP y publicación de `review.stored`
- **Decisión:**
  - **Lector de `system.state`:** usa su propio canal AMQP con `Qos(10, 0, false)` y `Consume("system.state", ..., autoAck=false, args=amqp.Table{"x-stream-offset": "first"})`. Si se corta la conexión, reconecta con backoff exponencial (`1s, 2s, 4s...` hasta `RETRY_MAX_BACKOFF_S`) manteniendo `x-stream-offset: "first"`. Para evitar *flapping* en el replay histórico, `internal/state` ignora cualquier `message_id` ya procesado en el proceso y trata `indexed` como terminal/irreversible.
  - **Gestor de `catalog-api.review-ingest`:** escucha las notificaciones de `internal/state`. Cuando el estado entra en `curation_finished` o `indexed`, lanza el consumidor sobre un canal dedicado (`Qos(10, 0, false)`, `autoAck: false`); si el estado volviera a `curation_started`, cancela el sub-contexto del consumidor y cierra su canal inmediatamente.
  - **Publicador de `review.stored`:** usa un canal dedicado en modo `Confirm(false)`, publica en el exchange `reviews` con routing key `review.stored`, `DeliveryMode: amqp.Persistent`, `ContentType: "application/json"` y fechas `RFC3339Nano` truncadas a milisegundos, esperando la confirmación del broker dentro de `RABBITMQ_TIMEOUT_S` antes de emitir `Ack` del mensaje original.
  - **Errores transitorios vs. permanentes:** JSON inválido, `schema_version != 1`, violaciones de rango/formato o `movie_id` inexistente → `Nack(false, false)` (DLQ). Fallos de red/timeout con MongoDB o confirmación fallida al publicar `review.stored` → bucle de reintento dentro del proceso con backoff exponencial hasta `RETRY_MAX_BACKOFF_S`, respetando cancelación del contexto.

### 8. Rutas HTTP, `recoverMiddleware` y respuestas `404`/`405` en JSON
- **Decisión:** Registrar los patrones en `http.ServeMux` sin prefijo de método envueltos en `requireMethods(..., http.MethodGet)`, un catch-all `"/"` para `handleNotFound`, y `recoverMiddleware` alrededor del mux capturando panics (re-lanzando `http.ErrAbortHandler`) y respondiendo `500 internal_error` en JSON.
- **Justificación:** Evita que `ServeMux` de Go 1.22+ emita `404`/`405` en texto plano y homologa el comportamiento defensivo con `backend`, `auditor` y `translator`.

### 9. `Dockerfile` multi-stage, `.dockerignore`, ejecución no-root y healthcheck autocontenido
- **Decisión:** `Dockerfile` con etapa `builder` (`golang:1.24-alpine`, `CGO_ENABLED=0`) y etapa final mínima (`alpine:3.21` con `ca-certificates` y usuario `appuser` UID `10001`), acompañado de `catalog-api/.dockerignore`. El propio binario acepta `-healthcheck` (`GET http://127.0.0.1:8000/health`) para `HEALTHCHECK` sin utilidades externas.

## Risks / Trade-offs

- **[Costo de `$regex` en `genres` sobre `movies`]** → El catálogo completo en DCIC-Flix26 tiene ~2.500–25.000 documentos (y `mongo-init.sh` no define índice sobre `genres`), por lo que el regex delimitado mantiene latencia baja y elimina la pérdida de ~780 películas sucias durante el *Cold Start* sin falsos positivos.
- **[`sort: { title: 1, _id: 1 }` agrupa títulos con espacios al inicio durante *Cold Start*]** → Las ~417 películas con espacios iniciales aparecen al principio de la página 1 mientras corre el `sanitizer`, y se normalizan automáticamente al terminar la curación; se acepta por mejor UX alfabética en operación normal.
- **[Ventana residual en reentrega dual-write con dos votos idénticos exactos al milisegundo]** → El uso de milisegundos y `IsStoredReviewCurrent` recupera caídas antes del publish de `review.stored`; un evento adicional de `review.stored` frente a duplicado idéntico sigue siendo idempotente para `recommender` sin requerir un *Transactional Outbox*.
- **[Fallo a mitad del streaming NDJSON tras enviar encabezados `200 OK`]** → En HTTP no se puede cambiar el código de estado una vez comenzado el cuerpo; se registra el error en `stdout` y se corta la conexión para que `recommender` detecte el stream truncado y reintente con backoff.
- **[`docker build ./catalog-api` tiene contexto restringido a `catalog-api/`]** → El build de producción no depende de archivos fuera de `catalog-api/`; el test contra `docs/contratos/normalization-test-cases.json` se ejecuta montando `docs/` en contenedor Go (o localmente con Go).
