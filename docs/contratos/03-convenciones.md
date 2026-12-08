# 03 — Convenciones comunes

Reglas que todos los servicios cumplen, sin importar el lenguaje en que estén escritos. Cada servicio elige su lenguaje, así que **todo lo compartido se define acá o en los otros contratos, no en código compartido**.

---

## 1. Nombres de los servicios

Los nombres técnicos (servicio de Compose, hostname en la red, carpeta del repo y valor de `emitted_by` en los mensajes) están en inglés y en `kebab-case`. No usan guion bajo porque **no es válido en un hostname**: algunos clientes HTTP rechazan URLs como `http://catalog_api:8000`, y como cada servicio puede estar en un lenguaje distinto, no conviene arriesgarse.

| Nombre técnico |
|---|
| `frontend` |
| `backend` |
| `catalog-api` |
| `sanitizer` |
| `llm-adapter` |
| `recommender` |
| `auditor` |
| `translator` |
| `chatbot` |
| `mongo` |
| `rabbitmq` |

El diagrama y los contratos usan los nombres técnicos.

## 2. Identificadores de datos

Como define el modelo canónico (D7): campos, colecciones y valores enumerados en **inglés `snake_case`**. Base de datos: `peliculas-proyectos` (la crea el script de la cátedra).

## 3. JSON

Vale para todas las APIs y mensajes:

- Los `ObjectId` (películas y reseñas, y las referencias a ellas como `movie_id` o `document_id`) viajan como **string hex de 24 caracteres** (D1). `_id` se expone como `id`. Excepción: el `_id` de los registros de auditoría es un UUID y se expone como `record_id` ([01-modelo-canonico.md](01-modelo-canonico.md) §3.4).
- Los subdocumentos no se aplanan: `imdb.rating` viaja como `{"imdb": {"rating": 7.2}}`.
- Fechas en **ISO-8601 UTC** con `Z`: `"2024-03-10T00:01:43Z"`.
- Los campos del contrato sin valor se envían como `null`; no se omiten.
- Nombres de campos en `snake_case`.

## 4. HTTP

| Tema | Convención |
|---|---|
| Puerto | Todos los servicios HTTP, **incluido el `frontend`**, escuchan en el **8000** dentro de su contenedor. |
| Exposición | **Solo el `frontend` se publica en el host**, con el mapeo `8080:8000` (`http://localhost:8080`). El frontend sirve la aplicación y redirige (*proxy*) `/api/*` al `backend` **sin reescribir la ruta**: `/api/movies` llega al backend como `/api/movies`. Así el navegador habla con un único origen, no hace falta CORS y el backend no queda expuesto. |
| Versionado | Backend: rutas bajo `/api/...`, **sin versión**. Su único cliente es nuestro frontend, que se despliega junto con él, así que no hay clientes viejos que mantener. Servicios internos: `/v1/...`. |
| Paginación | Parámetros `page` (desde 1) y `page_size` (por defecto 24, máximo 100). Respuesta: `{ "items": [...], "page": 1, "page_size": 24, "total": 1234 }`. |
| Idioma | La API pública recibe el idioma en la cookie `lang` (`es`; sin cookie o cualquier otro valor, inglés sin error) y responde `Content-Language` en ficha y reseñas, más `Vary: Cookie` en las respuestas que dependen de la cookie ([05-apis.md](05-apis.md) §1.1). Los servicios internos no usan la cookie. |
| Healthcheck | Todo servicio HTTP, incluido el `frontend`, expone `GET /health` (en el backend, fuera de `/api`), que responde `200 {"status": "ok"}` si el proceso está vivo. **No depende del estado del sistema** ni de otras dependencias. Lo usa el healthcheck de Compose, así que la imagen tiene que poder ejecutarlo (con `curl`, `wget` o el runtime del propio lenguaje). |

### 4.1 Errores

Todas las respuestas de error usan el mismo formato:

```json
{ "error": { "code": "not_ready", "message": "La curación está en curso.", "details": { "state": "curation_started" } } }
```

| Status | `code` | Cuándo |
|---|---|---|
| 400 | `invalid_request` | Parámetros o cuerpo inválidos (`details` dice qué campo). |
| 404 | `not_found` | El recurso no existe. |
| 503 | `not_ready` | La función todavía no está habilitada por el estado del sistema, o el servicio todavía se está preparando (por ejemplo, el recomendador cargando su modelo). Lleva `Retry-After` (en segundos) y `details.state`: `initializing`, `curation_started`, `curation_finished` o `indexed`. |
| 503 | `dependency_unavailable` | Una dependencia no respondió dentro del timeout o respondió que no está disponible. Lleva `Retry-After`. |
| 500 | `internal_error` | Error inesperado. |

**IDs que no existen.** Un ID con formato inválido es `400`. Si el formato es válido pero el recurso no existe, depende de dónde viene el ID:

- **En la ruta** (`/movies/{movie_id}`, `/users/{user_id}/...`): `404`, porque es el recurso que se pide.
- **En el cuerpo o en la query** (el `user_id` al emitir una reseña): `400`, porque es un dato inválido del pedido. `details` dice qué campo.

## 5. Configuración

- Toda la configuración entra por **variables de entorno** en `UPPER_SNAKE_CASE`, con valores por defecto definidos en el `docker-compose.yml`. **No se requiere ningún `.env`** para levantar el sistema, porque eso sería un paso manual.
- Variables comunes:

| Variable | Ejemplo |
|---|---|
| `MONGO_URI` | `mongodb://mongo:27017/peliculas-proyectos` (sin credenciales por ahora, §9) |
| `RABBITMQ_URI` | `amqp://app:…@rabbitmq:5672/` |
| `<SERVICIO>_URL` | `CATALOG_API_URL=http://catalog-api:8000` |
| `<DEPENDENCIA>_TIMEOUT_S` | `LLM_TIMEOUT_S=60` |
| `RETRY_MAX_BACKOFF_S` | `30` |
| `LLM_ADAPTER_RETRY_S` | `5` (solo `sanitizer`, §6) |

## 6. Timeouts y reintentos

Decidido en la máquina de estados (V2): no hay estado de error. Toda llamada a una dependencia (Mongo, RabbitMQ, el LLM u otro servicio) tiene **timeout**, y si falla se **reintenta dentro del proceso con backoff exponencial con tope** (1 s, 2 s, 4 s… hasta `RETRY_MAX_BACKOFF_S`). Un servicio **no se cae a propósito** porque una dependencia no está lista; `restart: on-failure` queda solo para errores inesperados.

**Excepción: el `503` de `llm-adapter` al `sanitizer`.** Ese `503` dice que ningún modelo está disponible para resolver el lote. El `sanitizer` reenvía el mismo lote con una **espera fija** de `LLM_ADAPTER_RETRY_S` (5 s, igual al `Retry-After` del adaptador), sin límite de intentos: el lote no avanza ni se descarta hasta que el adaptador lo resuelva ([06-reglas-de-curacion.md](06-reglas-de-curacion.md) §3, regla 8). Los timeouts y errores de red hacia `llm-adapter` siguen la regla general.

## 7. Logs

Por `stdout`, **una línea JSON por evento**, con al menos `ts`, `level` (`debug`/`info`/`warn`/`error`), `service` y `msg`. Así `docker compose logs` se lee igual para todos los servicios, sin importar el lenguaje.

## 8. Redes

| Red | Servicios | `internal` |
|---|---|---|
| `frontend_net` | `frontend`, `backend` | **no**: Docker no permite publicar puertos en el host desde una red interna |
| `app_net` | `backend`, `catalog-api`, `recommender`, `auditor`, `translator`, `chatbot`, `sanitizer`, `llm-adapter`, `rabbitmq` | sí |
| `data_net` | `mongo`, `catalog-api`, `sanitizer`, `auditor` | sí |
| `llm_net` | `llm-adapter`, `ollama` | sí: el modelo local de Ollama se descarga durante el build y Ollama nunca tiene salida a internet |
| `egress_net` | `llm-adapter` | opcional (`internal: ${LLM_EGRESS_INTERNAL:-false}`): salida a internet solo para llamadas opcionales de `llm-adapter` a la API de Gemini cuando hay `SANITIZER_GEMINI_API_KEY`; con `LLM_EGRESS_INTERNAL=true` queda interna |

El `frontend` solo está en `frontend_net`: **no puede resolver `mongo` ni conectarse** (requisito obligatorio del enunciado). Que `frontend_net` no sea interna solo le da salida a internet, no acceso a `mongo`, que está únicamente en `data_net`.

## 9. Acceso a Mongo

**Por ahora `mongo` corre sin autenticación.** El script de la cátedra (`mongo-init.sh`) importa el dataset con `mongoimport` y `mongosh` sin credenciales: con la autenticación activada fallaría, y no queremos modificarlo ni escribir contraseñas en los scripts. El aislamiento que exige el enunciado lo da la red: `mongo` está solo en `data_net`, que es interna, y únicamente `catalog-api`, `sanitizer` y `auditor` están en ella (§8).

Cada servicio usa solo estas colecciones. Es parte del contrato aunque Mongo todavía no lo haga cumplir:

| Servicio | Acceso |
|---|---|
| `sanitizer` | Lectura y escritura sobre `movies`, `reviews` y `curation`, más `createIndex` y `collMod` sobre `movies` y `reviews` (para los índices únicos y el validador). |
| `catalog-api` | Lectura sobre `movies` y `reviews`; escritura solo sobre `reviews` (reseñas nuevas). |
| `auditor` | Lectura y escritura sobre `audit_records`. |

`backend`, `recommender`, `translator`, `chatbot` y `llm-adapter` **no acceden a Mongo**.

**Pendiente: usuarios con mínimo privilegio.** Más adelante se activa la autenticación y se crea un usuario por servicio con los permisos de la tabla. Las contraseñas entran por variables de entorno (§5) y los scripts las leen de ahí: nunca se escriben en un script. Al activarla, la carga inicial del dataset también va a necesitar credenciales.
