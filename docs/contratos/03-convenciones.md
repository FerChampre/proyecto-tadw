# 03 — Convenciones comunes

Reglas que todos los servicios cumplen, sin importar el lenguaje en que estén escritos. Cada servicio elige su lenguaje, así que **todo lo compartido se define acá o en los otros contratos, no en código compartido**.

---

## 1. Nombres de los servicios

Los nombres técnicos (servicio de Compose, hostname en la red, carpeta del repo y valor de `emitted_by` en los mensajes) están en inglés y en `kebab-case`. No usan guion bajo porque **no es válido en un hostname**: algunos clientes HTTP rechazan URLs como `http://catalog_api:8000`, y como cada servicio puede estar en un lenguaje distinto, no conviene arriesgarse.

| Nombre en el diagrama | Nombre técnico |
|---|---|
| `frontend` | `frontend` |
| `ms_backend` | `backend` |
| `catalog_api` | `catalog-api` |
| `ms_Sanitizador` | `sanitizer` |
| `IA_sanitizador` | `llm-adapter` |
| `ms_Recomendador` | `recommender` |
| `ms_auditor` | `auditor` |
| `MongoDB` | `mongo` |
| `RabbitMQ` | `rabbitmq` |

En los contratos, de acá en adelante, se usan los nombres técnicos.

## 2. Identificadores de datos

Como define el modelo canónico (D7): campos, colecciones y valores enumerados en **inglés `snake_case`**. Base de datos: `peliculas-proyectos` (la crea el script de la cátedra).

## 3. JSON

Vale para todas las APIs y mensajes:

- IDs de Mongo como **string hex de 24 caracteres** (D1). `_id` se expone como `id`.
- Fechas en **ISO-8601 UTC** con `Z`: `"2024-03-10T00:01:43Z"`.
- Los campos del contrato sin valor se envían como `null`; no se omiten.
- Nombres de campos en `snake_case`.

## 4. HTTP

| Tema | Convención |
|---|---|
| Puerto | Todos los servicios HTTP escuchan en el **8000** dentro de su contenedor. |
| Exposición | **Solo el `frontend` se publica en el host**, en `http://localhost:8080`. El frontend sirve la aplicación y redirige (*proxy*) `/api/*` al `backend`. Así el navegador habla con un único origen, no hace falta CORS y el backend no queda expuesto. |
| Versionado | Backend público: `/api/v1/...`. Servicios internos: `/v1/...`. |
| Paginación | Parámetros `page` (desde 1) y `page_size` (por defecto 24, máximo 100). Respuesta: `{ "items": [...], "page": 1, "page_size": 24, "total": 1234 }`. |
| Healthcheck | Todo servicio HTTP expone `GET /health`, que responde `200 {"status": "ok"}` si el proceso está vivo. **No depende del estado del sistema** ni de otras dependencias. Lo usa el healthcheck de Compose, así que la imagen tiene que poder ejecutarlo (con `curl`, `wget` o el runtime del propio lenguaje). |

### 4.1 Errores

Todas las respuestas de error usan el mismo formato:

```json
{ "error": { "code": "not_ready", "message": "La curación está en curso.", "details": { "state": "curation_started" } } }
```

| Status | `code` | Cuándo |
|---|---|---|
| 400 | `invalid_request` | Parámetros o cuerpo inválidos (`details` dice qué campo). |
| 404 | `not_found` | El recurso no existe. |
| 503 | `not_ready` | La función todavía no está habilitada por el estado del sistema. Lleva `Retry-After` (en segundos) y `details.state`. |
| 503 | `dependency_unavailable` | Una dependencia no respondió dentro del timeout. Lleva `Retry-After`. |
| 500 | `internal_error` | Error inesperado. |

## 5. Configuración

- Toda la configuración entra por **variables de entorno** en `UPPER_SNAKE_CASE`, con valores por defecto definidos en el `docker-compose.yml`. **No se requiere ningún `.env`** para levantar el sistema, porque eso sería un paso manual.
- Variables comunes:

| Variable | Ejemplo |
|---|---|
| `MONGO_URI` | `mongodb://catalog_api_user:…@mongo:27017/peliculas-proyectos` |
| `RABBITMQ_URI` | `amqp://app:…@rabbitmq:5672/` |
| `<SERVICIO>_URL` | `CATALOG_API_URL=http://catalog-api:8000` |
| `<DEPENDENCIA>_TIMEOUT_S` | `LLM_TIMEOUT_S=60` |
| `RETRY_MAX_BACKOFF_S` | `30` |

## 6. Timeouts y reintentos

Decidido en la máquina de estados (V2): no hay estado de error. Toda llamada a una dependencia (Mongo, RabbitMQ, el LLM u otro servicio) tiene **timeout**, y si falla se **reintenta dentro del proceso con backoff exponencial con tope** (1 s, 2 s, 4 s… hasta `RETRY_MAX_BACKOFF_S`). Un servicio **no se cae a propósito** porque una dependencia no está lista; `restart: on-failure` queda solo para errores inesperados.

## 7. Logs

Por `stdout`, **una línea JSON por evento**, con al menos `ts`, `level` (`debug`/`info`/`warn`/`error`), `service` y `msg`. Así `docker compose logs` se lee igual para todos los servicios, sin importar el lenguaje.

## 8. Redes

| Red | Servicios | `internal` |
|---|---|---|
| `frontend_net` | `frontend`, `backend` | **no**: Docker no permite publicar puertos en el host desde una red interna |
| `app_net` | `backend`, `catalog-api`, `recommender`, `auditor`, `sanitizer`, `llm-adapter`, `rabbitmq` | sí |
| `data_net` | `mongo`, `catalog-api`, `sanitizer`, `auditor` | sí |
| `egress_net` | `llm-adapter` (y el contenedor del LLM local, si lo hay) | **no**: es la única red con salida a internet |

El `frontend` solo está en `frontend_net`: **no puede resolver `mongo` ni conectarse** (requisito obligatorio del enunciado). Que `frontend_net` no sea interna solo le da salida a internet, no acceso a `mongo`, que está únicamente en `data_net`.

## 9. Usuarios de Mongo (mínimo privilegio)

Los crea un script propio en `/docker-entrypoint-initdb.d`, que corre después del de la cátedra.

| Usuario | Permisos |
|---|---|
| `sanitizer_user` | Lectura y escritura sobre `movies`, `reviews` y `curation`, más `createIndex` y `collMod` sobre `movies` y `reviews` (para los índices únicos y el validador). |
| `catalog_api_user` | Lectura sobre `movies` y `reviews`; escritura sobre `reviews` (reseñas nuevas) y sobre `movies` (`review_stats`). |
| `auditor_user` | Lectura y escritura sobre `audit_records`. |

`backend`, `recommender` y `llm-adapter` **no tienen credenciales de Mongo**.
