# Proposal

## Why

`DCIC-Flix26` contempla el asistente cinéfilo conversacional (`RF-LLM-02`) como valor agregado clave junto a la traducción dinámica (`RF-LLM-01`, ya implementada con `translator`). Incorporarlo como un microservicio dedicado `chatbot` (simétrico a `translator`), reutilizando el motor TF-IDF en memoria de `recommender` y el esquema Gemini primario + Ollama respaldo ya presente en `llm-adapter`, permite responder consultas en lenguaje natural fundamentadas estrictamente en el catálogo real sin alucinaciones ni sobrecargar al gateway `backend`.

## What Changes

- Se crea el microservicio **`chatbot/`** en **Go 1.24** (librería estándar pura sin dependencias externas, imagen multi-stage Alpine en `:8000` con `GET /health` y `-healthcheck`, ubicado exclusivamente en `app_net`), exponiendo `POST /v1/chat` con pipeline RAG de 2 pasos (extracción de intención y filtros → recuperación concurrente en `catalog-api` y `recommender` → respuesta conversacional fundamentada con validación determinista de `movie_ids` anti-alucinación, soporte de idioma `es`/`en`, enrutamiento limpio de consultas por director/actor/tema hacia `recommender` y salvaguarda conversacional coherente cuando responde el respaldo local pequeño).
- Se extiende **`recommender/`** (Python) para persistir el índice de búsqueda TF-IDF (sin `pickle`, subiendo `ARTIFACT_SCHEMA_VERSION` de `1` a `2` con regeneración automática en *Warm Start* sin tocar Mongo ni `sanitizer`) y exponer `GET /v1/search?q=&genre=&year_from=&year_to=&limit=` en `< 15 ms` desde RAM.
- Se extiende **`llm-adapter/`** (Go 1.24) extrayendo `remoteGate` a un paquete interno compartido (`internal/remotegate`) y agregando `POST /v1/chat`, que reutiliza Gemini (`LLM_REMOTE_API_KEY` + `remoteGate` compartido) como proveedor primario y Ollama local (compartiendo el semáforo global `concurrency.Semaphore`) como respaldo automático, además de soporte determinista para `LLM_PROVIDER=fake` en desarrollo y tests.
- Se extiende **`backend/`** (Go 1.24) agregando `POST /api/chat` (habilitado únicamente en estado `indexed`, devolviendo `503 not_ready` antes; validando `message`, `history` y `user_id` opcional; leyendo la cookie `lang` y emitiendo `Vary: Cookie` / `Content-Language`; delegando en `chatbot` con `CHATBOT_TIMEOUT_S=25` por debajo del timeout `30 s` del proxy Nginx). Se conserva intacta la estructura de `GET /api/status` (`vote`, `recommendations`) para mantener compatibilidad con los tests existentes del frontend.
- Se integra la interfaz conversacional en **`frontend/`** bajo la **Opción A**: botón discreto **Asistente** / **Assistant** en el `Header` (usando tokens `proyector` de IA) y panel lateral derecho deslizable (`ChatDrawer`) persistente en `Layout` (conserva el hilo al navegar a fichas `/movies/:id`, muestra tarjetas compactas clickeables, sugerencias iniciales, estado pre-`indexed` y errores traducidos con reintento).
- Se actualiza **`docker-compose.yml`** agregando el servicio `chatbot` en `app_net` y las variables `CHATBOT_URL` y `CHATBOT_TIMEOUT_S` en `backend`.

## Capabilities

### New Capabilities
- `chatbot`: Asistente cinéfilo conversacional fundamentado en el catálogo real de DCIC-Flix26 mediante RAG sobre `catalog-api`, búsqueda temática TF-IDF en `recommender` y generación en `llm-adapter` (Gemini primario + respaldo Ollama), expuesto públicamente a través de `backend` en `POST /api/chat`.

### Modified Capabilities

## Impact

- **Código nuevo (microservicio dedicado):** directorio `chatbot/` (`cmd/chatbot`, `internal/{config,logging,clients,chat,httpapi}`, `go.mod`, `Dockerfile`, `.dockerignore` y suite de tests unitarios).
- **Extensiones acotadas en servicios existentes:**
  - `recommender/`: `app/engine/{content_model.py,hybrid.py,storage.py}`, `app/api/{routes.py,schemas.py}` y tests unitarios.
  - `llm-adapter/`: `internal/remotegate`, `internal/provider/{provider.go,gemini.go,openai.go,fake.go}`, `internal/chat`, `internal/httpapi`, `cmd/llm-adapter/main.go` y tests unitarios.
  - `backend/`: `internal/config`, `internal/state`, `internal/clients/chatbot.go`, `internal/httpapi`, `cmd/backend/main.go` y tests unitarios.
  - `frontend/`: cliente `postChat` y tipos (`src/api/{types,endpoints,endpoints.test}.ts`), handler MSW en `src/test/mockBackend.ts`, estado de drawer en `src/components/headerContext.tsx`, íconos en `src/components/icons.tsx`, disparador en `src/components/Header.*`, montaje en `src/components/Layout.tsx` y componentes/tests `src/components/ChatDrawer.*` (sin modificar páginas, rutas ni configuración de build).
  - `docker-compose.yml`: servicio `chatbot` (`app_net`) y env vars en `backend`.
- **Sin cambios en:** `catalog-api/`, `auditor/`, `sanitizer/`, `translator/`, `rabbitmq/`, `dataset/` ni `.env.example` (reutiliza `SANITIZER_GEMINI_API_KEY` → `LLM_REMOTE_API_KEY`).
- **Aislamiento de red y datos:** `chatbot` opera únicamente en `app_net` sin acceso a MongoDB ni a internet (`egress_net` sigue restringida exclusivamente a `llm-adapter`).
