## Purpose

Define el contrato observable del microservicio interno `auditor`, encargado de consumir asincrónicamente e idempotentemente los eventos `curation.change_applied` desde RabbitMQ hacia `audit_records` en MongoDB y exponer las métricas macro y el detalle paginado/filtrable de auditoría para la vista `/audit`.

## ADDED Requirements

### Requirement: Endpoint de salud, servidor HTTP interno e independencia del estado del sistema
El servicio SHALL escuchar peticiones HTTP en el puerto `8000` (configurable mediante `PORT`) y MUST exponer `GET /health` respondiendo `200 OK` con `Content-Type: application/json` y cuerpo `{"status": "ok"}` siempre que el proceso esté activo, independientemente de la disponibilidad de MongoDB o RabbitMQ. El servicio MUST NOT suscribirse al stream `system.state` y SHALL exponer estrictamente los endpoints `GET /health`, `GET /v1/summary` y `GET /v1/records`, sirviendo consultas en todos los estados del sistema (mostrando durante el *Cold Start* el avance procesado hasta el momento y en *Warm Start* los registros persistidos en `audit_records`).

#### Scenario: Healthcheck con el servicio activo durante indisponibilidad de dependencias
- **WHEN** un cliente invoca `GET /health` mientras MongoDB o RabbitMQ no están disponibles o aún no terminó la inicialización de índices
- **THEN** el servicio responde `200 OK` con `Content-Type: application/json` y cuerpo `{"status": "ok"}`

#### Scenario: Consultas disponibles durante la curación y en arranque en caliente
- **WHEN** se invocan `GET /v1/summary` o `GET /v1/records` durante una curación en progreso o inmediatamente después de un reinicio en *Warm Start*
- **THEN** el servicio responde `200 OK` reflejando el estado actual de `audit_records` sin bloquearse ni depender de mensajes en `system.state`

### Requirement: Consumo asincrónico e idempotente de eventos de curación desde RabbitMQ
El servicio SHALL consumir mensajes `curation.change_applied` de la cola `auditor.curation-changes` sin declarar ni modificar exchanges, colas ni bindings en RabbitMQ, utilizando `basic.qos` con prefetch mayor que cero y confirmación manual (`Ack`). Ante pérdidas de conexión con el broker, MUST reconectar dentro del proceso mediante backoff exponencial acotado por `RETRY_MAX_BACKOFF_S` sin terminar el proceso. Por cada mensaje válido, MUST insertar el registro en la colección `audit_records` con `_id` igual a `record_id` y `occurred_at` almacenado como fecha BSON UTC (con precisión de milisegundos), emitiendo `Ack` manual recién después de confirmar la persistencia. Ante un error de clave duplicada causado por una reentrega o un mensaje repetido con el mismo `record_id`, MUST considerarlo ya procesado y emitir `Ack` manual sin duplicar el registro ni devolver error. Ante errores transitorios de MongoDB (timeout o indisponibilidad temporal), MUST reintentar dentro del proceso con backoff exponencial acotado por `RETRY_MAX_BACKOFF_S` sin hacer `Ack` ni derivar el mensaje a la DLQ, respetando la cancelación ante apagado del proceso. El servicio MUST operar exclusivamente sobre la colección `audit_records` y MUST NOT leer ni escribir `movies`, `reviews` ni `curation`.

#### Scenario: Persistencia de un evento válido y confirmación posterior
- **WHEN** llega un mensaje `curation.change_applied` válido con un `record_id` nuevo
- **THEN** el servicio inserta el documento en `audit_records` con `_id = record_id` y `occurred_at` como fecha BSON UTC y confirma el mensaje con `Ack` manual después de persistir

#### Scenario: Mensaje duplicado con el mismo record_id resuelto idempotentemente
- **WHEN** llega nuevamente un mensaje `curation.change_applied` cuyo `record_id` ya existe como `_id` en `audit_records`
- **THEN** el servicio detecta la clave duplicada sin alterar el documento existente y confirma el mensaje con `Ack` manual

#### Scenario: Error transitorio de MongoDB durante la persistencia
- **WHEN** MongoDB falla por timeout o desconexión temporal al intentar insertar un registro válido
- **THEN** el servicio no hace `Ack` ni rechaza hacia DLQ, reintenta dentro del proceso con backoff exponencial acotado por `RETRY_MAX_BACKOFF_S` y emite `Ack` recién cuando la inserción tiene éxito

#### Scenario: Caída y recuperación de RabbitMQ
- **WHEN** RabbitMQ no está disponible al arrancar el servicio o la conexión se pierde mientras se consumen mensajes
- **THEN** el servicio no termina el proceso, sigue respondiendo `GET /health` con `200 OK`, reintenta la conexión con backoff exponencial acotado por `RETRY_MAX_BACKOFF_S` y retoma el consumo de `auditor.curation-changes` cuando el broker vuelve, procesando los mensajes no confirmados sin duplicarlos en `audit_records`

### Requirement: Validación por campo de mensajes, preservación de datos y derivación a DLQ
Para cada mensaje recibido de `auditor.curation-changes`, el consumidor MUST validar el payload por campo sin restringir `emitted_by` ni validar combinaciones cruzadas entre `(category, collection, action)`: JSON válido; `schema_version` entero igual a `1` (rechazando booleanos u otras versiones); objeto `record` presente; `record_id` string UUID en forma canónica de 36 caracteres en minúscula con guiones (`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`), rechazando mayúsculas, llaves o el prefijo `urn:uuid:`; `category` dentro de las 16 categorías cerradas (`duplicate_movie`, `missing_title`, `invalid_year`, `invalid_runtime`, `malformed_genres`, `invalid_imdb_rating`, `invalid_imdb_votes`, `title_whitespace`, `spam_comment`, `invalid_date`, `orphan_review`, `duplicate_vote`, `anonymous_review`, `rating_wrong_type`, `rating_out_of_range`, `missing_rating`); `action` en `{normalized, deleted, merged, reassigned, imputed}`; `collection` en `{movies, reviews}`; `document_id` hexadecimal de 24 caracteres en minúscula (`^[0-9a-f]{24}$`); `field` string no vacío o `null`; `source` en `{rule, llm}`; `justification` string no vacío (tras recortar espacios) cuando `source == "llm"`; `llm_input` string o `null` (se guarda tal cual; el auditor no lo exige, para no derivar a la DLQ un registro válido por un dato de contexto); y `occurred_at` string de fecha RFC 3339 válida con zona horaria explícita (`Z` o un desplazamiento como `+02:00`), con o sin fracciones de segundo; una fecha sin zona horaria MUST considerarse inválida y un desplazamiento distinto de `Z` MUST convertirse a UTC al persistir. Las claves `field`, `before`, `after`, `justification` y `llm_input` ausentes dentro de `record` MUST tratarse como `null` sin rechazar el mensaje, salvo `justification` cuando `source == "llm"`, que sigue siendo obligatoria. Ante cualquier error permanente de formato o validación, MUST registrar el error en logs y rechazar el mensaje sin reencolar (`Nack`/`Reject` con `requeue: false`) para derivarlo a `auditor.curation-changes.dlq`. El servicio MUST preservar intactos `before` y `after` (incluyendo `user_email` en `before` para reseñas eliminadas conforme a la decisión A14) y preservar la distinción entre enteros y decimales al almacenarlos en MongoDB.

#### Scenario: Mensaje válido imputado por LLM con justificación y milisegundos
- **WHEN** llega un mensaje con `schema_version: 1`, `category: "missing_rating"`, `action: "imputed"`, `source: "llm"`, `justification` no vacía y `occurred_at: "2026-12-04T14:03:22.120Z"`
- **THEN** el servicio valida todos los campos, almacena el registro con `occurred_at` conservando los milisegundos y confirma con `Ack`

#### Scenario: Reseña eliminada preservando user_email en before y categoría missing_title aceptada
- **WHEN** llega un mensaje válido de eliminación de reseña con `user_email` dentro de `before`, o un mensaje válido con `category: "missing_title"`, `action: "deleted"` y `collection: "movies"`
- **THEN** el servicio acepta ambos registros sin rechazarlos ni filtrar `user_email` en `before`, y los persiste en `audit_records`

#### Scenario: Preservación de tipos entero y decimal en before y after
- **WHEN** llega un registro de `invalid_imdb_rating` con `before: 7` (entero) y `after: 7.0` (decimal)
- **THEN** el servicio persiste `before` como entero de 64 bits y `after` como flotante de 64 bits en `audit_records` sin homogeneizar ambos valores a decimal ni a entero

#### Scenario: Claves opcionales ausentes tratadas como nulas
- **WHEN** llega un mensaje válido con `source: "rule"` cuyo objeto `record` no incluye las claves `field`, `before`, `after`, `justification` ni `llm_input`
- **THEN** el servicio acepta el mensaje, persiste esos campos como `null` en `audit_records` y confirma con `Ack`

#### Scenario: Fecha con desplazamiento horario convertida a UTC
- **WHEN** llega un mensaje válido con `occurred_at: "2026-12-04T11:03:22.120-03:00"`
- **THEN** el servicio persiste `occurred_at` como la fecha UTC `2026-12-04T14:03:22.120Z` y la expone en ese formato en `GET /v1/records`

#### Scenario: Mensaje inválido derivado a la cola de mensajes muertos
- **WHEN** llega a `auditor.curation-changes` un mensaje con JSON corrupto, `schema_version: 2`, `schema_version: true`, categoría fuera de taxonomía, `document_id` no hexadecimal, `source: "llm"` con `justification` nula, vacía o ausente, `llm_input` que no es string ni `null`, `record_id` en mayúsculas o con prefijo `urn:uuid:`, o `occurred_at` inválido o sin zona horaria
- **THEN** el servicio registra el evento en logs y rechaza el mensaje con `requeue: false` para que RabbitMQ lo enrute a `auditor.curation-changes.dlq`

### Requirement: Consulta de métricas macro consolidada
El servicio SHALL exponer `GET /v1/summary` devolviendo `200 OK` con `{"total_records": <int>, "by_category": [{"category": "...", "action": "...", "count": <int>}], "last_record_at": <string|null>}`. El arreglo `by_category` MUST incluir únicamente los pares `(category, action)` existentes en `audit_records` (sin separar por `source`, devolviendo `[]` cuando no hay registros), ordenados de forma determinista por `category` ascendente y luego `action` ascendente. `total_records`, `by_category` y `last_record_at` MUST calcularse en una única operación de agregación sobre `audit_records` para garantizar que `total_records` sea exactamente igual a la suma de `count` en `by_category`. El campo `last_record_at` MUST ser `null` cuando `total_records` sea `0` y una fecha ISO-8601 UTC con `Z` conservando milisegundos cuando existan registros.

#### Scenario: Resumen macro sobre colección vacía
- **WHEN** se invoca `GET /v1/summary` y `audit_records` no contiene documentos
- **THEN** el servicio responde `200 OK` con `{"total_records": 0, "by_category": [], "last_record_at": null}`

#### Scenario: Resumen macro con múltiples categorías, acciones y fuentes agrupadas
- **WHEN** `audit_records` contiene 2 registros de `(missing_rating, imputed)` con `source: "llm"`, 1 registro de `(missing_rating, deleted)` con `source: "rule"` y 3 registros de `(invalid_year, normalized)` con `source: "rule"`, siendo la fecha máxima `2026-12-04T14:03:22.450Z`
- **THEN** `GET /v1/summary` responde `200 OK` con `total_records: 6`, `last_record_at: "2026-12-04T14:03:22.450Z"` y `by_category` ordenado con `(invalid_year, normalized, 3)`, `(missing_rating, deleted, 1)` y `(missing_rating, imputed, 2)`

### Requirement: Consulta paginada y filtrable de registros de auditoría
El servicio SHALL exponer `GET /v1/records` devolviendo `200 OK` con `Page<AuditRecord>` (`{"items": [...], "page": N, "page_size": M, "total": T}`). Cada `AuditRecord` MUST contener exactamente los campos `record_id`, `category`, `action`, `collection`, `document_id`, `field`, `before`, `after`, `source`, `justification`, `llm_input` y `occurred_at` con nulos explícitos (`null`, nunca omitidos), `occurred_at` en formato ISO-8601 UTC con `Z` conservando milisegundos y `user_email` conservado en `before` cuando corresponda. Los resultados MUST ordenarse de forma determinista por `occurred_at` descendente y, ante empate de fecha, por `record_id` ascendente. Los valores `items` y `total` MUST provenir de una misma lectura de `audit_records`, de modo que `total` corresponda exactamente al conjunto filtrado del que se paginan `items`. Los parámetros de paginación `page` (por defecto `1`, entero `>= 1`) y `page_size` (por defecto `24`, entero entre `1` y `100`) MUST responder `400 Bad Request` con código `invalid_request` si son vacíos, no enteros o fuera de rango. Los filtros opcionales de valor único `category`, `collection`, `action`, `source` y `document_id` MUST combinarse con lógica `AND`; si alguno llega presente con valor vacío MUST tratarse como filtro no aplicado, mientras que valores fuera de los conjuntos válidos o un `document_id` que no cumpla `^[0-9a-f]{24}$` MUST responder `400 Bad Request` con código `invalid_request` indicando el campo en `details`. Un `document_id` con formato hexadecimal válido sin registros coincidentes MUST responder `200 OK` con página vacía (`items: []`, `total: 0`).

#### Scenario: Listado paginado con ordenamiento descendente y desempate estable
- **WHEN** se invoca `GET /v1/records` sin parámetros de consulta y existen dos registros con la misma fecha `occurred_at` y distinto `record_id`
- **THEN** el servicio responde `200 OK` con `page: 1`, `page_size: 24`, ordenando primero los registros más recientes y desempatando por `record_id` ascendente

#### Scenario: Filtrado combinado AND ignorando parámetros de filtro vacíos
- **WHEN** se invoca `GET /v1/records?source=llm&category=missing_rating&collection=&action=&document_id=`
- **THEN** el servicio ignora los parámetros vacíos y devuelve `200 OK` únicamente con los registros que cumplen `source == "llm"` y `category == "missing_rating"`

#### Scenario: Consulta por document_id válido sin registros
- **WHEN** se invoca `GET /v1/records?document_id=573a13a4f29313caabd99999` y no existen registros para ese identificador
- **THEN** el servicio responde `200 OK` con `{"items": [], "page": 1, "page_size": 24, "total": 0}`

#### Scenario: Filtros o parámetros de paginación inválidos
- **WHEN** se invoca `GET /v1/records` con `category=unknown`, `action=updated`, `collection=users`, `source=manual`, `document_id=no-hex`, `page=0` o `page_size=101`
- **THEN** el servicio responde `400 Bad Request` con código `invalid_request` indicando el parámetro inválido en `details`

### Requirement: Índices, errores estándar, configuración por entorno y logs estructurados
El servicio SHALL crear de forma idempotente índices de consulta y ordenamiento sobre `audit_records` al arrancar en segundo plano con backoff exponencial acotado por `RETRY_MAX_BACKOFF_S`, sin bloquear el servidor HTTP ni `GET /health`. Todas las respuestas de error HTTP MUST usar el sobre JSON `{"error": {"code": "...", "message": "...", "details": ...}}` con los códigos de contrato (`invalid_request`, `not_found`, `dependency_unavailable`, `internal_error`). Una ruta definida (`/health`, `/v1/summary` o `/v1/records`) invocada con un método distinto de `GET` MUST responder `405 Method Not Allowed` con cabecera `Allow: GET`, el sobre estándar y `error.code: "invalid_request"`, y una ruta inexistente MUST responder `404 Not Found` con el sobre estándar y `error.code: "not_found"`. Ante indisponibilidad o timeout (`MONGO_TIMEOUT_S`) de MongoDB en peticiones HTTP, el servicio MUST responder `503 Service Unavailable` con código `dependency_unavailable` y cabecera `Retry-After`. Toda la configuración MUST leerse de variables de entorno (`MONGO_URI`, `MONGO_TIMEOUT_S`, `RABBITMQ_URI`, `RABBITMQ_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S`, `PORT`) con valores por defecto funcionales compatibles con `docker-compose.yml` sin requerir archivo `.env`. Los logs MUST emitirse por `stdout` en formato de una línea JSON por evento incluyendo al menos `ts`, `level` (`debug`/`info`/`warn`/`error`), `service: "auditor"` y `msg`.

#### Scenario: Timeout o caída de MongoDB en una consulta HTTP
- **WHEN** se invoca `GET /v1/summary` o `GET /v1/records` y MongoDB no responde dentro de `MONGO_TIMEOUT_S`
- **THEN** el servicio responde `503 Service Unavailable` con cabecera `Retry-After`, `error.code: "dependency_unavailable"` y registra un evento JSON en `stdout` con `service: "auditor"` y `level: "error"`

#### Scenario: Ruta HTTP inexistente
- **WHEN** un cliente invoca una ruta no definida (por ejemplo `GET /v1/unknown`)
- **THEN** el servicio responde `404 Not Found` con el sobre estándar y `error.code: "not_found"`

#### Scenario: Método HTTP no permitido en una ruta definida
- **WHEN** un cliente invoca `POST /v1/summary` o `DELETE /v1/records`
- **THEN** el servicio responde `405 Method Not Allowed` con cabecera `Allow: GET`, el sobre estándar y `error.code: "invalid_request"`
