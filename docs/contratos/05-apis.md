# 05 — APIs HTTP

Endpoints de cada servicio. Formatos de JSON, paginación (`Page<T>`) y errores según [03-convenciones.md](03-convenciones.md). Vistas (`MovieSummary`, `MovieDetail`, `PublicReview`, `User`) según [01-modelo-canonico.md](01-modelo-canonico.md) §4.

```text
navegador ──▶ frontend ──/api/*──▶ backend ──▶ catalog-api
                                      ├──────▶ recommender
                                      └──────▶ auditor
sanitizer ──▶ llm-adapter ──▶ LLM (proveedor configurable)
recommender ──▶ catalog-api (exportación)
```

---

## 1. `backend` — API pública (`/api/v1`)

La consume el frontend a través de su proxy. El backend es el único punto de entrada.

| Método y ruta | Respuesta | Errores |
|---|---|---|
| `GET /status` | `{ "state": "curation_finished", "features": { "vote": true, "recommendations": false } }` | — |
| `GET /users` | `{ "items": [User] }`: los 2.000 usuarios, desde la lista del backend (D9). | — |
| `GET /genres` | `{ "items": ["Action", …] }`: el catálogo cerrado de 25 géneros. | — |
| `GET /movies?q=&genre=&page=&page_size=` | `Page<MovieSummary>` | 400 |
| `GET /movies/{movie_id}` | `MovieDetail` | 400, 404 |
| `GET /movies/{movie_id}/reviews?page=&page_size=` | `Page<PublicReview>` | 400, 404 |
| `POST /movies/{movie_id}/reviews` | `202 { "message_id": "…" }` | 400, 404, 503 `not_ready`, 503 `dependency_unavailable` |
| `GET /users/{user_id}/recommendations?limit=` | `{ "strategy": "personalized", "items": [MovieSummary + "score"] }` | 400, 404, 503 |
| `GET /movies/{movie_id}/similar?limit=` | `{ "items": [MovieSummary + "score"] }` | 400, 404, 503 |
| `GET /audit/summary` | Igual que `auditor` `GET /v1/summary`. | 503 `dependency_unavailable` |
| `GET /audit/records?…` | Igual que `auditor` `GET /v1/records`. | 400, 503 |

- **`POST /movies/{movie_id}/reviews`** recibe `{ "user_id": "usr_0042", "rating": 4, "comment": "…" }`. El backend valida los campos, verifica que la película exista en `catalog-api`, completa `user_name` y `user_email` desde su lista y publica `review.submitted` ([04-mensajes.md](04-mensajes.md) §5.2). Responde `202` cuando el broker confirma.
- **Habilitación según el estado** ([02-maquina-de-estados.md](02-maquina-de-estados.md) §7): votos desde `curation_finished` y recomendaciones en `indexed`. Antes de eso responde `503 not_ready` con `details.state`.
- **`/status`**: el frontend lo consulta **cada 3 segundos** hasta que `state` es `indexed`, y después cada 30 segundos.
- **Recomendaciones**: el backend pide los IDs al `recommender` y los completa con `catalog-api` (`GET /v1/movies?ids=…`). Si el recomendador no responde (por ejemplo, mientras carga el modelo), responde `503 dependency_unavailable` y el frontend muestra la sección como "cargando".

---

## 2. `catalog-api` (`/v1`, interno)

Responde siempre, incluso durante la curación, con lectura tolerante: los valores que no puede interpretar salen como `null` ([01-modelo-canonico.md](01-modelo-canonico.md) §5).

| Método y ruta | Respuesta |
|---|---|
| `GET /v1/movies?q=&genre=&page=&page_size=` | `Page<MovieSummary>`. `q` busca en el título (subcadena, sin distinguir mayúsculas). `genre` es un valor del catálogo cerrado. |
| `GET /v1/movies?ids=id1,id2,…` | `{ "items": [MovieSummary] }`: hasta 100 IDs, en el orden pedido; los que no existen se omiten. Si viene `ids`, se ignoran los demás parámetros. |
| `GET /v1/movies/{movie_id}` | `MovieDetail` o 404. |
| `GET /v1/movies/{movie_id}/reviews?page=&page_size=` | `Page<PublicReview>`, ordenadas por `date` descendente (las `null` al final). |
| `GET /v1/users/{user_id}/reviews?page=&page_size=` | `Page<PublicReview>` (RF-CAT-02). |
| `GET /v1/export/ratings` | Exportación para el recomendador (§2.1). |
| `GET /v1/export/movies` | Exportación para el recomendador (§2.1). |

### 2.1 Exportación para el recomendador

Formato **NDJSON** (`application/x-ndjson`): un objeto JSON por línea, enviado en *streaming*. Solo está disponible en `curation_finished` o `indexed`; antes responde `503 not_ready`.

| Endpoint | Campos de cada línea |
|---|---|
| `/v1/export/ratings` | `user_id`, `movie_id`, `rating`, `date` |
| `/v1/export/movies` | `id`, `title`, `year`, `genres`, `directors`, `cast`, `writers`, `countries`, `languages`, `plot`, `imdb_rating`, `imdb_votes`, `type` |

Si el recomendador necesita más campos, se agregan en una nueva versión (`/v2/export/...`) sin romper la actual.

---

## 3. `recommender` (`/v1`, interno)

| Método y ruta | Respuesta |
|---|---|
| `GET /v1/users/{user_id}/recommendations?limit=` | `{ "strategy": "personalized" \| "popular_fallback", "items": [{ "movie_id": "…", "score": 0.87 }] }`. `limit` va de 1 a 50 (por defecto 10). Excluye las películas que el usuario ya calificó. Si el usuario no tiene historial suficiente, usa la estrategia de respaldo (RF-REC-04). |
| `GET /v1/movies/{movie_id}/similar?limit=` | `{ "items": [{ "movie_id": "…", "score": 0.91 }] }`, o 404 si la película no está en el modelo. |

- **Objetivo de latencia: menos de 100 ms**, medidos en el recomendador. Se responde desde estructuras en memoria; nunca se entrena durante un pedido.
- Mientras el modelo no está cargado, responde `503 not_ready`.

---

## 4. `auditor` (`/v1`, interno)

| Método y ruta | Respuesta |
|---|---|
| `GET /v1/summary` | `{ "total_records": 4210, "by_category": [{ "category": "invalid_year", "action": "normalized", "source": "rule", "count": 434 }], "last_record_at": "…" }` |
| `GET /v1/records?category=&collection=&action=&source=&document_id=&page=&page_size=` | `Page<AuditRecord>`, ordenado por `occurred_at`. `AuditRecord` según [01-modelo-canonico.md](01-modelo-canonico.md) §3.4, con `_id` expuesto como `record_id`. |

Responde en todos los estados. Durante la curación muestra lo procesado hasta el momento.

---

## 5. `llm-adapter` (`/v1`, interno)

**Es el único componente que conoce el LLM.** El sanitizador le pide una tarea y no sabe qué modelo ni qué proveedor hay detrás. Cambiar de LLM es cambiar variables de entorno de este servicio.

| Método y ruta | Descripción |
|---|---|
| `POST /v1/rating-inference` | Infiere la calificación de reseñas a partir del texto. |

Pedido: de 1 a 20 reseñas por llamada.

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

- **El adaptador valida la salida del modelo:** `rating` entero de 1 a 5 y `justification` en español, de hasta 300 caracteres. Si el modelo devuelve algo inválido para una reseña, esa reseña vuelve con `error: "invalid_output"` y el sanitizador decide si la reintenta.
- Si el proveedor no responde dentro de `LLM_TIMEOUT_S`, el pedido completo responde `503 dependency_unavailable`.

**Configuración:**

| Variable | Valores |
|---|---|
| `LLM_PROVIDER` | `fake`: determinista, sin LLM, para desarrollo y tests. `openai_compatible`: cualquier proveedor con API compatible con OpenAI. |
| `LLM_BASE_URL`, `LLM_MODEL` | Por ejemplo, `http://ollama:11434/v1` y un modelo local, o la URL y el modelo de una API externa. |
| `LLM_API_KEY` | Solo si el proveedor la exige. |

`openai_compatible` cubre **las dos opciones que están evaluando**: Ollama expone una API compatible con OpenAI, igual que la mayoría de las APIs externas. Cuando decidan el LLM, se configura sin tocar el código del sanitizador ni el del adaptador.

Si más adelante implementan las funciones opcionales con LLM (traducción o chat, RF-LLM), se agregan como nuevos endpoints de este servicio.
