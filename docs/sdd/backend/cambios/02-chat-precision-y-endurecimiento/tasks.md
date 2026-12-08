# Tareas — Cambio 02: `/api/chat`, `features.chat`, precisión de milisegundos y endurecimiento

Continuación de [../../tasks.md](../../tasks.md) y [Cambio 01](../01-traduccion-e-hidratacion/tasks.md).

## Resumen

| # | Tarea | Estado |
|---|---|---|
| T8.1 | Variables `CHATBOT_URL` y `CHATBOT_TIMEOUT_S` en `config` + tests | ✅ |
| T8.2 | Cliente `clients.HTTPChatbotClient` (`POST /v1/chat`) + tests | ✅ |
| T8.3 | Handler `POST /api/chat` y validación estricta en `httpapi/chat.go` + tests | ✅ |
| T8.4 | `Features.Chat` y `CanChat()` en `state` + contrato `/api/status` + tests | ✅ |
| T8.5 | Precisión de milisegundos (`RFC3339Nano`) en `messaging/publisher.go` + tests | ✅ |
| T8.6 | Usuario no-root `appuser` (`uid 10001`) en `backend/Dockerfile` | ✅ |
| T8.7 | Alineación de cascada de timeouts en `docker-compose.yml` (`55s`/`45s`) | ✅ |

---

## Detalle verificable

- **T8.1 (`internal/config`):** `LoadFromLookup` lee y valida `CHATBOT_URL` (`http`/`https` con host) y `CHATBOT_TIMEOUT_S` (`> 0`, default `25`). Verificado en `config_test.go`.
- **T8.2 (`internal/clients`):** `HTTPChatbotClient.Chat` envía `{message, history, user_id, lang}` a `/v1/chat`, normaliza `Movies == nil` a `[]` y mapea cualquier respuesta distinta de `200` o error de red a `ErrDependencyUnavailable`. Verificado en `clients_test.go`.
- **T8.3 (`internal/httpapi/chat.go`):** cubre gate `503 not_ready` en estados no `indexed`, método `405`, cuerpo `> 256 KiB`/vacío/campos desconocidos, límites en runas (`1000` / `2000` / `20` turnos), validación de `user_id` contra `users.Store`, normalización de `movies: []` y `Vary`/`Content-Language`. Verificado en `httpapi_test.go`.
- **T8.4 (`internal/state`):** `Features().Chat` es `true` solo en `Indexed`; `state_test.go` y `httpapi_test.go` validan las 4 transiciones de estado.
- **T8.5 (`internal/messaging/publisher.go`):** `BuildReviewSubmittedMessage` emite `emitted_at` y `submitted_at` con milisegundos en UTC (`Truncate(time.Millisecond)` + `time.RFC3339Nano`). Verificado en `messaging_test.go`.
- **T8.6 (`backend/Dockerfile`):** incluye `adduser -D -u 10001 appuser` y `USER appuser`, verificado con build e inicio saludable del contenedor en el stack.
- **T8.7 (`docker-compose.yml`):** `TRANSLATOR_TIMEOUT_S: "55"` y `CHATBOT_TIMEOUT_S: "45"` debajo de `nginx` `70s` y por encima de `translator` (`48s`) y `chatbot` (`35s`).
