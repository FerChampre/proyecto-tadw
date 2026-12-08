# Tasks

## 1. Búsqueda temática TF-IDF en `recommender` (`GET /v1/search`)

- [x] 1.1 Implementar `SearchIndex` en `recommender/app/engine/content_model.py` y su integración en `recommender/app/engine/hybrid.py` (matriz CSR L2-normalizada en `float32`, vocabulario, `idf`, `movie_years`, `movie_genres`, filtros por `genre` y `[year_from, year_to]` y ranking combinado TF-IDF + `wr_norm`), y verificar relevancia, filtros y latencia `< 50 ms` con `pytest recommender/tests/test_engine.py`.
- [x] 1.2 Actualizar `recommender/app/engine/storage.py` a `ARTIFACT_SCHEMA_VERSION = 2` persistiendo el índice de búsqueda en `model_arrays.npz` (`allow_pickle=False`) y `model_meta.json`, de modo que artefactos `schema_version: 1` previos disparen regeneración automática en *Warm Start*; verificar save/load y compatibilidad v1→v2 con `pytest recommender/tests/test_engine.py`.
- [x] 1.3 Agregar esquemas y el endpoint `GET /v1/search?q=&genre=&year_from=&year_to=&limit=` en `recommender/app/api/{schemas.py,routes.py}` (validación de `q`, `genre` cerrado, rango `year_from <= year_to`, `limit` `1..50` y `503 not_ready` si el modelo no está cargado), y verificar con `pytest recommender/tests/test_api.py`.

## 2. Soporte de chat con Gemini primario y respaldo Ollama en `llm-adapter` (`POST /v1/chat`)

- [x] 2.1 Extraer `remoteGate` de `llm-adapter/internal/inference/remote.go` a `llm-adapter/internal/remotegate` compartiendo límites (`500 RPD`, `15 RPM`) y pausas ante `429`/errores entre inferencia y chat, verificando que todos los tests existentes de `llm-adapter` sigan pasando con `go test -race ./...`.
- [x] 2.2 Definir la interfaz `ChatProvider` y tipos en `llm-adapter/internal/provider` e implementarlos en `gemini.go` (`generateContent`, mapeo `assistant`→`model`, `systemInstruction`, `responseJsonSchema` opcional), `openai.go` (Ollama compatible OpenAI con `response_format` opcional) y `fake.go` (respuestas deterministas con o sin `json_schema`); verificar con `go test -race ./internal/provider/...`.
- [x] 2.3 Implementar `llm-adapter/internal/chat` (`Service` con Gemini primario vía `remotegate` compartido y fallback automático a Ollama bajo el semáforo global de concurrencia) y exponer `POST /v1/chat` en `llm-adapter/internal/httpapi` + `cmd/llm-adapter/main.go`; verificar validación `400`, fallback ante `429`/error, `503` y modo `fake` con `go test -race ./...` en `llm-adapter`.

## 3. Estructura base y clientes HTTP de `chatbot/`

- [x] 3.1 Inicializar `chatbot/go.mod` (Go 1.24, librería estándar pura sin dependencias externas) y la estructura `cmd/chatbot` e `internal/{config,logging,clients,chat,httpapi}`, verificando `go list ./...` sin errores.
- [x] 3.2 Implementar `chatbot/internal/config` (`PORT`, `CATALOG_API_URL`, `CATALOG_API_TIMEOUT_S`, `RECOMMENDER_URL`, `RECOMMENDER_TIMEOUT_S`, `LLM_ADAPTER_URL`, `LLM_ADAPTER_TIMEOUT_S`, `RETRY_MAX_BACKOFF_S` con defaults compatibles con Compose) y `chatbot/internal/logging` (JSON a `stdout` con `service: "chatbot"`), verificando con `go test -race ./internal/config/... ./internal/logging/...`.
- [x] 3.3 Implementar `chatbot/internal/clients` con interfaces y clientes HTTP tipados para `catalog-api` (`ListMovies`, `GetMovie`, `GetMoviesByIDs`), `recommender` (`Search`, `GetUserRecommendations`, `GetSimilarMovies`) y `llm-adapter` (`Chat`), verificando timeouts y mapeo de errores con `httptest.Server` en `go test -race ./internal/clients/...`.

## 4. Pipeline RAG anti-alucinación, API HTTP y Dockerfile de `chatbot/`

- [x] 4.1 Implementar `chatbot/internal/chat` con el pipeline de 2 pasos: extracción de intención (`intent`, `titles`, `search_query_en`, `genre`, `year_from`, `year_to`, `use_user_recs`) con sub-timeout corto y fallback heurístico determinista; desvío `off_topic` sin recuperación; recuperación concurrente y compacta (máximo 8 películas, sinopsis truncadas para proteger los 2.048 tokens de Ollama); generación en `lang` (`es`/`en`) con ventana de últimos 6 turnos; y filtrado determinista de `movie_ids` contra los IDs recuperados (plus fallback por mención de título si un modelo chico devuelve texto plano), verificando todos los caminos con `go test -race ./internal/chat/...`.
- [x] 4.2 Implementar `chatbot/internal/httpapi` (`GET /health`, `POST /v1/chat`, validación estricta de `message`/`history`/`lang`, sobre estándar de errores JSON con `404`/`405`/`503` + `Retry-After`) y `chatbot/cmd/chatbot/main.go` (`-healthcheck` y apagado ordenado ante `SIGINT`/`SIGTERM`), verificando con `go test -race ./...` en `chatbot`.
- [x] 4.3 Crear `chatbot/Dockerfile` (multi-stage `golang:1.24-alpine` → `alpine:3.21` con `ca-certificates` y `HEALTHCHECK` vía `-healthcheck`) y `chatbot/.dockerignore`, y verificar `docker build ./chatbot` junto con `GET /health` en contenedor aislado.

## 5. Integración en `backend`, `docker-compose.yml` y verificación integral

- [x] 5.1 Extender `backend` agregando `CHATBOT_URL` y `CHATBOT_TIMEOUT_S` (default `25`) en `internal/config`, `CanChat()` (`state == Indexed`) en `internal/state`, `ChatbotClient` en `internal/clients/chatbot.go`, el handler `POST /api/chat` (gate `indexed` → `503 not_ready` antes, validación estricta de `message`/`history`/`user_id` contra `users.Store`, cookie `lang` + `Vary: Cookie` + `Content-Language`, manteniendo intacto `GET /api/status`) en `internal/httpapi` y wiring en `cmd/backend/main.go`; verificar con `go test -race -v ./...` en `backend`.
- [x] 5.2 Actualizar `docker-compose.yml` agregando el servicio `chatbot` exclusivamente en `app_net` (sin acceso a `mongo`/`data_net` ni `egress_net`) y las variables `CHATBOT_URL` y `CHATBOT_TIMEOUT_S` en `backend`; verificar sintaxis y configuración resultante con `docker compose config`.
- [x] 5.3 Ejecutar las suites completas de `recommender` (`pytest`), `llm-adapter` (`go test -race ./...`), `chatbot` (`go test -race ./...`) y `backend` (`go test -race ./...`), y comprobar que `frontend/` no sufrió modificaciones.

## 6. Hardening conversacional en `chatbot` y panel lateral en `frontend` (Opción A)

- [x] 6.1 Refinar `chatbot/internal/chat/{heuristic.go,prompts.go,service.go}` agregando `openingNonTitleWords`, `IsFilteredTopicQuery` (consultas de director/actor/tema hacia `recommender`), validación cruzada del Paso 1 cuando responde `provider: "local"`, instrucciones conversacionales (sin inglés crudo bajo `lang=es`) y `ensureConversationalReply` + `genreLabelsES` como salvaguarda frente a títulos sueltos o desalineados; verificar con `go test -race -v ./...` en `chatbot`.
- [x] 6.2 Implementar la Opción A en `frontend/` (`api/{types,endpoints,endpoints.test}.ts`, `test/mockBackend.ts`, `components/{icons.tsx,headerContext.tsx,Header.*,Layout.tsx,ChatDrawer.*}`), verificando `tsc -b`, `oxlint --deny-warnings`, `vitest run` y `vite build`.
- [x] 6.3 Reconstruir `frontend` y `chatbot` en Docker Compose (`healthy`), verificar funcionamiento en vivo en `http://localhost:8080` y confirmar con `POST /api/chat` en español para consultas por director (`Christopher Nolan`) con tarjetas reales y respuesta conversacional.

## 7. Blindaje anti-alucinación, `Gemini.Chat` y recuperación general

- [x] 7.1 Corregir `llm-adapter`: piso `minGeminiChatTokens = 1024` y `SystemInstruction *geminiContent` con `omitempty` en `provider/gemini.go`, y mapeo de `provider.ErrUnreadable` en `/v1/chat` a `503 dependency_unavailable` en `internal/httpapi/router.go`; verificar con `go test -race ./...` en `llm-adapter`.
- [x] 7.2 Rediseñar `chatbot/internal/chat/{prompts.go,heuristic.go,service.go}`: campo `people`, `defaultStep1Timeout = 10 s`, escalera de recuperación con relajación manteniendo `genre`/`year_from`/`year_to`, conversión automática de keywords EN ante `0` hits sin filtros (`translateSearchKeywordsEN`), contexto compacto `[1]..[5]` con `movie_indices` (`<= 100` runas en plot), guards para `local`/`off_topic`/`compare`/`similar`, alineación a 25 géneros sin `Reality-TV`, logs `RFC3339`, eliminación de `metaRating` y verificador `verifyAndGroundReply` + compositores por intención; ampliar `service_test.go` (16 suites) y verificar con `go test -race ./...`.
- [x] 7.3 Reconstruir `llm-adapter` y `chatbot` y validar en vivo tanto con Gemini primario (`piratas`, `peliculas o series de piratas`, `algo parecido a The Matrix`) como en modo solo Ollama `qwen2.5:0.5b` (`ninjas`, `medieval movies`, `ciencia ficción de los 90`, `piratas`).
