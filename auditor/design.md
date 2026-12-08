## Context

`auditor` es el microservicio interno encargado de registrar y exponer la trazabilidad de la curación de **DCIC-Flix26** (ver `proposal.md` y `specs/auditor/spec.md`). Convive en las redes internas `app_net` y `data_net` junto con RabbitMQ (topología predeclarada en `rabbitmq/definitions.json`), MongoDB (`peliculas-proyectos`, exclusivamente colección `audit_records`), `sanitizer` (productor de `curation.change_applied`, ~14.246 mensajes en *Cold Start*) y `backend` (consumidor HTTP de `GET /v1/summary` y `GET /v1/records`).

Restricciones técnicas del entorno:
- El cambio está acotado estrictamente a `auditor/`; no modifica `docker-compose.yml`, `rabbitmq/definitions.json` ni contratos en `docs/`.
- A diferencia de `catalog-api` y `recommender`, `auditor` no lee el stream `system.state` y sirve métricas y registros en todos los estados del sistema, incluso en vivo durante el *Cold Start*.
- `sanitizer` emite `occurred_at` con milisegundos y en `invalid_imdb_rating` cambia tipos sin cambiar el valor numérico (`7` entero → `7.0` decimal); además, en reseñas eliminadas incluye `user_email` dentro de `before` (decisión A14).
- El `Dockerfile` debe escuchar en `:8000` y ofrecer `HEALTHCHECK` autocontenido.

## Goals / Non-Goals

**Goals:**
- Ingesta confiable e idempotente de `curation.change_applied` desde `auditor.curation-changes` sin pérdida de mensajes ni duplicación en `audit_records`.
- Consistencia exacta entre `GET /v1/summary` y los documentos almacenados en `audit_records`, incluso mientras corre la curación.
- Consultas rápidas y ordenamiento determinista mediante índices adecuados en `audit_records`.
- Binario liviano, modular y completamente testeable mediante interfaces sin requerir MongoDB ni RabbitMQ vivos en tests unitarios.

**Non-Goals:**
- No declara ni modifica exchanges, colas ni bindings en RabbitMQ.
- No se suscribe a `system.state` ni accede a `movies`, `reviews` o `curation`.
- No implementa micro-batching complejo ni escritura por lotes en MongoDB (prioriza aislamiento limpio entre errores permanentes a DLQ y transitorios con backoff).
- No implementa autenticación de MongoDB ni endpoints HTTP adicionales fuera de `/health`, `/v1/summary` y `/v1/records`.

## Decisions

### 1. Stack en Go 1.24 con librería estándar HTTP y drivers oficiales
- **Decisión:** Implementar en Go 1.24 utilizando `net/http` (ruteo nativo por método y ruta), `log/slog` con `JSONHandler` hacia `stdout` (claves `ts`, `level` en minúscula, `service: "auditor"`, `msg`), `go.mongodb.org/mongo-driver/v2` y `github.com/rabbitmq/amqp091-go` (sin dependencias adicionales: el formato de `record_id` se valida con una expresión regular de la librería estándar).
- **Justificación:** Mantiene coherencia de stack y convenciones operativas con `catalog-api`, ofrece baja huella de contenedor, excelente rendimiento en consultas HTTP concurrentes y manejo explícito de contextos/cancelación entre servidor HTTP, consumidor AMQP e inicializador de índices.
- **Alternativas descartadas:** Python/FastAPI (mayor peso de imagen y overhead en consumo/agregación) o frameworks HTTP de terceros innecesarios para 3 rutas.

### 2. Estructura modular y separación por interfaces
- **Decisión:** Organizar `auditor/` en:
  - `cmd/auditor/main.go`: flag `-healthcheck`, wiring de dependencias, inicio concurrente no bloqueante de servidor HTTP, creación de índices y consumidor AMQP, y apagado ordenado ante `SIGINT`/`SIGTERM`.
  - `internal/config`: lectura y validación de `MONGO_URI`, `MONGO_TIMEOUT_S`, `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S` y `PORT` (por defecto `8000`).
  - `internal/logging`: configuración de `slog` en JSON a `stdout`.
  - `internal/domain`: modelos de dominio (`AuditRecord`, `Summary`, `SummaryEntry`, `RecordFilter`), enums cerrados (16 categorías incluida `missing_title`, 5 acciones, 2 colecciones, 2 orígenes), decodificador `UseNumber()` y validación por campo de `curation.change_applied`.
  - `internal/repository`: interfaces `AuditWriter` / `AuditReader`, cliente MongoDB, creación idempotente de índices, `InsertRecord`, `GetSummary` y `ListRecords`.
  - `internal/messaging`: backoff exponencial acotado por `RETRY_MAX_BACKOFF_S`, conexión/reconexión pasiva a `auditor.curation-changes` (`basic.qos` > 0, `autoAck: false`) y procesador de mensajes (`Ack`, `Nack` a DLQ, reintentos transitorios).
  - `internal/httpapi`: enrutador `net/http`, validación de parámetros y filtros, formato de errores estándar (incluidos `404` y `405`) y respuestas JSON.
- **Justificación:** Desacopla dominio, HTTP y mensajería de los drivers de I/O, habilitando pruebas unitarias deterministas con mocks de `AuditWriter`/`AuditReader`.

### 3. Decodificación JSON con `UseNumber()` y validación independiente por campo
- **Decisión:** Decodificar el payload de `curation.change_applied` usando `json.NewDecoder` con `UseNumber()` y convertir recursivamente `json.Number` dentro de `before` y `after` a `int64` (cuando la representación textual no contiene `.`, `e` ni `E` y entra en `int64`) o a `float64` (en caso contrario). Validar cada campo del registro de forma independiente contra su conjunto/formato permitido, sin verificar matriz cruzada `(category, collection, action)` ni restringir `emitted_by`. `record_id` se valida con la expresión regular canónica `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$` (no con un parser permisivo que acepte mayúsculas, llaves o `urn:uuid:`), para que un mismo registro nunca se guarde con dos `_id` distintos. Las claves `field`, `before`, `after` y `justification` ausentes en `record` se normalizan a `null` antes de validar; `justification` sigue siendo obligatoria y no vacía cuando `source == "llm"`.
- **Justificación:** Evita que la decodificación JSON estándar en Go colapse todos los números a `float64` (lo que borraría la diferencia `7` → `7.0` en `invalid_imdb_rating` al persistir en MongoDB), mientras que la validación por campo evita acoplar `auditor` a reglas cambiantes de `sanitizer` sin dejar de derivar mensajes corruptos o fuera de taxonomía a la DLQ.
- **Alternativas descartadas:** Decodificación a `map[string]any` estándar (pierde distinción `int64`/`float64`), validación estricta por matriz `(category, collection, action)` (duplica conocimiento interno del `sanitizer`) o validar `record_id` con `uuid.Parse` (acepta formas no canónicas y rompe la idempotencia por `_id`).

### 4. Manejo de fechas con precisión de milisegundos
- **Decisión:** Parsear `occurred_at` con `time.RFC3339Nano` (que acepta también fechas sin fracciones de segundo y exige zona horaria explícita: `Z` o desplazamiento), convertir con `.UTC()` y almacenar en MongoDB como `time.Time` en UTC (`BSON Date`, resolución de milisegundos) y serializar `occurred_at` y `last_record_at` en JSON como ISO-8601 UTC con `Z` y milisegundos (`2006-01-02T15:04:05.000Z`).
- **Justificación:** Coincide con la precisión que emite `sanitizer` (`YYYY-MM-DDTHH:MM:SS.mmmZ`) y hace visible en `/audit` el desempate temporal real entre eventos ocurridos dentro del mismo segundo. Aceptar desplazamientos y convertirlos a UTC es tolerante sin perder información; una fecha sin zona es ambigua y se rechaza a la DLQ.
- **Alternativas descartadas:** Truncar a segundos (`time.RFC3339`), lo cual ocultaría en JSON diferencias de milisegundos que sí afectan el ordenamiento en MongoDB.

### 5. Agregación única para `GET /v1/summary`
- **Decisión:** Resolver `GET /v1/summary` con una única consulta `Aggregate` sobre `audit_records`: `$group` por `{ category: "$category", action: "$action" }` calculando `count: { $sum: 1 }` y `max_occurred_at: { $max: "$occurred_at" }`, seguido de `$sort: { "_id.category": 1, "_id.action": 1 }`. En Go se suman los `count` para obtener `total_records` y se toma el máximo de `max_occurred_at` para `last_record_at` (o `null` si no hay grupos).
- **Justificación:** Garantiza consistencia exacta entre `total_records`, `by_category` y `last_record_at` en una sola pasada de base de datos incluso durante la ingesta concurrente, sin devolver categorías con contador cero.
- **Alternativas descartadas:** Ejecutar `CountDocuments` + `Aggregate` + `FindOne` por separado (tres round-trips expuestos a inconsistencias durante el *Cold Start*).

### 6. Consultas paginadas e índices en segundo plano sobre `audit_records`
- **Decisión:**
  - `ListRecords` resuelve `items` y `total` en una única agregación: `$match` con los filtros no vacíos (`category`, `collection`, `action`, `source`, `document_id`) combinados con `AND`, seguido de `$sort: { occurred_at: -1, _id: 1 }` y luego `$facet` con `items: [ { $skip: (page-1)*page_size }, { $limit: page_size } ]` y `total: [ { $count: "n" } ]` (`total = 0` si el arreglo viene vacío), usando `context.WithTimeout(r.Context(), MONGO_TIMEOUT_S)`.
  - Al iniciar el servicio, una goroutine dedicada crea de forma idempotente (con backoff exponencial acotado por `RETRY_MAX_BACKOFF_S`, sin bloquear el servidor HTTP ni `GET /health`) los índices:
    1. `{ occurred_at: -1, _id: 1 }`
    2. `{ document_id: 1, occurred_at: -1, _id: 1 }`
    3. `{ source: 1, occurred_at: -1, _id: 1 }`
    4. `{ collection: 1, occurred_at: -1, _id: 1 }`
    5. `{ category: 1, action: 1, occurred_at: -1, _id: 1 }`
- **Justificación:** Una sola agregación garantiza que `total` corresponda exactamente al conjunto paginado incluso durante la ingesta en vivo, y ubicar `$sort` antes de `$facet` permite que MongoDB aproveche los índices para el ordenamiento en vez de ordenar en memoria dentro de `$facet`. El índice 5 cubre el filtro por `category` y `action` que usa `/audit` al elegir una fila del resumen: sin él, MongoDB recorre el índice 1 entero (unos 14.000 documentos) y descarta los que no coinciden; con él, lee solo los de esa categoría y acción, ya ordenados. Con un filtro solo por `category` usa el prefijo del índice para filtrar y ordena en memoria ese subconjunto. `/v1/summary` no lo aprovecha, porque su `$group` recorre igual toda la colección. La creación en segundo plano mantiene `/health` y el arranque resilientes si MongoDB tarda.
- **Alternativas descartadas:** `CountDocuments` + `Find` por separado (pueden diferir durante la ingesta en vivo).

### 7. Consumidor AMQP simple sobre `auditor.curation-changes`
- **Decisión:** Mantener una conexión/canal dedicado a `auditor.curation-changes` con `Qos(20, 0, false)` y `autoAck: false`, reconectando ante caídas con backoff exponencial hasta `RETRY_MAX_BACKOFF_S`. Cada entrega se procesa de forma secuencial:
  - Error de validación/formato → log `warn` y `Nack(false, false)` (enrutado a `auditor.curation-changes.dlq`).
  - Registro válido → bucle con `InsertOne` y timeout `MONGO_TIMEOUT_S`: si tiene éxito o devuelve error de clave duplicada (`mongo.IsDuplicateKeyError`), emite `Ack(false)`; ante error transitorio de MongoDB, reintenta dentro del proceso con backoff exponencial acotado por `RETRY_MAX_BACKOFF_S`, abortando sin `Ack` si el contexto del proceso se cancela.
- **Justificación:** Es simple, predecible, suficiente para ~14.246 registros de curación en *Cold Start* y evita la complejidad de gestionar confirmaciones parciales en micro-batches.
- **Alternativas descartadas:** Micro-batching con `InsertMany` (complica el aislamiento de registros duplicados/fallidos y el manejo de `Ack` por entrega).

### 8. `Dockerfile` multi-stage y healthcheck autocontenido
- **Decisión:** `Dockerfile` con etapa `builder` (`golang:1.24-alpine`, `CGO_ENABLED=0`) y runtime mínimo (`alpine:3.21` con `ca-certificates`). El binario expone `-healthcheck` (`GET http://127.0.0.1:<PORT>/health`) utilizado por `HEALTHCHECK` en `:8000`.
- **Justificación:** Reproduce el patrón verificado de `catalog-api` sin depender de herramientas externas en runtime.

### 9. Rutas, 404 y 405 con el sobre estándar
- **Decisión:** Registrar en `http.ServeMux` los patrones `/health`, `/v1/summary` y `/v1/records` sin método en el patrón; cada handler verifica `r.Method == http.MethodGet` y, si no, responde `405` con cabecera `Allow: GET` y el sobre `{"error": {"code": "invalid_request", ...}}`. Registrar además el patrón `/` como manejador de respaldo que responde `404` con `not_found`.
- **Justificación:** Con patrones con método (`GET /v1/summary`), el `ServeMux` de Go 1.22+ responde `404` y `405` en texto plano, lo que rompe el formato de error de `03-convenciones.md` §4.1. El contrato no define un código propio para `405`, así que se usa `invalid_request`.
- **Alternativas descartadas:** Patrones con método más un `ResponseWriter` que reescriba las respuestas del mux (más frágil) o un router de terceros (dependencia innecesaria para 3 rutas).

## Risks / Trade-offs

- **[Límite de 16 MB del documento resultante de `$facet`]** → `page_size` está acotado a 100 y cada registro ocupa pocos KB (incluso el `before` de una película eliminada), así que el margen es amplio.
- **[Validación por campo no detecta combinaciones semánticas inválidas del productor]** → Aceptado intencionalmente para no duplicar reglas de `sanitizer` ni rechazar a DLQ cambios legítimos ante futuras evoluciones de la curación.
- **[Visualización de `7` vs `7.0` en consumidores JSON/JS]** → Aunque `UseNumber()` preserva `int64` y `float64` en MongoDB y en la serialización numérica de Go, clientes JavaScript pueden mostrar ambos como `7`; documentado en `sanitizer/spec.md` §5.7 como comportamiento esperado.
- **[Entorno local sin Go instalado]** → Si el host no dispone del toolchain de Go, la compilación y ejecución de `go test -race -v ./...` se ejecutan mediante contenedor oficial `golang:1.24-alpine` montando el repositorio.
