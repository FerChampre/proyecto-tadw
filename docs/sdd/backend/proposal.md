# Proposal

## Why

`DCIC-Flix26` requiere el microservicio `backend` (`RF-BE-01` a `RF-BE-06`) como único punto de entrada HTTP (Gateway / BFF) para `frontend`, dado que `frontend` opera aislado de `mongo` y de las redes internas `app_net` y `data_net`. Actualmente `backend/` contiene únicamente un `Dockerfile` provisorio (`busybox` con `/health`); implementarlo de forma autónoma sobre los contratos cerrados (`docs/contratos/01..05`) habilita la navegación del catálogo, el selector de usuarios, la ingesta asincrónica de reseñas en RabbitMQ, la orquestación de recomendaciones en `< 100 ms` y la visualización de `/audit` sin tocar la infraestructura compartida ni otros microservicios.

## What Changes

- Se implementa el microservicio `backend` en **Go 1.24** dentro de `backend/`, reemplazando el `Dockerfile` provisorio por una imagen multi-stage escuchando en el puerto interno `8000` con `GET /health` y soporte de `-healthcheck`.
- Se agrega un generador reproducible (`cmd/gen-users`) que extrae desde `dataset/dataset/reviews.json.gz` la lista fija y ordenada de los `2.000` usuarios válidos (`usr_0001` a `usr_2000`, excluyendo `usr_0000` y cadenas vacías), persistida como archivo JSON en `backend/` y embebida en el binario para cumplir `D2` y `D9`, junto con un test de sincronización contra el dataset semilla.
- Se implementa el consumidor pasivo del stream `system.state` de RabbitMQ (`x-stream-offset: "first"`, `basic.qos` > 0, `Ack` manual, sin declarar ni modificar la topología de `rabbitmq/definitions.json`, con reconexión por backoff exponencial acotado por `RETRY_MAX_BACKOFF_S` y semántica terminal en `indexed`) para calcular y exponer el estado en `GET /api/status` y aplicar el bloqueo/desbloqueo de funcionalidades en servidor.
- Se implementa el publicador en modo *publisher confirms* del evento `review.submitted` hacia el exchange `reviews` (completando `user_name` y `user_email` desde la lista fija y respondiendo `202 Accepted` recién tras confirmación del broker, o `503 dependency_unavailable` ante timeout o fallo).
- Se exponen todos los endpoints públicos obligatorios bajo `/api` definidos en `docs/contratos/05-apis.md` §1 (`GET /api/status`, `GET /api/users`, `GET /api/genres`, `GET /api/movies`, `GET /api/movies/{movie_id}`, `GET /api/movies/{movie_id}/reviews`, `GET /api/users/{user_id}/reviews`, `POST /api/movies/{movie_id}/reviews`, `GET /api/users/{user_id}/recommendations`, `GET /api/movies/{movie_id}/similar`, `GET /api/audit/summary` y `GET /api/audit/records`), además de `GET /health` fuera de `/api`, con validación estricta de entradas, hidratación de recomendaciones vía `catalog-api`, traducción del `503 not_ready` de `recommender` a `503 dependency_unavailable` y sobre uniforme de errores JSON.
- Se incorporan logs estructurados en una línea JSON por evento hacia `stdout` (`ts`, `level`, `service: "backend"`, `msg`), configuración integral por variables de entorno compatibles con `docker-compose.yml` sin `.env`, y suite completa de tests unitarios.
- Quedan explícitamente **fuera de alcance** de este cambio las capacidades opcionales de interfaz con LLM (`RF-LLM-01` traducción multilingüe y `RF-LLM-02` chat cinéfilo), que se evaluarán en una iteración posterior una vez integrados los servicios principales.

## Capabilities

### New Capabilities
- `backend`: Gateway / BFF público stateless de `DCIC-Flix26` encargado de exponer `/api/*` y `/health`, servir la lista fija de 2.000 usuarios y los 25 géneros cerrados, seguir `system.state` para habilitar funciones en *Cold/Warm Start*, mediar consultas hacia `catalog-api` y `auditor`, hidratar recomendaciones de `recommender` y validar/publicar `review.submitted` en RabbitMQ con *publisher confirms*.

### Modified Capabilities

## Impact

- **Código nuevo (estrictamente acotado):** directorio `backend/` (`cmd/backend`, `cmd/gen-users`, `internal/`, `go.mod`, `go.sum`, `Dockerfile`, `.dockerignore` y tests unitarios).
- **Sin cambios en infraestructura compartida ni en otros servicios:** no se modifican `docker-compose.yml`, `rabbitmq/`, `dataset/`, `frontend/`, `docs/`, `catalog-api/`, `recommender/`, `auditor/`, `sanitizer/` ni `llm-adapter/`.
- **Dependencias externas del servicio:** comunicación HTTP saliente hacia `catalog-api`, `recommender` y `auditor` en `app_net`, y conexión AMQP hacia `rabbitmq` (stream `system.state` y exchange `reviews` definidos en `rabbitmq/definitions.json`). **Cero acceso a MongoDB.**
- **Configuración por entorno:** consume `PORT` (por defecto `8000`), `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S`, `CATALOG_API_URL`, `CATALOG_API_TIMEOUT_S`, `RECOMMENDER_URL`, `RECOMMENDER_TIMEOUT_S`, `AUDITOR_URL` y `AUDITOR_TIMEOUT_S` sin requerir `.env`.
