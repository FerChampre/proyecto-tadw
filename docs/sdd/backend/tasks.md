# Tasks

## 1. Inicialización del módulo Go, configuración y observabilidad

- [x] 1.1 Inicializar el módulo Go (`backend/go.mod`) con Go 1.24, las dependencias (`github.com/rabbitmq/amqp091-go`, `github.com/google/uuid`) y la estructura de directorios `cmd/{backend,gen-users}` e `internal/{config,logging,state,users,genres,clients,messaging,httpapi}`; verificar que `go list ./...` resuelva sin errores (localmente o vía `golang:1.24-alpine`).
- [x] 1.2 Implementar `internal/config` para leer y validar `PORT` (por defecto `8000`), `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S`, `CATALOG_API_URL`, `CATALOG_API_TIMEOUT_S`, `RECOMMENDER_URL`, `RECOMMENDER_TIMEOUT_S`, `AUDITOR_URL` y `AUDITOR_TIMEOUT_S` con valores por defecto compatibles con `docker-compose.yml` sin `.env`, y verificar defaults, overrides y valores inválidos con `go test ./internal/config/...`.
- [x] 1.3 Implementar `internal/logging` sobre `log/slog` emitiendo líneas JSON por `stdout` con `ts` (ISO-8601 UTC), `level` en minúscula (`debug`/`info`/`warn`/`error`), `service: "backend"` y `msg`, y verificar el formato JSON resultante con `go test ./internal/logging/...`.

## 2. Lista fija de 2.000 usuarios (D2/D9) y catálogo cerrado de géneros

- [x] 2.1 Implementar `cmd/gen-users/main.go` para leer `dataset/dataset/reviews.json.gz`, filtrar `user_id` válidos (`usr_0001` a `usr_2000`, excluyendo `usr_0000` y `""`), verificar ausencia de conflictos de `(user_name, user_email)` y generar `internal/users/users.json` ordenado por `user_id`; ejecutar el generador y comprobar exactamente `2.000` registros.
- [x] 2.2 Implementar `internal/users` con `//go:embed users.json`, mapa en memoria para lookup O(1) con `user_email`, lista preconstruida `[]PublicUser` sin `user_email`, validación de formato `^usr_[0-9]{4}$` y tests unitarios en `go test ./internal/users/...` que incluyan verificación de sincronización contra `../../dataset/dataset/reviews.json.gz` cuando esté presente.
- [x] 2.3 Implementar `internal/genres` con los 25 géneros cerrados de `docs/contratos/01-modelo-canonico.md` §3.1.1 y helper `IsValid`, verificando la lista exacta y casos límite con `go test ./internal/genres/...`.

## 3. Estado del sistema y mensajería RabbitMQ

- [x] 3.1 Implementar `internal/state` con `Tracker` thread-safe (`initializing`, `curation_started`, `curation_finished`, `indexed`), método `Features()` (`vote`, `recommendations`), deduplicación por `message_id` y transición terminal en `indexed`, y verificar todas las transiciones y concurrencia con `go test -race ./internal/state/...`.
- [x] 3.2 Implementar en `internal/messaging` el helper `Backoff` exponencial acotado por `RETRY_MAX_BACKOFF_S` y el consumidor pasivo del stream `system.state` (`x-stream-offset: "first"`, `basic.qos` > 0, `Ack` manual, sin declarar topología, ignorando con log `warn` mensajes malformados o con `schema_version != 1`) con reconexión resiliente; verificar manejo de mensajes y backoff con `go test ./internal/messaging/...`.
- [x] 3.3 Implementar `ReviewSubmittedPublisher` en `internal/messaging` en modo *publisher confirms* sobre el exchange `reviews` y routing key `review.submitted` (`delivery_mode: 2`, `content_type: "application/json"`, timeout `RABBITMQ_TIMEOUT_S`, serializado por mutex con reconexión perezosa), y verificar serialización del sobre `review.submitted` y manejo de confirmaciones/fallos mediante tests unitarios con `go test ./internal/messaging/...`.

## 4. Clientes HTTP internos (`catalog-api`, `recommender`, `auditor`)

- [x] 4.1 Implementar en `internal/clients` las interfaces (`CatalogClient`, `RecommenderClient`, `AuditorClient`) y sus clientes HTTP con timeouts por dependencia (`CATALOG_API_TIMEOUT_S`, `RECOMMENDER_TIMEOUT_S`, `AUDITOR_TIMEOUT_S`), mapeando respuestas `200`, `400`, `404` y errores transitorios (`5xx`, timeout, error de red o JSON inválido) incluyendo los `503` de `recommender`; verificar todos los endpoints y mapeos de error mediante `httptest.Server` con `go test ./internal/clients/...`.

## 5. API HTTP pública (`/health` y `/api/*`)

- [x] 5.1 Implementar en `internal/httpapi` el router `net/http` con patrones sin método, guarda de métodos permitidos (`405` con `Allow` e `invalid_request`), fallback `/` (`404 not_found`), middleware de `recover`, sobre uniforme de error JSON y `Retry-After` en todo `503`, más `GET /health`, `GET /api/status`, `GET /api/users` (sin `user_email`) y `GET /api/genres`; verificar con `httptest` en `go test ./internal/httpapi/...`.
- [x] 5.2 Implementar los handlers de mediación (`GET /api/movies` ignorando `ids`, `GET /api/movies/{movie_id}`, `GET /api/movies/{movie_id}/reviews`, `GET /api/users/{user_id}/reviews`, `GET /api/audit/summary`, `GET /api/audit/records`) con validación estricta (`^[0-9a-f]{24}$`, `^usr_[0-9]{4}$` -> `400`, usuario válido ausente en lista -> `404`, `genre` en catálogo cerrado, paginación `page`/`page_size`), y verificar todos los escenarios con `httptest` en `go test ./internal/httpapi/...`.
- [x] 5.3 Implementar `POST /api/movies/{movie_id}/reviews` (gate de estado `curation_finished`/`indexed`, decodificación JSON estricta con `strictInt` para `rating` `1..5`, `user_id` en lista fija -> `400` si falta o no existe, `comment` recortado `1..2000`, verificación de película en `catalog-api`, enriquecimiento `user_name`/`user_email`, publicación con *publisher confirms* -> `202 {"message_id"}` o `503 dependency_unavailable`) y verificar todos los caminos con `httptest` en `go test ./internal/httpapi/...`.
- [x] 5.4 Implementar `GET /api/users/{user_id}/recommendations` y `GET /api/movies/{movie_id}/similar` (gate exclusivo en `indexed`, `limit` `1..50` default `10`, traducción obligatoria de `503 not_ready` de `recommender` a `503 dependency_unavailable`, skip de `catalog-api` si `items` vacío e hidratación en orden por `GET /v1/movies?ids=...` conservando `strategy` y `score`) y verificar todos los escenarios con `httptest` en `go test ./internal/httpapi/...`.

## 6. Entrypoint, Dockerfile y verificación integral

- [x] 6.1 Implementar `cmd/backend/main.go` integrando el flag `-healthcheck` (`GET http://127.0.0.1:<PORT>/health`), arranque no bloqueante del servidor HTTP en `:8000`, consumidor de `system.state` y apagado ordenado ante `SIGINT`/`SIGTERM`; verificar compilación con `go build ./cmd/backend`.
- [x] 6.2 Reemplazar `backend/Dockerfile` por una imagen multi-stage (`golang:1.24-alpine` → `alpine:3.21` con `ca-certificates`) y agregar `backend/.dockerignore`, exponiendo `:8000` y `HEALTHCHECK` con `-healthcheck`; verificar que `docker build ./backend` finalice con éxito y que `GET /health` responda `200 {"status":"ok"}` en contenedor aislado.
- [x] 6.3 Ejecutar la suite completa (`go test -race -v ./...`, localmente o en contenedor `golang:1.24-alpine`) comprobando que todos los tests pasan, que no hay dependencias de MongoDB en `go.mod` y que no se modificaron archivos fuera de `backend/`.
