# Design

## Context

`backend` es el microservicio Gateway / BFF público de **DCIC-Flix26** (ver `proposal.md` y `specs/backend/spec.md`). Convive en las redes Docker `frontend_net` (junto con `frontend`, que redirige `/api/*` sin reescribir rutas hacia `http://backend:8000`) y `app_net` interna (junto con `catalog-api`, `recommender`, `auditor` y `rabbitmq`). No tiene acceso a `data_net` ni a MongoDB.

Restricciones técnicas del entorno:
- El cambio está acotado estrictamente a `backend/`; no modifica `docker-compose.yml`, `rabbitmq/definitions.json`, `dataset/`, `frontend/` ni los documentos de `docs/`.
- Todas las variables de entorno necesarias (`RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S`, `CATALOG_API_URL`, `CATALOG_API_TIMEOUT_S`, `RECOMMENDER_URL`, `RECOMMENDER_TIMEOUT_S`, `AUDITOR_URL`, `AUDITOR_TIMEOUT_S`) ya están definidas en `docker-compose.yml` sin requerir `.env`.
- La topología de RabbitMQ (`system.state` tipo stream y exchange `reviews` tipo topic con binding `review.submitted`) ya existe en `rabbitmq/definitions.json`; ningún servicio debe declararla ni alterarla.
- En `dataset/dataset/reviews.json.gz` existen exactamente `2.000` usuarios válidos (`usr_0001` a `usr_2000`) con cero conflictos entre `user_id`, `user_name` y `user_email`, más `usr_0000` y cadenas vacías que deben excluirse.

## Goals / Non-Goals

**Goals:**
- Exponer una API pública `/api/*` consistente, validada estrictamente y con latencia mínima sobre los servicios internos.
- Garantizar la ingesta confiable de `review.submitted` mediante *publisher confirms* y seguimiento resiliente de `system.state`.
- Mantener la lista fija de 2.000 usuarios sincronizada y verificable contra el dataset semilla sin acoplar el contenedor en runtime a `dataset/`.
- Lograr una base modular en Go 1.24 100 % testeable mediante interfaces y `httptest`, sin requerir RabbitMQ ni servicios HTTP vivos en tests unitarios.

**Non-Goals:**
- No implementa acceso a MongoDB ni drivers de base de datos.
- No declara ni modifica exchanges, colas ni bindings en RabbitMQ.
- No implementa CORS (el navegador habla únicamente con `frontend` en `:8080`, que hace proxy hacia `backend`).
- No implementa capacidades opcionales de LLM en UI (`RF-LLM-01` traducción multilingüe ni `RF-LLM-02` chat cinéfilo), reservadas para una iteración posterior.

## Decisions

### 1. Stack en Go 1.24 con librería estándar HTTP y drivers oficiales
- **Decisión:** Implementar en Go 1.24 usando `net/http` (ruteo nativo de Go 1.22+), `log/slog` (`JSONHandler` hacia `stdout` con `ts`, `level` en minúscula, `service: "backend"`, `msg`), `github.com/rabbitmq/amqp091-go` y `github.com/google/uuid`.
- **Justificación:** Mantiene coherencia estilística y operativa con los 3 servicios HTTP/infra existentes (`catalog-api`, `auditor` y `llm-adapter`), añade overhead mínimo (< 1–2 ms) sobre el presupuesto `< 100 ms` de `recommender`, ofrece control estricto sobre decodificación JSON y contextos con timeout por dependencia, y genera una imagen mínima en Alpine.
- **Alternativas descartadas:** Python + FastAPI (mayor tamaño de imagen, coerción por defecto de Pydantic en tipos numéricos y menor consistencia con los servicios HTTP ya escritos en Go) o Node.js/TypeScript (introduciría un tercer runtime en el backend sin beneficio técnico).

### 2. Estructura modular y separación por interfaces en `backend/`
- **Decisión:** Organizar `backend/` en:
  - `cmd/backend/main.go`: soporte del flag `-healthcheck`, wiring de dependencias, arranque concurrente no bloqueante del servidor HTTP y del consumidor de `system.state`, y apagado ordenado ante `SIGINT`/`SIGTERM`.
  - `cmd/gen-users/main.go`: CLI reproducible que lee `dataset/dataset/reviews.json.gz`, filtra `^usr_(0[0-9]{3}|1[0-9]{3}|2000)$` excluyendo `usr_0000`, valida unicidad de `(user_name, user_email)` y escribe `internal/users/users.json` ordenado por `user_id`.
  - `internal/config`: carga y validación de variables de entorno (`PORT`, `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S`, URLs y timeouts de `catalog-api`, `recommender` y `auditor`).
  - `internal/logging`: inicialización de `slog` en formato JSON hacia `stdout`.
  - `internal/state`: `Tracker` thread-safe con estados `initializing`, `curation_started`, `curation_finished`, `indexed`, cálculo de `Features()` (`vote`, `recommendations`), deduplicación por `message_id` y semántica terminal en `indexed`.
  - `internal/users`: `//go:embed users.json`, índice `map[string]UserRecord` en memoria para lookup O(1) con `user_email`, lista preconstruida `[]PublicUser` sin `user_email` para `GET /api/users`, `IsValidFormat` y test de sincronización contra `../../dataset/dataset/reviews.json.gz` (cuando el archivo esté presente en el repo).
  - `internal/genres`: catálogo cerrado de 25 géneros (`01-modelo-canonico.md` §3.1.1) y helper `IsValid`.
  - `internal/clients`: clientes HTTP tipados con timeouts por dependencia e interfaces (`CatalogClient`, `RecommenderClient`, `AuditorClient`) y clasificación uniforme de errores upstream (`400`, `404`, `503`/dependencia no disponible).
  - `internal/messaging`: `Backoff` exponencial acotado por `RETRY_MAX_BACKOFF_S`, consumidor pasivo del stream `system.state` desde `x-stream-offset: "first"` con `basic.qos` > 0 y `Ack` manual, y `ReviewSubmittedPublisher` en modo *confirm* protegido por mutex con reconexión perezosa y espera de confirmación acotada por `RABBITMQ_TIMEOUT_S`.
  - `internal/httpapi`: router `net/http` con patrones sin método + guarda de método para responder `404`/`405` siempre en JSON, middleware `recover`, decodificador estricto con `strictInt` para `rating`, handlers `/health` y `/api/*`, hidratación de recomendaciones y escritor estándar de errores.
- **Justificación:** Desacopla HTTP, reglas de validación, mensajería y clientes externos, permitiendo probar todos los contratos con mocks e `httptest`.

### 3. Lista fija de 2.000 usuarios generada por script y embebida (Opción A para D2/D9)
- **Decisión:** Generar `internal/users/users.json` con `cmd/gen-users` a partir de `dataset/dataset/reviews.json.gz`, versionarlo en el repo, embeberlo con `//go:embed` en `internal/users` y verificarlo automáticamente en `go test ./internal/users/...` comparando su contenido contra `dataset/dataset/reviews.json.gz` (si existe en el árbol del repositorio).
- **Justificación:** Cumple `01-modelo-canonico.md` §3.3 (generada automáticamente del dataset), mantiene `docker-compose.yml` intacto (`build: ./backend` sin cambiar el contexto de Docker ni montar `dataset/` en el contenedor), garantiza arranque instantáneo en *Cold* y *Warm Start* y evita desfasajes mediante el test de sincronización.
- **Alternativas descartadas:** Generar durante `docker build` (obligaría a cambiar `context: .` en `docker-compose.yml`) o leer `reviews.json.gz` en runtime (acopla `backend` al formato crudo del dataset y exige montar un volumen extra).

### 4. Validación estricta de entradas, distinción `400`/`404` y traducción `503` de `recommender`
- **Decisión:**
  - En rutas (`/users/{user_id}/...`, `/movies/{movie_id}/...`), un ID con formato inválido responde `400 invalid_request`; un `user_id` con formato válido pero ausente de la lista fija (ej. `usr_0000` o `usr_9999`) responde `404 not_found`. En el cuerpo de `POST /api/movies/{movie_id}/reviews`, un `user_id` fuera de la lista fija responde `400 invalid_request` con `details.field: "user_id"` (`03-convenciones.md` §4.1 y `05-apis.md` §1).
  - Decodificar `POST /api/movies/{movie_id}/reviews` con un tipo `strictInt` para `rating` (rechazando flotantes, cadenas, booleanos, notación científica y `null`) y `json.Decoder` verificando ausencia de tokens JSON posteriores.
  - Cuando el estado es `indexed` y `recommender` devuelve cualquier `503` (incluido `503 not_ready` durante carga del modelo en *Warm Start*), `backend` lo traduce siempre a `503 dependency_unavailable` con cabecera `Retry-After` y nunca reenvía `not_ready`.
- **Justificación:** Cumple estrictamente los contratos `03`, `04` y `05` y evita que `frontend` confunda la recarga transitoria del recomendador en *Warm Start* con una regresión de estado.

### 5. Hidratación de recomendaciones y películas similares
- **Decisión:** Tras recibir los ítems ordenados (`movie_id`, `score`) de `recommender`, si `items` está vacío responder inmediatamente sin consultar a `catalog-api` (evitando un pedido `ids=` vacío); si hay ítems, invocar `GET /v1/movies?ids=id1,id2,...` en `catalog-api`, indexar los `MovieSummary` por `id` y reconstruir la lista final en el orden exacto de `recommender` agregando `score` a cada elemento, omitiendo los IDs que `catalog-api` no devuelva.
- **Justificación:** Respeta el límite de hasta 100 IDs de `catalog-api` (`limit <= 50`), preserva el ranking del recomendador y tolera consistencia eventual sin fallar toda la respuesta.

### 6. `Dockerfile` multi-stage y healthcheck autocontenido
- **Decisión:** Reemplazar `backend/Dockerfile` por un build multi-stage (`golang:1.24-alpine` con `CGO_ENABLED=0` → `alpine:3.21` con `ca-certificates`) exponiendo el puerto `8000` y configurando `HEALTHCHECK` invocando `/usr/local/bin/backend -healthcheck`.
- **Justificación:** Reproduce el patrón probado de `catalog-api` y `auditor`, sin depender de `curl`/`wget` en runtime y manteniendo una imagen final mínima.

## Risks / Trade-offs

- **[Desfasaje entre `users.json` embebido y `reviews.json.gz`]** → Mitigado por un test unitario de sincronización que compara `users.json` contra `dataset/dataset/reviews.json.gz` cuando el archivo está presente en el repositorio, además de tratarse de un dataset semilla fijo de la cátedra.
- **[Un único canal AMQP protegido por mutex para publicar `review.submitted`]** → Serializa las publicaciones concurrentes en memoria para respetar la seguridad de concurrencia de `amqp091-go` y esperar *publisher confirms*; el volumen esperado de votos desde el frontend es bajo/moderado y la reconexión perezosa recupera el canal automáticamente ante caídas de RabbitMQ.
- **[Inconsistencia eventual entre `recommender` y `catalog-api` durante hidratación]** → Si algún ID devuelto por `recommender` no aparece en `catalog-api /v1/movies?ids=...`, se omite limpiamente manteniendo el orden y scores del resto en vez de devolver error.
- **[Entorno local sin toolchain de Go instalado]** → Si el host no cuenta con Go 1.24 instalado localmente, los tests (`go test -race -v ./...`) y la compilación se validan mediante contenedor `golang:1.24-alpine` y `docker build ./backend`.
