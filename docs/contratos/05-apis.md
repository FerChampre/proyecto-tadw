# 05 — APIs HTTP

Endpoints de cada servicio. Formatos de JSON, paginación (`Page<T>`) y errores según [03-convenciones.md](03-convenciones.md). Vistas (`MovieSummary`, `MovieDetail`, `PublicReview`, `User`) según [01-modelo-canonico.md](01-modelo-canonico.md) §4.

```text
navegador ──▶ frontend ──/api/*──▶ backend ──▶ catalog-api
                                      ├──────▶ recommender
                                      └──────▶ auditor
sanitizer ──▶ llm-adapter ──▶ ollama (modelo local)
recommender ──▶ catalog-api (exportación)
```

---

## 1. `backend` — API pública (`/api`)

La consume el frontend a través de su proxy. El backend es el único punto de entrada. Todas las rutas de la tabla van bajo `/api`, **sin versión** ([03-convenciones.md](03-convenciones.md) §4): por ejemplo, `GET /api/movies`.

| Método y ruta | Respuesta | Errores |
|---|---|---|
| `GET /status` | `{ "state": "curation_finished", "features": { "vote": true, "recommendations": false } }`. `state` es `initializing`, `curation_started`, `curation_finished` o `indexed` ([02-maquina-de-estados.md](02-maquina-de-estados.md) §2). | — |
| `GET /users` | `{ "items": [User] }`: los 2.000 usuarios, desde la lista del backend (D9). | — |
| `GET /users/{user_id}/reviews?page=&page_size=` | `Page<PublicReview>`: las reseñas del usuario, ordenadas por `date` descendente (las `null` al final). | 400, 404 |
| `GET /genres` | `{ "items": [{ "value": "Action", "label": "Acción" }, …] }`: el catálogo cerrado de 25 géneros, con la etiqueta en el idioma de la cookie `lang` (§1.1). `value` es el que se usa para filtrar. **Pendiente en el backend**: hoy devuelve `{ "items": ["Action", …] }`, y el frontend acepta las dos formas. | — |
| `GET /movies?q=&genre=&page=&page_size=` | `Page<MovieSummary>` | 400 |
| `GET /movies/{movie_id}` | `MovieDetail` | 400, 404 |
| `GET /movies/{movie_id}/reviews?page=&page_size=` | `Page<PublicReview>` | 400, 404 |
| `POST /movies/{movie_id}/reviews` | `202 { "message_id": "…" }` | 400, 404, 503 `not_ready`, 503 `dependency_unavailable` |
| `GET /users/{user_id}/recommendations?limit=` | `{ "strategy": "personalized" \| "popular_fallback", "items": [MovieSummary + "score"] }` | 400, 404, 503 `not_ready`, 503 `dependency_unavailable` |
| `GET /movies/{movie_id}/similar?limit=` | `{ "items": [MovieSummary + "score"] }` | 400, 404, 503 `not_ready`, 503 `dependency_unavailable` |
| `GET /audit/summary` | Igual que `auditor` `GET /v1/summary`. | 503 `dependency_unavailable` |
| `GET /audit/records?…` | Igual que `auditor` `GET /v1/records`. | 400, 503 |

- **`POST /movies/{movie_id}/reviews`** recibe `{ "user_id": "usr_0042", "rating": 4, "comment": "…" }`. El backend valida los campos, verifica que la película exista en `catalog-api`, completa `user_name` y `user_email` desde su lista y publica `review.submitted` ([04-mensajes.md](04-mensajes.md) §5.2). Responde `202` cuando el broker confirma.
- **Usuarios inexistentes** (regla de [03-convenciones.md](03-convenciones.md) §4.1): el backend valida el `user_id` contra su lista. En las rutas `/users/{user_id}/...`, un formato inválido es `400` y un usuario que no está en la lista es `404`. En el `POST` de reseñas el `user_id` viene en el cuerpo, así que un usuario que no está en la lista es `400`. Como el backend filtra antes, `catalog-api` y el `recommender` solo reciben usuarios válidos.
- **Habilitación según el estado** ([02-maquina-de-estados.md](02-maquina-de-estados.md) §7): votos desde `curation_finished` y recomendaciones en `indexed`. Antes de eso responde `503 not_ready` con `details.state`.
- **`/status`**: el frontend lo consulta **cada 3 segundos** hasta que `state` es `indexed`, y después cada 30 segundos. `features` sale solo del estado: `recommendations: true` no garantiza que el recomendador ya haya cargado su modelo (ver el punto siguiente).
- **Recomendaciones**: el backend pide los IDs al `recommender`, los completa con `catalog-api` (`GET /v1/movies?ids=…`) y devuelve la `strategy` que eligió el recomendador, para que el frontend pueda titular la sección (por ejemplo, "Populares" en vez de "Recomendadas para vos" con `popular_fallback`). Si el recomendador falla, ya sea porque no responde dentro del timeout o porque responde `503` (pasa mientras carga el modelo en un warm start, aunque el estado ya sea `indexed`), el backend responde `503 dependency_unavailable` con `Retry-After` y el frontend muestra la sección como "cargando". **No reenvía el `503 not_ready` del recomendador**: su `details.state` diría `indexed` y el frontend no podría distinguirlo de un bloqueo por estado.

### 1.1 Idioma (cookie `lang`)

Lo agregó el frontend el 2026-12-06 para la traducción de contenidos (RF-LLM-01). Detalle del lado del frontend: [frontend/cambios/01-idiomas-y-rediseno/spec.md](../../frontend/cambios/01-idiomas-y-rediseno/spec.md) §4 y §9.

**Pendiente en el backend:** hoy ignora la cookie, responde todo en inglés y no manda `Content-Language`. El frontend ya funciona así y muestra "Se muestra en inglés…" donde corresponde.

- **El idioma va en la cookie `lang`**, no en la query ni en el cuerpo.
  - La escribe el frontend cuando el usuario elige el idioma, y el navegador la manda sola en todos los pedidos a `/api`, incluidos los `POST`.
  - Sin la cookie, todo va en inglés, como está guardado.
  - Con `lang=es`, los textos traducibles van en español, si se pueden traducir.
  - Cualquier otro valor se trata como inglés, sin error: es una preferencia, no un parámetro del pedido.
- **Qué se traduce:**
  - `plot` y `fullplot` de `MovieDetail`;
  - `comment` de `PublicReview`, en las reseñas de la película y en las del usuario;
  - las etiquetas (`label`) de `GET /genres`. Son fijas: conviene tenerlas escritas, no generarlas con el LLM.
- **Qué no se traduce:**
  - identificadores;
  - títulos y nombres propios: `title`, `cast`, `directors`, `writers`, `user_name`;
  - valores de vocabulario cerrado: `genres` en las vistas de películas (siguen siendo valores, que el frontend muestra con la etiqueta de `GET /genres`), `type`, `rated`, `state`, `strategy`, `category`, `action`, `source`, `rating_source`;
  - los datos de auditoría (`before`, `after`, `justification`), que son evidencia;
  - `error.message`, que el frontend no muestra.
- **`Content-Language`:** las respuestas con texto traducible (ficha y reseñas) lo llevan con el idioma en que se mandó el contenido. Vale `es` si todos esos textos están en español, y `en` si alguno se devolvió en el original. Conviene sumar `Vary: Cookie`.
- **Una lectura nunca falla por la traducción.** Si el LLM no responde a tiempo, se devuelve el original con `Content-Language: en`. Durante el cold start, el `llm-adapter` está ocupado infiriendo notas.
- **Las traducciones se guardan** por documento, campo e idioma. Traducir con el modelo local en cada pedido tarda segundos, y el proxy del frontend corta a los 30 s.
- La traducción la hace el `llm-adapter`, con un endpoint nuevo (§5) que llama el backend.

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

Pedido: de 1 a `LLM_BATCH_SIZE` reseñas por llamada (por defecto 20; ver la configuración).

```json
{ "items": [ { "id": "6af3753e68313c9a2da138a5", "text": "A thoroughly engaging and well-crafted movie…" } ] }
```

Respuesta `200`: un resultado por cada `id`, en cualquier orden.

```json
{ "items": [
  { "id": "6af3753e68313c9a2da138a5", "rating": 5,
    "justification": "Elogia el guion y las actuaciones sin reparos.", "error": null },
  { "id": "…", "rating": null, "justification": null, "error": "invalid_output" }
] }
```

- **El adaptador valida la salida del modelo:** `rating` entero de 1 a 5 y `justification` no vacía. Le pide al modelo la justificación en español, pero no valida el idioma; si pasa de 300 caracteres, la recorta. Si el modelo devuelve algo inválido para una reseña, esa reseña vuelve con `error: "invalid_output"`. El adaptador no decide nada sobre los datos: es el sanitizador el que, al leer ese resultado, elimina la reseña ([06-reglas-de-curacion.md](06-reglas-de-curacion.md) §3).
- Si el proveedor no responde dentro de `LLM_TIMEOUT_S`, el pedido completo responde `503 dependency_unavailable`.

**Configuración:**

| Variable | Valores |
|---|---|
| `LLM_PROVIDER` | `openai_compatible` (por defecto): el modelo local servido por Ollama, con su API compatible con OpenAI. `fake`: determinista, sin LLM, para desarrollo y tests. |
| `LLM_BASE_URL`, `LLM_MODEL` | `http://ollama:11434/v1` y el modelo local. |
| `LLM_BATCH_SIZE` | Máximo de reseñas por pedido. Es la misma variable con la que el sanitizador arma sus lotes: se define una sola vez en el compose. |
| `LLM_ITEMS_PER_CALL`, `LLM_MAX_CONCURRENCY` | Internas del adaptador: reseñas por llamada al modelo y llamadas en curso a la vez entre todos los pedidos (igual a los slots de Ollama). El adaptador atiende pedidos concurrentes. |

**Solo hay un modelo local**, servido por el servicio `ollama` del compose: no hay proveedores remotos ni API keys, y ni el adaptador ni Ollama tienen salida a internet (03 §8). El detalle está en [llm-adapter/spec.md](../../llm-adapter/spec.md).

Si más adelante implementan las funciones opcionales con LLM (traducción o chat, RF-LLM), se agregan como nuevos endpoints de este servicio.
