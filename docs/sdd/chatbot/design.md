# Design

## Context

`DCIC-Flix26` ya cuenta con todos los servicios obligatorios más `translator` (`RF-LLM-01`), `frontend` (React/Vite detrás de Nginx con `proxy_read_timeout 30s` en `/api/*`) y soporte de modelo remoto Gemini + respaldo Ollama en `llm-adapter`. Restan implementar las piezas de backend para el asistente cinéfilo conversacional (`RF-LLM-02`, ver `proposal.md` y `specs/chatbot/spec.md`).

Restricciones técnicas del entorno:
- `frontend/nginx/default.conf.template` aplica `proxy_read_timeout 30s`, por lo que `backend` debe usar `CHATBOT_TIMEOUT_S=25` y el flujo interno de `chatbot` debe completar dentro de ese presupuesto incluso en el fallback local con Ollama (`OLLAMA_CONTEXT_LENGTH=2048`).
- `llm-adapter` ya tiene `provider/gemini.go` y `remoteGate` (`500 RPD` en `America/Los_Angeles`, `15 RPM` y pausas automáticas ante `429`), pero hoy `remoteGate` vive dentro del paquete `internal/inference`.
- `recommender/app/engine/content_model.py` ya construye matrices TF-IDF por película, pero solo conserva el grafo Top-K precomputado (`similar_indices`, `similar_scores`) y no persiste ni expone el vectorizador para consultas libres.

## Goals / Non-Goals

**Goals:**
- Desacoplar la lógica RAG cinéfila en un microservicio dedicado `chatbot/` en Go 1.24 (simétrico a `translator/`), manteniendo a `backend` como Gateway/BFF liviano.
- Reutilizar el motor TF-IDF de `recommender` para búsqueda temática/por sinopsis y década en `< 50 ms` desde RAM sin introducir bases vectoriales externas.
- Reutilizar `llm-adapter` con Gemini primario + `remoteGate` compartido y respaldo automático a Ollama para `POST /v1/chat`.
- Garantizar determinísticamente que el asistente nunca devuelva películas inexistentes o inventadas y que el estado `indexed` controle su habilitación.
- Integrar el asistente de forma discreta y no invasiva en `frontend/` (botón en `Header` + panel lateral derecho persistente).

**Non-Goals:**
- No introduce servidores MCP, LangChain ni bases vectoriales externas (Chroma/Qdrant/etc.).
- No persiste historial de conversaciones en MongoDB ni Redis (el chat es *stateless*; el cliente envía la ventana de historial en cada petición).
- No agrega una segunda API key separada de Gemini (comparte `LLM_REMOTE_API_KEY` / `SANITIZER_GEMINI_API_KEY`, dado que en `indexed` el sanitizador ya finalizó).

## Decisions

### 1. Microservicio `chatbot/` en Go 1.24 con librería estándar pura
- **Decisión:** Implementar `chatbot/` en Go 1.24 usando únicamente librería estándar (`net/http`, `log/slog`, `encoding/json`, `sync`), organizado en `cmd/chatbot` e `internal/{config,logging,clients,chat,httpapi}`, con imagen multi-stage (`golang:1.24-alpine` → `alpine:3.21` con `ca-certificates`) y `-healthcheck`.
- **Justificación:** Mantiene consistencia total con los otros 5 servicios HTTP en Go (`catalog-api`, `auditor`, `llm-adapter`, `backend`, `translator`), evita dependencias superfluas, minimiza el overhead de red y habilita recuperación concurrente con goroutines hacia `catalog-api` y `recommender`.
- **Alternativas descartadas:** Alojar la lógica RAG dentro de `backend` (sobrecarga al BFF con prompts y pipeline multi-paso) o implementar `chatbot` en Python (rompe simetría con `translator` sin aportar librerías de ML, ya que el TF-IDF permanece en `recommender`).

### 2. Extracción de `internal/remotegate` y endpoint `POST /v1/chat` en `llm-adapter`
- **Decisión:**
  - Extraer `remoteGate` de `llm-adapter/internal/inference/remote.go` a `llm-adapter/internal/remotegate` para que tanto `inference.Service` (`/v1/rating-inference`) como `chat.Service` (`/v1/chat`) compartan exactamente el mismo contador diario, control de RPM y estado de pausas.
  - Agregar `ChatProvider` (`Chat(ctx, ChatRequest) (string, error)`) en `provider.Gemini`, `provider.OpenAI` (Ollama) y `provider.Fake`. En `Gemini`, mapear `role: "assistant"` → `"model"`, omitir `systemInstruction` cuando `System` está vacío (`*geminiContent` con `omitempty` para evitar HTTP `400` → `ErrConfig`), aplicar piso `minGeminiChatTokens = 1024` para preservar presupuesto de *thinking tokens* + salida JSON sin `MAX_TOKENS`, y si viene `json_schema`, usar `responseMimeType: "application/json"` + `responseJsonSchema`. En `OpenAI` (Ollama), cuando hay `json_schema`, enviar `response_format` tipo `json_schema` (igual que en `Infer`) y respetar el `max_tokens` acotado para CPU. En `httpapi`, mapear tanto `ErrUnavailable` como `ErrUnreadable` en `/v1/chat` a `503 dependency_unavailable` (en lugar de `500`).
  - `chat.Service` intenta primero `remote` (si `RemoteEnabled()` y `gate.Acquire` lo permite); ante fallo o pausa cae automáticamente a `local` adquiriendo el semáforo global compartido con inferencia y traducción.
- **Justificación:** Evita duplicar la lógica de cuotas de Google y garantiza que un `429` o falta de clave nunca rompa el chat ni en desarrollo local ni en evaluación de la cátedra.
- **Alternativas descartadas:** Llamar a Gemini directo desde `chatbot` (violaría el principio de `llm-adapter` como único punto de contacto con los LLMs y obligaría a abrir `egress_net` para otro servicio).

### 3. Índice de búsqueda TF-IDF en memoria y persistencia v2 sin `pickle` en `recommender`
- **Decisión:**
  - En `recommender/app/engine/content_model.py`, construir un `SearchIndex` durante el entrenamiento usando `TfidfVectorizer` unificado sobre el texto en inglés (`title`, `plot`, `genres`, `directors`, `cast`) con `stop_words="english"` y `sublinear_tf=True`, almacenando la matriz L2-normalizada CSR `(N, V)` en `float32`, el vocabulario (`dict[str, int]`), el vector `idf` (`float32`), `movie_years` (`int32`, `-1` si `null`) y `movie_genres` (lista de géneros por película).
  - En `storage.py`, subir `ARTIFACT_SCHEMA_VERSION` de `1` a `2`, guardando la matriz CSR en `model_arrays.npz` (`search_data`, `search_indices`, `search_indptr`, `search_idf`, `movie_years`) y `search_vocab` + `movie_genres` en `model_meta.json`, manteniendo `allow_pickle=False`. Un volumen v1 existente hace que `has_valid_model` devuelva `False`, disparando una regeneración limpia y automática solo en `recommender` (~10–15 s) sin tocar Mongo ni `sanitizer`.
  - `GET /v1/search` aplica la máscara booleana de `genre` y `[year_from, year_to]`, calcula similitud coseno (`query_vec @ matrix.T`) y combina score TF-IDF con calidad (`0.85 * sim + 0.15 * wr_norm * gate`).
- **Justificación:** Reutiliza `scikit-learn`/`scipy` ya presentes en `recommender`, responde en `< 15 ms` sin `pickle` ni dependencias nuevas y permite buscar por temática, trama y década (*"ciencia ficción de los 90 con un giro inesperado"*).
- **Alternativas descartadas:** Consultar Mongo con regex/text index desde `catalog-api` (no rankea por similitud semántica de sinopsis ni combina con calidad IMDb).

### 4. Pipeline RAG anti-alucinación de `chatbot` adaptado a Gemini y Ollama `0.5b`
- **Decisión:**
  1. **Paso 1 — Extracción de intención (`defaultStep1Timeout = 10 s`, historial de hasta `2` turnos y guards deterministas):** llama a `llm-adapter POST /v1/chat` (`MaxTokens: 80`) con prompt abstracto (sin ejemplos de nombres concretos que un modelo chico pueda copiar) pidiendo JSON estricto `{intent, people, titles, genre, year_from, year_to, search_query_en, use_user_recs}` sobre los **25 géneros canónicos** de `catalog-api` (sin `Reality-TV`), separando explícitamente personas (`people`: actores/directores) de títulos exactos (`titles`). Si falla, vence el timeout o devuelve JSON inválido, entra `ExtractHeuristic` (con `openingNonTitleWords`, detección de personas en mayúsculas/minúsculas y apellidos CamelCase, géneros con límites de palabra vía `containsWholePhrase`, y sustantivos estructurales como `serie`/`series` en `queryStopwords`). Además, se fuerzan guards deterministas para `off_topic`, `compare` y `similar`, y bajo `provider: "local"` (`qwen2.5:0.5b`) se descartan `genre`, `year_from`/`year_to`, `people` y `titles` que no figuren en el mensaje o últimos 2 turnos del usuario.
  2. **Paso 2 — Escalera progresiva de recuperación concurrente y filtrado post-recuperación:**
     - Si `intent == "off_topic"`, salta la recuperación y responde con redirección cinéfila y `movies: []`.
     - En paralelo: busca títulos explícitos en `catalog-api /v1/movies?q=...&page_size=8` (priorizando coincidencia exacta/prefijo), temáticas/personas/géneros/décadas en `recommender /v1/search` (`limit=12`), recomendaciones personalizadas en `recommender /v1/users/{user_id}/recommendations` y similares en `recommender /v1/movies/{id}/similar`.
     - Escalera ante pocos o nulos resultados en `recommender`: (a) si `people` + tema da `< 3` hits, relaja a solo `people` conservando filtros; (b) si `q` temático + filtros (`genre`/`year_from`/`year_to`) da `0` hits, relaja a `q=""` conservando los filtros estructurados; (c) si títulos en `Plan.Titles` no aparecen en `catalog-api`, reintenta en `recommender /v1/search`; (d) para pedidos abiertos anónimos (`recommend` sin filtros), usa `__popular__`; y (e) si una búsqueda temática sin filtros da `0` hits (p. ej. término español sin traducir), ejecuta `translateSearchKeywordsEN` (`32` tokens / `4 s`) y reintenta `/v1/search`.
     - Hidrata hasta `12` candidatos en `catalog-api`, aplica filtrado post-recuperación por persona real (`Directors`/`Cast`) y rango `[year_from, year_to]`, y recorta el contexto final a **máximo 5 películas** numeradas `[1]..[5]` con sinopsis truncada a `<= 100` runas (bien por debajo de `4.000` runas de `llm-adapter` y de los `2.048` tokens de Ollama).
  3. **Paso 3 — Generación indexada, verificador anti-alucinación (`verifyAndGroundReply`) y compositores por intención:** llama a `llm-adapter POST /v1/chat` (`MaxTokens: 170`) con ventana acotada de hasta **6 mensajes** del historial e idioma `lang` (`es`/`en`), pidiendo `movie_indices` (`[1..5]`) primero y `reply` después (evitando que modelos pequeños corrompan ObjectIDs de 24 hex). `verifyAndGroundReply` garantiza paridad 1-a-1 entre texto y tarjetas y **rechaza** cualquier salida con: `alignedIDs == 0` existiendo contexto, menos de 8 palabras o JSON filtrado, frases truncadas sin cierre (`isTruncatedReply`), años `(YYYY)` ausentes del contexto, títulos no recuperados, negaciones falsas (*"no encontré..."*), fugas al inglés bajo `lang == "es"`, géneros incompatibles con las fichas (`hasHallucinatedGenre`) o comparaciones incompletas. Ante rechazo, reconstruye la respuesta con compositores deterministas por intención (`compare` con intersección real de directores/géneros/reparto, `similar`, `details`, `people` o criterios) y `genreLabelsES` sin filtrar sinopsis crudas en inglés. Los logs emiten `ts` en formato `RFC3339`.
- **Justificación:** Evita alucinaciones de catálogo por construcción (filtro determinista sobre IDs reales recuperados en esa llamada), evita falsos positivos por subcadenas de nombres en `catalog-api` y garantiza tono conversacional incluso bajo fallback de `qwen2.5:0.5b`.

### 5. Integración en `backend` sin romper contratos existentes
- **Decisión:** Agregar `POST /api/chat` en `backend/internal/httpapi` protegido por `stateTracker.CanChat()` (`state == Indexed`), validando `user_id` opcional contra `users.Store`, leyendo cookie `lang` (emitiendo `Vary: Cookie` y `Content-Language`) y delegando en `chatbot` con `CHATBOT_TIMEOUT_S=25`. Mantener `GET /api/status` con las claves `{vote, recommendations}` intactas.
- **Justificación:** Protege la suite de tests de esquema del `frontend` (`frontend/tests/system/support/schemas.ts`) y garantiza que Nginx nunca corte por timeout (`25s < 30s`).

### 6. Integración visual en `frontend` mediante panel lateral desde `Header` (Opción A)
- **Decisión:** Agregar un botón **Asistente** / **Assistant** en `Header.tsx` (junto al buscador, estilizado con los tokens `proyector` / `proyector-suave` ya definidos en `index.css` para funcionalidades de IA) que abre un panel lateral deslizable (`ChatDrawer.tsx`, `role="dialog"`) montado persistentemente dentro de `Layout.tsx`. Reutiliza `Poster`, `StarIcon`, `useFormat`, `useActiveUser`, `useSystemStatus` (`features.recommendations`), `useGetLang` y `defineMessages`.
- **Justificación:** A diferencia de una ruta `/chat` dedicada, no saca al usuario del catálogo y conserva el hilo abierto cuando hace clic en una película recomendada hacia `/movies/:id`; a diferencia de una burbuja flotante abajo a la derecha, no choca con `ToastViewport` ni tapa pósters cuando está cerrado.
- **Alternativas descartadas:** Página `/chat` dedicada (rompe el flujo de navegación) y botón flotante inferior derecho (colisiona con `ToastViewport`).

## Risks / Trade-offs

- **[Latencia del flujo en 2 pasos cuando corre en fallback Ollama CPU]** → Mitigado acotando `max_tokens` (80 en Paso 1, 170 en Paso 3 sobre `openai.go`, manteniendo piso `minGeminiChatTokens = 1024` en `gemini.go`), acotando el contexto a 6 turnos + 5 películas (`[1]..[5]`, plots de `<= 100` runas) y sub-timeout de `10 s` en Paso 1 para no chocar con los `4 s` de separación por RPM de Gemini, manteniéndose dentro de los `25 s` de `backend`.
- **[Regeneración única del modelo en `recommender` al actualizar `schema_version` 1 → 2]** → Un volumen previo se re-entrena una sola vez en ~10–15 s sin perder datos ni disparar el `sanitizer`.
- **[Consistencia eventual si `recommender` devuelve un ID eliminado o ausente en `catalog-api`]** → `chatbot` hidrata y construye `retrievedByID` únicamente con las películas confirmadas por `catalog-api`.
- **[Entorno host sin Go ni Python nativo instalados]** → Todas las compilaciones y pruebas se ejecutan de forma reproducible en contenedores `golang:1.24` y `python:3.12-slim` (o imagen construida de `recommender`).
