## Purpose

Define el contrato observable del microservicio interno `translator`, encargado de traducir dinámicamente sinopsis y reseñas entre inglés y español (`{en, es}`) preservando títulos originales y nombres propios, manteniendo una caché persistente local SQLite WAL, delegando los fallos de caché en `llm-adapter` (`POST /v1/translate`) y garantizando cancelación HTTP no bloqueante, apagado ordenado y ejecución no-root.

## ADDED Requirements

### Requirement: Endpoint de salud, servidor HTTP interno, seguridad de contenedor y aislamiento de red
El servicio SHALL escuchar peticiones HTTP en el puerto `8000` (configurable mediante `PORT`) ejecutándose bajo un usuario no privilegiado distinto de `root` (`appuser`, UID `10001`) con permisos de lectura y escritura sobre `/data/cache` para operar la base SQLite WAL y su flag `-healthcheck`. El servicio MUST exponer `GET /health` respondiendo `200 OK` con `Content-Type: application/json` y cuerpo `{"status": "ok"}` siempre que el proceso esté activo, independientemente de la disponibilidad de `llm-adapter` o de la caché persistente. El servicio MUST NOT suscribirse al stream `system.state`, MUST operar únicamente en la red interna `app_net` sin acceso directo a MongoDB, RabbitMQ ni al servidor LLM local, y SHALL exponer estrictamente los endpoints `GET /health` y `POST /v1/translate`. Cualquier invocación a una ruta definida con un método HTTP no permitido MUST responder `405 Method Not Allowed` con cabecera `Allow` listando el método admitido y el sobre JSON estándar con `error.code: "invalid_request"`, y cualquier ruta desconocida MUST responder `404 Not Found` con `error.code: "not_found"`.

#### Scenario: Healthcheck y usuario efectivo con llm-adapter inaccesible o caché degradada
- **WHEN** el contenedor arranca como `appuser` (`uid != 0`) y un cliente invoca `GET /health` mientras `llm-adapter` no responde o la caché persistente local no está disponible
- **THEN** el servicio responde `200 OK` con `Content-Type: application/json` y cuerpo `{"status": "ok"}`, y opera sobre `/data/cache` sin errores de permisos

#### Scenario: Método HTTP no permitido o ruta desconocida
- **WHEN** un cliente invoca `GET /v1/translate`, `POST /health` o `GET /v1/unknown`
- **THEN** `GET /v1/translate` responde `405 Method Not Allowed` con cabecera `Allow: POST` y `error.code: "invalid_request"`, `POST /health` responde `405 Method Not Allowed` con cabecera `Allow: GET` y `error.code: "invalid_request"`, y `GET /v1/unknown` responde `404 Not Found` con `error.code: "not_found"`

### Requirement: Contrato y validación de POST /v1/translate y suite cerrada de idiomas
El servicio SHALL exponer `POST /v1/translate` aceptando JSON con `{"target_lang": "<código>", "items": [{"id": "<id>", "text": "<texto>", "preserve_terms": ["..."]}]}`. La suite cerrada de idiomas soportados MUST ser exactamente `{en, es}`; cualquier `target_lang` ausente, con mayúsculas o fuera de esa suite MUST responder `400 Bad Request` con `error.code: "invalid_request"` y `details.field: "target_lang"`. Un pedido también MUST responder `400 Bad Request` con `error.code: "invalid_request"` (indicando el campo en `details`) cuando: el cuerpo no sea JSON válido o contenga datos sobrantes tras el objeto JSON; `items` esté vacío o supere `TRANSLATION_MAX_ITEMS` (por defecto `100`); algún ítem tenga `id` vacío o duplicado dentro de `items`; algún ítem tenga `text` vacío después de recortar espacios; o algún ítem incluya más de 20 elementos en `preserve_terms` o elementos no string. El campo `preserve_terms` es opcional (ausente o `null` equivale a lista vacía, y entradas vacías tras recortar espacios se ignoran). Cuando `target_lang` es `"en"` y el pedido es válido, el servicio MUST devolver `200 OK` con los textos originales (tras `trim` de bordes, con `cached: false` y `error: null`) sin consultar la caché persistente ni invocar a `llm-adapter`.

#### Scenario: Pedido válido en idioma inglés hace bypass sin invocar al LLM
- **WHEN** se invoca `POST /v1/translate` con `target_lang: "en"` e ítems válidos
- **THEN** el servicio responde `200 OK` devolviendo los textos originales con `cached: false` y `error: null` sin consultar la caché ni llamar a `llm-adapter`

#### Scenario: Rechazo de idioma fuera de {en, es} o parámetros inválidos
- **WHEN** se invoca `POST /v1/translate` con `target_lang: "pt"`, `target_lang: "de"`, `target_lang: "ES"`, `items: []`, un `id` duplicado, un `text` en blanco o más de 20 términos en `preserve_terms`
- **THEN** el servicio responde `400 Bad Request` con el sobre de error estándar, `error.code: "invalid_request"` y `details.field` identificando el campo inválido

### Requirement: Caché persistente local, deduplicación intra-lote y deduplicación concurrente
Para cada ítem en idioma destino `"es"`, el servicio SHALL derivar una clave determinista a partir de la versión de esquema de traducción, `target_lang`, el texto normalizado y los términos de `preserve_terms` ordenados y deduplicados. La caché MUST almacenarse de forma persistente en volumen local para sobrevivir reinicios en *Warm Start*, manteniendo una política de retención acotada por acceso más reciente (`CACHE_MAX_ENTRIES`, por defecto `50000`). Dentro de un mismo pedido, múltiples ítems con idéntica clave de caché MUST deduplicarse para consultar la caché y, ante fallo de caché, solicitar la traducción a `llm-adapter` una única vez. Ante pedidos concurrentes con la misma clave de caché en estado *miss*, las solicitudes concurrentes MUST compartir una única llamada hacia `llm-adapter` y esperar su resultado. Solo las traducciones exitosas (`error == null` y texto no vacío) MUST persistirse en caché; el servicio MUST NOT almacenar en caché errores `invalid_output` ni fallos de disponibilidad. Ante un fallo de lectura o escritura sobre el almacenamiento de caché, el servicio MUST registrar una advertencia (`warn`) y continuar atendiendo el pedido vía `llm-adapter` sin interrumpir el servicio.

#### Scenario: Hit en caché persistente evita llamada a llm-adapter y sobrevive reinicios
- **WHEN** se traduce un texto a `"es"` por primera vez y posteriormente se vuelve a pedir el mismo texto y términos para `"es"`, incluso tras reiniciar el contenedor conservando el volumen
- **THEN** la segunda invocación resuelve el texto desde la caché persistente con `cached: true` y `error: null` sin realizar llamadas a `llm-adapter`

#### Scenario: Deduplicación intra-lote y concurrente ante cache miss
- **WHEN** un mismo pedido incluye dos ítems con idéntico texto y términos (por ejemplo `plot` igual a `fullplot`), o dos peticiones concurrentes solicitan la misma clave aún no cacheada
- **THEN** `llm-adapter` recibe un único ítem por esa clave y todos los solicitantes reciben la traducción resultante

#### Scenario: Errores de inferencia o de disponibilidad nunca se cachean
- **WHEN** `llm-adapter` devuelve `error: "invalid_output"` para un ítem o responde `503 Service Unavailable`
- **THEN** el servicio no guarda ninguna entrada en caché para ese ítem fallido y una solicitud posterior vuelve a intentar la traducción contra `llm-adapter`

### Requirement: Delegación en lote, espera cancelable en segundo plano y apagado ordenado
El servicio SHALL enviar únicamente los ítems únicos con *miss* de caché hacia `llm-adapter` (`POST /v1/translate`) agrupados en lotes de hasta `LLM_BATCH_SIZE` elementos con timeout `LLM_ADAPTER_TIMEOUT_S` (por defecto `60`, fijado en `48` s en Compose bajo el timeout del `backend`). La respuesta HTTP `200 OK` de `POST /v1/translate` MUST tener el formato `{"target_lang": "<código>", "items": [{"id": "<id>", "text": <string|null>, "cached": <bool>, "error": <string|null>}]}` respetando el orden exacto de los ítems recibidos y usando nulos explícitos (`text: null, error: "invalid_output"` cuando `llm-adapter` devuelva `invalid_output` para ese ítem).

Cuando un cliente HTTP cancela una petición a `POST /v1/translate` antes de completarse los lotes hacia `llm-adapter`, el servicio MUST dejar de bloquear la respuesta HTTP y retornar `503 Service Unavailable` con `error.code: "dependency_unavailable"`, mientras los lotes ya iniciados continúan ejecutándose bajo el ciclo de vida del servicio para persistir traducciones exitosas en caché y completar a otros solicitantes concurrentes. Al activarse el apagado global del proceso (por señal de terminación o por falla del servidor HTTP), el servicio MUST cancelar el contexto de los lotes antes de cerrar el servidor HTTP, impedir el inicio de nuevos chunks pendientes y esperar (`Wait()`) a que las tareas de fondo activas concluyan antes de cerrar la base SQLite. Si `llm-adapter` rechaza el pedido por error de configuración (`4xx`/`500`), el servicio MUST responder `500 Internal Server Error` con `error.code: "internal_error"`.

#### Scenario: Respuesta ordenada combinando ítems cacheados y nuevos en un mismo pedido
- **WHEN** un pedido contiene 3 ítems donde el primero ya está en caché, el segundo se traduce vía `llm-adapter` y el tercero vuelve de `llm-adapter` con `error: "invalid_output"`
- **THEN** el servicio responde `200 OK` con 3 ítems en el orden original: el primero con `cached: true, error: null`, el segundo con `cached: false, error: null` (y guardado en caché), y el tercero con `text: null, cached: false, error: "invalid_output"`

#### Scenario: El cliente HTTP excede su timeout durante lotes múltiples y el servicio persiste avances
- **WHEN** un cliente invoca `POST /v1/translate` con ítems que disparan múltiples lotes hacia `llm-adapter` y cancela su contexto mientras el primer lote sigue en curso
- **THEN** el manejador HTTP retorna de inmediato `503 Service Unavailable` con `error.code: "dependency_unavailable"` sin esperar los lotes restantes, y al completarse el lote activo su resultado válido queda persistido en la caché SQLite

#### Scenario: Apagado del proceso tras falla del servidor HTTP o señal con lotes activos
- **WHEN** el servidor HTTP termina por error o se recibe señal de apagado con lotes activos en curso
- **THEN** el contexto del servicio se cancela antes de cerrar las conexiones activas y el proceso espera a que las tareas de fondo concluyan antes de cerrar la base SQLite

### Requirement: Configuración efectiva por entorno y logs estructurados
Toda la configuración del servicio MUST leerse exclusivamente desde sus variables de entorno vigentes (`PORT`, `LLM_ADAPTER_URL`, `LLM_ADAPTER_TIMEOUT_S`, `LLM_BATCH_SIZE`, `TRANSLATION_MAX_ITEMS`, `CACHE_DB_PATH`, `CACHE_MAX_ENTRIES`) con valores por defecto funcionales compatibles con `docker-compose.yml` sin requerir archivo `.env`, sin leer ni validar variables ajenas como `RETRY_MAX_BACKOFF_S`. En la orquestación de despliegue, `LLM_TRANSLATION_MODEL` en `llm-adapter` MUST referenciar el ancla del modelo local común (`*llm-model`) sin permitir cadenas vacías. Si alguna variable configurada está definida vacía o posee un valor inválido (por ejemplo URL malformada o enteros no positivos), el proceso MUST registrar un evento `error` indicando la variable y terminar con código `1`. Los logs MUST emitirse por `stdout` como una línea JSON por evento conteniendo al menos `ts`, `level`, `service: "translator"` y `msg`, y MUST NOT registrar el texto completo de las sinopsis o reseñas en logs operativos.

#### Scenario: Arranque con configuración inválida o variable RETRY_MAX_BACKOFF_S ausente
- **WHEN** el servicio arranca sin `RETRY_MAX_BACKOFF_S` definida (o con `RETRY_MAX_BACKOFF_S=0`), o cuando `LLM_ADAPTER_URL` es inválida o `CACHE_MAX_ENTRIES=0`
- **THEN** en el primer caso inicia normalmente usando solo las variables efectivas; en los casos inválidos registra un evento JSON con `level: "error"`, `service: "translator"` y la variable afectada en `stdout` y termina con código `1`
