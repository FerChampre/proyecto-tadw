# 05 — APIs HTTP

Endpoints de cada servicio. Formatos de JSON, paginación (`Page<T>`) y errores según [03-convenciones.md](03-convenciones.md). Vistas (`MovieSummary`, `MovieDetail`, `PublicReview`, `User`) según [01-modelo-canonico.md](01-modelo-canonico.md) §4.

```text
navegador ──▶ frontend ──/api/*──▶ backend ──▶ catalog-api
                                      ├──────▶ recommender
                                      ├──────▶ auditor
                                      ├──────▶ translator ──▶ llm-adapter ──▶ ollama (local)
                                      └──────▶ chatbot ──▶ catalog-api / recommender / llm-adapter
sanitizer ──▶ llm-adapter ──▶ ollama (local) / Gemini (opcional en egress_net)
recommender ──▶ catalog-api (exportación)
```

---

## 1. `backend` — API pública (`/api`)

La consume el frontend a través de su proxy. El backend es el único punto de entrada. Todas las rutas de la tabla van bajo `/api`, **sin versión** ([03-convenciones.md](03-convenciones.md) §4): por ejemplo, `GET /api/movies`.

| Método y ruta | Respuesta | Errores |
|---|---|---|
| `GET /status` | `{ "state": "curation_finished", "features": { "vote": true, "recommendations": false, "chat": false } }`. `state` es `initializing`, `curation_started`, `curation_finished` o `indexed` ([02-maquina-de-estados.md](02-maquina-de-estados.md) §2). | — |
| `GET /users` | `{ "items": [User] }`: los 2.000 usuarios, desde la lista del backend (D9). | — |
| `GET /users/{user_id}/reviews?page=&page_size=` | `Page<UserReview>`: las reseñas del usuario, ordenadas por `date` descendente (las `null` al final), con `movie` (`MovieSummary \| null`) hidratado en lote desde `catalog-api` (`GET /v1/movies?ids=…`) sin traducir. Con `comment` traducido si `lang=es` (§1.1); emite `Content-Language` y `Vary: Cookie`. | 400, 404, 503 `dependency_unavailable` |
| `GET /genres` | `{ "items": [{ "value": "Action", "label": "Acción" }, …] }`: el catálogo cerrado de 25 géneros, con la etiqueta en el idioma de la cookie `lang` (§1.1) y `Vary: Cookie`. `value` es el que se usa para filtrar. | — |
| `GET /movies?q=&genre=&page=&page_size=` | `Page<MovieSummary>` | 400 |
| `GET /movies/{movie_id}` | `MovieDetail`: `plot` y `fullplot` traducidos si `lang=es` (§1.1, conservando `title` intacto); emite `Content-Language` y `Vary: Cookie`. | 400, 404 |
| `GET /movies/{movie_id}/reviews?page=&page_size=` | `Page<PublicReview>`: `comment` traducido si `lang=es` (§1.1); emite `Content-Language` y `Vary: Cookie`. | 400, 404 |
| `POST /movies/{movie_id}/reviews` | `202 { "message_id": "…" }` | 400, 404, 503 `not_ready`, 503 `dependency_unavailable` |
| `GET /users/{user_id}/recommendations?limit=` | `{ "strategy": "personalized" \| "popular_fallback", "items": [MovieSummary + "score"] }` | 400, 404, 503 `not_ready`, 503 `dependency_unavailable` |
| `GET /movies/{movie_id}/similar?limit=` | `{ "items": [MovieSummary + "score"] }` | 400, 404, 503 `not_ready`, 503 `dependency_unavailable` |
| `GET /audit/summary` | Igual que `auditor` `GET /v1/summary`. | 503 `dependency_unavailable` |
| `GET /audit/records?…` | Igual que `auditor` `GET /v1/records`. | 400, 503 |
| `POST /chat` | `{ "reply": "…", "movies": [MovieSummary] }`. Recibe `{ "message", "history?", "user_id?" }`; usa la cookie `lang` (`Vary: Cookie`, `Content-Language`) y delega en `chatbot` (RF-LLM-02). | 400, 503 `not_ready`, 503 `dependency_unavailable` |

- **`POST /movies/{movie_id}/reviews`** recibe `{ "user_id": "usr_0042", "rating": 4, "comment": "…" }`. El backend valida los campos, verifica que la película exista en `catalog-api`, completa `user_name` y `user_email` desde su lista y publica `review.submitted` ([04-mensajes.md](04-mensajes.md) §5.2). Responde `202` cuando el broker confirma.
- **Usuarios inexistentes** (regla de [03-convenciones.md](03-convenciones.md) §4.1): el backend valida el `user_id` contra su lista. En las rutas `/users/{user_id}/...`, un formato inválido es `400` y un usuario que no está en la lista es `404`. En el `POST` de reseñas el `user_id` viene en el cuerpo, así que un usuario que no está en la lista es `400`. Como el backend filtra antes, `catalog-api` y el `recommender` solo reciben usuarios válidos.
- **Habilitación según el estado** ([02-maquina-de-estados.md](02-maquina-de-estados.md) §7): votos y traducción desde `curation_finished` (antes la lectura de ficha/reseñas degrada a `200 Content-Language: en`); recomendaciones y asistente (`POST /api/chat`) en `indexed`. Antes de habilitarse, votos, recomendaciones y chat responden `503 not_ready` con `details.state`.
- **`/status`**: el frontend lo consulta **cada 3 segundos** hasta que `state` es `indexed`, y después cada 30 segundos. `features` (`vote`, `recommendations`, `chat`) sale solo del estado: `recommendations: true` / `chat: true` no garantiza que el recomendador ya haya cargado su modelo (ver el punto siguiente).
- **Recomendaciones**: el backend pide los IDs al `recommender`, los completa con `catalog-api` (`GET /v1/movies?ids=…`) y devuelve la `strategy` que eligió el recomendador, para que el frontend pueda titular la sección (por ejemplo, "Populares" en vez de "Recomendadas para vos" con `popular_fallback`). Si el recomendador falla, ya sea porque no responde dentro del timeout o porque responde `503` (pasa mientras carga el modelo en un warm start, aunque el estado ya sea `indexed`), el backend responde `503 dependency_unavailable` con `Retry-After` y el frontend muestra la sección como "cargando". **No reenvía el `503 not_ready` del recomendador**: su `details.state` diría `indexed` y el frontend no podría distinguirlo de un bloqueo por estado.

### 1.1 Idioma (cookie `lang`)

Lo agregó el frontend el 2026-12-06 para la traducción de contenidos (RF-LLM-01).

- **El idioma va en la cookie `lang`**, no en la query ni en el cuerpo.
  - La escribe el frontend cuando el usuario elige el idioma, y el navegador la manda sola en todos los pedidos a `/api`, incluidos los `POST`. El backend lee la **primera** cookie `lang`.
  - Sin la cookie, todo va en inglés, como está guardado.
  - Con `lang=es`, los textos traducibles van en español, si se pueden traducir.
  - Cualquier otro valor se trata silenciosamente como inglés, sin error: es una preferencia, no un parámetro del pedido.
- **Qué se traduce:**
  - `plot` y `fullplot` de `MovieDetail`;
  - `comment` de `PublicReview` / `UserReview`, en las reseñas de la película y en las del usuario (ningún campo de `movie` se traduce);
  - las etiquetas (`label`) de `GET /genres`, con mapa estático fijo en español (sin llamar al LLM).
- **Qué no se traduce:**
  - identificadores;
  - títulos y nombres propios: `title`, `cast`, `directors`, `writers`, `user_name`;
  - valores de vocabulario cerrado: `genres` en las vistas de películas (siguen siendo valores, que el frontend muestra con la etiqueta de `GET /genres`), `type`, `rated`, `state`, `strategy`, `category`, `action`, `source`, `rating_source`;
  - los datos de auditoría (`before`, `after`, `justification`, `llm_input`), que son evidencia;
  - `error.message`, que el frontend no muestra.
- **`Content-Language` y `Vary: Cookie`:** las respuestas con texto libre traducible (`GET /movies/{movie_id}`, `GET /movies/{movie_id}/reviews`, `GET /users/{user_id}/reviews`) llevan `Content-Language: es` si todos esos textos quedaron en español, `es, en` si algunos quedaron en español y otros en inglés porque no se pudieron traducir, o `en` si ninguno quedó en español (no hacía falta traducir, no se pudo o la traducción todavía no está habilitada); además, todas las rutas dependientes de la cookie (`GET /genres`, ficha y reseñas) emiten `Vary: Cookie` (las rutas independientes de ella no la emiten).
- **Una lectura nunca falla por la traducción, y lo que se pudo traducir se muestra traducido.** Si el traductor no responde dentro de `TRANSLATOR_TIMEOUT_S` (`55` s en compose, por debajo de los `70` s del proxy nginx) o responde con error, se devuelve el original completo con `Content-Language: en`. Si responde con algunos ítems con error (§6), esos textos quedan en el inglés original y los demás van traducidos, con `Content-Language: es, en`; el frontend lo avisa. Cambió el 2026-12-08: antes cualquier ítem con error devolvía todo en inglés, para no mezclar idiomas. Durante el cold start, el `llm-adapter` está ocupado infiriendo notas y `backend` omite traducir hasta `curation_finished`.
- **Las traducciones se guardan** en caché persistente (`translator` con SQLite WAL, §6) por contenido, términos e idioma, y `llm-adapter` resuelve cada texto nuevo en `POST /v1/translate` (§5).

---

## 2. `catalog-api` (`/v1`, interno)

Responde siempre, incluso durante la curación, con lectura tolerante: los valores que no puede interpretar salen como `null` ([01-modelo-canonico.md](01-modelo-canonico.md) §5).

| Método y ruta | Respuesta |
|---|---|
| `GET /v1/movies?q=&genre=&page=&page_size=` | `Page<MovieSummary>`. `q` busca en el título (subcadena, sin distinguir mayúsculas). `genre` es un valor del catálogo cerrado. |
| `GET /v1/movies?ids=id1,id2,…` | `{ "items": [MovieSummary] }`: hasta 100 IDs, en el orden pedido; los que no existen se omiten. Si viene `ids`, se ignoran los demás parámetros. |
| `GET /v1/movies/{movie_id}` | `MovieDetail` o 404. |
| `GET /v1/movies/{movie_id}/reviews?page=&page_size=` | `Page<PublicReview>`, ordenadas por `date` descendente (las `null` al final). |
| `GET /v1/users/{user_id}/reviews?page=&page_size=` | `Page<PublicReview>`, ordenadas por `date` descendente (las `null` al final) (RF-CAT-02). La usa el backend para `GET /api/users/{user_id}/reviews`. `catalog-api` no conoce la lista de usuarios: un `user_id` sin reseñas devuelve una página vacía. |
| `GET /v1/export/ratings` | Exportación para el recomendador (§2.1). |
| `GET /v1/export/movies` | Exportación para el recomendador (§2.1). |

### 2.1 Exportación para el recomendador

Formato **NDJSON** (`application/x-ndjson`): un objeto JSON por línea, enviado en *streaming*. Solo está disponible en `curation_finished` o `indexed`; antes responde `503 not_ready`.

| Endpoint | Campos de cada línea |
|---|---|
| `/v1/export/ratings` | `user_id`, `movie_id`, `rating`, `date` |
| `/v1/export/movies` | `id`, `title`, `year`, `genres`, `directors`, `cast`, `writers`, `countries`, `languages`, `plot`, `imdb.rating`, `imdb.votes`, `type`. `imdb` va como objeto anidado, igual que en la base: `"imdb": {"rating": 7.2, "votes": 1234}`. |

Si el recomendador necesita más campos, se agregan en una nueva versión (`/v2/export/...`) sin romper la actual.

---

## 3. `recommender` (`/v1`, interno)

| Método y ruta | Respuesta |
|---|---|
| `GET /v1/users/{user_id}/recommendations?limit=` | `{ "strategy": "personalized" \| "popular_fallback", "items": [{ "movie_id": "…", "score": 0.87 }] }`. `limit` va de 1 a 50 (por defecto 10). Excluye las películas que el usuario ya calificó. Si el usuario no tiene historial suficiente, usa la estrategia de respaldo (RF-REC-04). |
| `GET /v1/movies/{movie_id}/similar?limit=` | `{ "items": [{ "movie_id": "…", "score": 0.91 }] }`, o 404 si la película no está en el modelo. |
| `GET /v1/search?q=&genre=&year_from=&year_to=&limit=` | `{ "items": [{ "movie_id": "…", "score": 0.91 }] }`. Búsqueda en memoria TF-IDF multi-campo + filtros estructurados (`genre` del catálogo cerrado, `year_from`/`year_to` en `1870..2100`, `limit` de 1 a 50 con defecto 8; exige al menos un criterio o responde `400 invalid_request`). Usado por `chatbot` (RF-LLM-02). |

- **Objetivo de latencia: menos de 100 ms**, medidos en el recomendador. Se responde desde estructuras en memoria; nunca se entrena durante un pedido.
- Mientras el modelo no está cargado, responde `503 not_ready` con `Retry-After`. Pasa en el cold start hasta que entrena, y en el warm start durante los segundos en que carga el modelo desde su volumen, aunque el estado ya sea `indexed`.
- **No valida usuarios** (lo hace el backend, §1) y nunca responde 404 por un usuario: uno sin historial suficiente recibe `popular_fallback`.

---

## 4. `auditor` (`/v1`, interno)

| Método y ruta | Respuesta |
|---|---|
| `GET /v1/summary` | `{ "total_records": 4210, "by_category": [{ "category": "invalid_year", "action": "normalized", "count": 434 }], "last_record_at": "…" }`. `by_category` tiene un elemento por cada par `(category, action)`, sin separar por `source`. `last_record_at` es `null` si no hay registros. |
| `GET /v1/records?category=&collection=&action=&source=&document_id=&page=&page_size=` | `Page<AuditRecord>` (vista de [01-modelo-canonico.md](01-modelo-canonico.md) §4), ordenado por `occurred_at` **descendente** (los más recientes primero) y, a igual fecha, por `record_id`, para que la paginación sea estable. |

Responde en todos los estados. Durante la curación muestra lo procesado hasta el momento.

---

## 5. `llm-adapter` (`/v1`, interno)

**Es el único componente que conoce el LLM.** El sanitizador le pide una tarea y no sabe qué modelo ni qué proveedor hay detrás. Cambiar de LLM es cambiar variables de entorno de este servicio.

| Método y ruta | Descripción |
|---|---|
| `POST /v1/rating-inference` | Infiere la calificación de reseñas a partir del texto. |
| `POST /v1/translate` | Traduce hasta `LLM_BATCH_SIZE` textos al español (`target_lang: "es"`) respetando términos de `preserve_terms` presentes en el texto (siempre con modelo local). |
| `POST /v1/chat` | Resuelve un turno conversacional para `chatbot`: recibe `{ "system?", "messages": [{ "role": "user" \| "assistant", "content" }], "json_schema?", "max_tokens?" }` (hasta 20 mensajes, `max_tokens` 1..4096, defecto 512) y devuelve `200 { "content", "provider": "local" \| "remote" \| "fake", "model" }`. |

Pedido en lote para `/v1/rating-inference` (de 1 a `LLM_BATCH_SIZE` reseñas por llamada, por defecto 20) y formato equivalente con `target_lang` / `preserve_terms` en `/v1/translate`:

```json
{ "items": [ { "id": "6af3753e68313c9a2da138a5", "text": "A thoroughly engaging and well-crafted movie…" } ] }
```

Respuesta `200`: un resultado por cada `id`, en cualquier orden.

```json
{ "items": [
  { "id": "6af3753e68313c9a2da138a5", "rating": 5,
    "justification": "Praises the script and the performances without reservations.", "error": null },
  { "id": "…", "rating": null, "justification": null, "error": "invalid_output" }
] }
```

- **El adaptador valida la salida del modelo:** `rating` entero de 1 a 5 y `justification` no vacía. Al modelo remoto (Gemini) le pide la justificación en inglés, como todos los textos de los datos, pero no valida el idioma; si pasa de 300 caracteres, la recorta. Al modelo local no le pide justificación: las reseñas que resuelve vuelven con el texto fijo "Rating inferred by local model based on review tone; without justification.". Si el modelo devuelve algo inválido para una reseña, esa reseña vuelve con `error: "invalid_output"`. El adaptador no decide nada sobre los datos: es el sanitizador el que, al leer ese resultado, elimina la reseña ([06-reglas-de-curacion.md](06-reglas-de-curacion.md) §3).
- Si el proveedor no responde dentro de `LLM_TIMEOUT_S`, rechaza la conexión o responde un error 5xx, el pedido completo responde `503 dependency_unavailable`. **La falta de disponibilidad nunca vuelve como `invalid_output`**, que queda solo para las salidas del modelo que no sirven: si para alguna reseña no queda ningún modelo que pueda responder (por ejemplo, el modelo local cuando tiene que resolver las que el remoto dejó inválidas), el pedido completo es `503`, aunque las demás ya estén resueltas. Así el sanitizador reintenta el lote en vez de eliminar esas reseñas ([06-reglas-de-curacion.md](06-reglas-de-curacion.md) §3, regla 8).

**Configuración:**

| Variable | Valores |
|---|---|
| `LLM_PROVIDER` | `openai_compatible` (por defecto): el modelo local servido por Ollama, con su API compatible con OpenAI. `fake`: determinista, sin LLM, para desarrollo y tests. |
| `LLM_BASE_URL`, `LLM_MODEL` | `http://ollama:11434/v1` y el modelo local. |
| `LLM_TRANSLATION_MODEL` | Opcional: modelo usado en `POST /v1/translate` (por defecto igual a `LLM_MODEL`). |
| `LLM_BATCH_SIZE` | Máximo de reseñas o textos por pedido. Es la misma variable con la que el sanitizador arma sus lotes: se define una sola vez en el compose. |
| `LLM_ITEMS_PER_CALL`, `LLM_MAX_CONCURRENCY` | Internas del adaptador: reseñas por llamada al modelo y llamadas en curso a la vez entre todos los pedidos y tareas (`/v1/rating-inference`, `/v1/translate` y `/v1/chat` comparten el mismo semáforo, igual a los slots de Ollama). |
| `LLM_REMOTE_API_KEY` | Opcional (en compose toma `${SANITIZER_GEMINI_API_KEY:-}`). Si está definida y `LLM_PROVIDER=openai_compatible`, habilita Gemini como primario en `/v1/rating-inference` y `/v1/chat` con gate compartido y respaldo automático en Ollama. Sin key queda apagado. |
| `LLM_REMOTE_MODEL`, `LLM_REMOTE_BASE_URL`, `LLM_REMOTE_TIMEOUT_S`, `LLM_REMOTE_DAILY_LIMIT`, `LLM_REMOTE_RPM` | Parámetros del proveedor remoto (`gemini-3.5-flash-lite`, endpoint v1beta de Google, timeout `20` s, límite diario `500` y `15` RPM por defecto). |

Por defecto el adaptador opera 100 % en local contra el servicio `ollama` dentro de `llm_net` (`internal: true`), sin claves ni salida a internet. Cuando se configura `SANITIZER_GEMINI_API_KEY`, `llm-adapter` sale únicamente a Gemini mediante `egress_net` (que puede forzarse a modo interno offline con `LLM_EGRESS_INTERNAL=true`; 03 §8). `/v1/translate` nunca usa el proveedor remoto y `ollama` nunca tiene salida a internet.

El asistente cinéfilo (`RF-LLM-02`) se apoya en `POST /v1/chat` consumido por el microservicio dedicado `chatbot` (§7).

---

## 6. `translator` (`/v1`, interno)

Microservicio en Go 1.24 (`app_net`) encargado de la traducción dinámica (`RF-LLM-01`) con caché persistente SQLite WAL en volumen local (`translator_cache:/data/cache`), deduplicación intra-lote y deduplicación concurrente (`singleflight`). No accede a MongoDB, RabbitMQ ni tiene visibilidad sobre `ollama`/`llm_net`. Se ejecuta con usuario no-root (`appuser`) y escucha en `:8000` (`PORT`).

| Método y ruta | Respuesta |
|---|---|
| `GET /health` | `200 { "status": "ok" }` (independiente de `llm-adapter` y del estado de la caché SQLite). |
| `POST /v1/translate` | Recibe `{"target_lang", "items": [{"id", "text", "preserve_terms"}]}` (`target_lang` en `{en, es}`, hasta `TRANSLATION_MAX_ITEMS`, `preserve_terms` hasta 20 términos por ítem) y devuelve `{"target_lang", "items": [{"id", "text", "cached", "error"}]}`: cada ítem trae `text` o un `error` por ítem (`invalid_output`: el modelo devolvió algo ilegible; `unavailable`: su lote hacia `llm-adapter` no se resolvió por timeout, `503`/`5xx` o apagado; `internal_error`: `llm-adapter` rechazó el lote o falló algo inesperado). Responde `200` si al menos un ítem tiene `text` (de caché o recién traducido), aunque otros fallen. Para `"en"` hace bypass directo sin tocar caché ni `llm-adapter`. Solo cachea traducciones válidas (`error: null` y texto no vacío) con política LRU (`CACHE_MAX_ENTRIES`, por defecto `50000`). |

**Códigos de error (`error.code`):**
- `400 invalid_request`: JSON inválido o con datos adicionales, `target_lang` fuera de `{en, es}`, `items` vacío o `> TRANSLATION_MAX_ITEMS`, `id` vacío o duplicado, `text` en blanco, o `preserve_terms` con más de 20 elementos / elementos no string (`details.field` indica el campo).
- `404 not_found` / `405 invalid_request`: ruta inexistente o método HTTP distinto del admitido (con cabecera `Allow`).
- `503 dependency_unavailable` (con cabecera `Retry-After: 5`): `llm-adapter` no responde dentro de `LLM_ADAPTER_TIMEOUT_S` o responde `503`/`5xx` distinto de `internal_error`, y **ningún ítem** del pedido se pudo resolver (ni desde la caché); o el cliente HTTP cancela la petición (`ctx.Done()`). Si algún ítem se resolvió, responde `200` y los demás llevan `error: "unavailable"`. Los lotes ya iniciados continúan bajo el contexto de ciclo de vida del servicio para persistir avances en caché y completar a otros solicitantes *singleflight*, y se drenan ordenadamente antes de cerrar SQLite al apagar.
- `500 internal_error`: fallo inesperado o rechazo de configuración (`4xx`/`500 internal_error`) reportado por `llm-adapter`, cuando ningún ítem del pedido se pudo resolver. Si algún ítem se resolvió, responde `200` y los demás llevan `error: "internal_error"`.

**Variables de entorno efectivas:**

| Variable | Por defecto | Descripción |
|---|---|---|
| `PORT` | `8000` | Puerto HTTP de escucha (`1..65535`). |
| `LLM_ADAPTER_URL` | `http://llm-adapter:8000` | URL base HTTP(S) de `llm-adapter`. |
| `LLM_ADAPTER_TIMEOUT_S` | `60` | Timeout por lote hacia `llm-adapter` (segundos). |
| `LLM_BATCH_SIZE` | `20` | Máximo de ítems nuevos por llamada a `llm-adapter`. |
| `TRANSLATION_MAX_ITEMS` | `100` | Límite máximo de ítems admitidos en `POST /v1/translate`. |
| `CACHE_DB_PATH` | `/data/cache/translations.db` | Ruta al archivo SQLite WAL de traducciones. |
| `CACHE_MAX_ENTRIES` | `50000` | Capacidad máxima con poda LRU de entradas cacheadas. |

---

## 7. `chatbot` (`/v1`, interno)

Microservicio en Go 1.24 (`app_net`) encargado del asistente cinéfilo conversacional RAG (`RF-LLM-02`). No accede a MongoDB, RabbitMQ ni tiene visibilidad directa sobre `ollama`/`llm_net`. Se ejecuta con usuario no-root (`appuser`) y escucha en `:8000` (`PORT`).

| Método y ruta | Respuesta |
|---|---|
| `GET /health` | `200 { "status": "ok" }` (independiente del estado de `catalog-api`, `recommender` y `llm-adapter`). |
| `POST /v1/chat` | Recibe `{ "message", "history?", "user_id?", "lang?" }` (`message` 1..1000 caracteres, `history` hasta 20 turnos `user`\|`assistant`, `lang` en `{es, en}` con defecto `es`). Extrae la intención, recupera películas reales mediante `catalog-api` y `recommender` (`GET /v1/search` y recomendaciones personalizadas si hay `user_id`), genera la respuesta fundamentada vía `POST /v1/chat` en `llm-adapter` verificando que las películas referenciadas pertenezcan al catálogo recuperado, y devuelve `200 { "reply": "…", "movies": [MovieSummary] }`. |

**Códigos de error (`error.code`):**
- `400 invalid_request`: JSON inválido o con campos desconocidos, datos adicionales tras el objeto, `message` vacío o `> 1000` caracteres, `history` con más de 20 turnos o rol/contenido inválido, o `lang` distinto de `es`/`en` (`details.field` indica el campo).
- `404 not_found` / `405 invalid_request`: ruta inexistente o método HTTP distinto del admitido (con cabecera `Allow`).
- `503 dependency_unavailable` (con cabecera `Retry-After: 5`): `catalog-api`, `recommender` o `llm-adapter` no están disponibles, agotan timeout o la petición es cancelada.
- `500 internal_error`: fallo inesperado o panic recuperado.

**Variables de entorno efectivas:**

| Variable | Por defecto | Descripción |
|---|---|---|
| `PORT` | `8000` | Puerto HTTP de escucha (`1..65535`). |
| `CATALOG_API_URL` | `http://catalog-api:8000` | URL base HTTP(S) de `catalog-api`. |
| `CATALOG_API_TIMEOUT_S` | `5` | Timeout por llamada a `catalog-api` (segundos). |
| `RECOMMENDER_URL` | `http://recommender:8000` | URL base HTTP(S) de `recommender`. |
| `RECOMMENDER_TIMEOUT_S` | `5` | Timeout por llamada a `recommender` (segundos). |
| `LLM_ADAPTER_URL` | `http://llm-adapter:8000` | URL base HTTP(S) de `llm-adapter`. |
| `LLM_ADAPTER_TIMEOUT_S` | `22` (`35` en compose) | Timeout por llamada a `llm-adapter` (segundos). |
