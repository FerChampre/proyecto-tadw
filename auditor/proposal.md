## Why

`DCIC-Flix26` requiere el microservicio `auditor` (`RF-AUD-01` a `RF-AUD-04`) para consumir asincrónicamente los eventos `curation.change_applied` emitidos por `sanitizer` (~14.246 registros en *Cold Start*), persistirlos de forma idempotente en la colección `audit_records` de MongoDB y exponer métricas macro (`/v1/summary`) y detalle paginado/filtrable (`/v1/records`) para la ruta oculta `/audit`. Implementarlo de forma autónoma dentro de `auditor/` sobre los contratos cerrados (`docs/contratos/01..05`) desbloquea la integración con `backend` y `frontend` sin modificar la infraestructura compartida ni otros microservicios.

## What Changes

- Se crea el microservicio `auditor` en Go 1.24 dentro de `auditor/`, reemplazando el `Dockerfile` provisorio por una imagen multi-stage escuchando en el puerto interno `8000` con `GET /health` y soporte de `-healthcheck`.
- Se implementa el consumidor AMQP de la cola `auditor.curation-changes` (`curation.change_applied`, sin declarar ni modificar la topología del broker, con `basic.qos` > 0, confirmación manual `Ack` y rechazo `Nack` sin reencolar hacia `auditor.curation-changes.dlq` ante errores permanentes).
- Se implementa validación por campo sobre las 16 categorías de la taxonomía (incluida `missing_title`), preservación fiel de tipos enteros/decimales (`int64`/`float64`) en `before`/`after`, conservación de `user_email` en `before` de reseñas eliminadas (decisión A14), inserción idempotente en `audit_records` con `_id = record_id` (`E11000` tratado como `Ack`) y reintentos dentro del proceso con backoff exponencial acotado por `RETRY_MAX_BACKOFF_S` ante errores transitorios.
- Se implementa la creación idempotente de índices sobre `audit_records` al arranque en segundo plano con backoff exponencial, sin bloquear el servidor HTTP ni `GET /health`.
- Se implementan los endpoints HTTP internos `GET /health`, `GET /v1/summary` y `GET /v1/records`, activos en todos los estados del sistema sin suscribirse a `system.state`, conservando milisegundos en las fechas ISO-8601 UTC con `Z`.
- Se incorporan logs estructurados en una línea JSON por evento hacia `stdout` (`ts`, `level`, `service: "auditor"`, `msg`), configuración por variables de entorno sin archivo `.env` y suite completa de tests unitarios.

## Capabilities

### New Capabilities
- `auditor`: Microservicio interno de auditoría de curación encargado de consumir asincrónicamente e idempotentemente `curation.change_applied` en `audit_records`, mantener sus índices y exponer `GET /health`, `GET /v1/summary` y `GET /v1/records` en todos los estados del sistema.

### Modified Capabilities

## Impact

- **Código nuevo (estrictamente acotado):** directorio `auditor/` (`cmd/auditor`, `internal/`, `go.mod`, `go.sum`, `Dockerfile` y tests unitarios).
- **Sin cambios en infraestructura compartida:** no se modifican `docker-compose.yml`, `rabbitmq/`, `dataset/` ni los documentos de `docs/`.
- **Dependencias externas del servicio:** MongoDB (`peliculas-proyectos`, exclusivamente la colección `audit_records`) y RabbitMQ (cola quorum `auditor.curation-changes` y su DLQ `auditor.curation-changes.dlq` vía `dlx`, declaradas por `rabbitmq/definitions.json`).
- **Configuración por entorno:** consume `MONGO_URI`, `MONGO_TIMEOUT_S`, `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S` y `PORT` (por defecto `8000`) sin requerir `.env`.
