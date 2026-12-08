# Tareas — Cambio 01: Cascada de timeouts, `features.chat`, accesibilidad y ajustes de integración

Continuación de [../../tasks.md](../../tasks.md).

## Resumen

| # | Tarea | Estado |
|---|---|---|
| T8.1 | Alinear cascada de timeouts `nginx (70s) > backend (45s) > chatbot (35s)` | ✅ |
| T8.2 | Exponer `features.chat` en `backend` y consumirlo en `ChatDrawer` + tests | ✅ |
| T8.3 | Accesibilidad (`aria-modal`, focus trap, restore), voseo y fix de turno doble en `ChatDrawer` | ✅ |
| T8.4 | Agregar smoke test de sistema `frontend/tests/system/chat.test.ts` + `chatResponseShape` | ✅ |
| T8.5 | Validar mejoras de `recommender /v1/search` (CSC, `q` opcional con filtros, Python 3.13 + `uv`) y verificación live | ✅ |

---

## Detalle verificable

- **T8.1:** `proxy_read_timeout 70s` en `frontend/nginx/default.conf.template`, `CHATBOT_TIMEOUT_S: "45"` y `LLM_ADAPTER_TIMEOUT_S: "35"` en `docker-compose.yml`.
- **T8.2:** `Features.Chat` agregado en `backend/internal/state/state.go` y `canChat = features.chat` en `frontend/src/components/ChatDrawer.tsx`; verificado con `go test -race ./...` y `vitest run`.
- **T8.3:** `ChatDrawer.test.tsx` valida `aria-modal="true"`, wrap de `Tab`/`Shift+Tab`, restauración de foco al botón `Asistente` con `Escape`, reemplazo limpio tras `503` sin duplicar `role: "user"` en `history`, y voseo (`Recomendame...`).
- **T8.4:** `frontend/tests/system/chat.test.ts` verifica `400 invalid_request` (mensaje vacío / `usr_9999`), `503 not_ready` previo a `indexed` y `200 OK` contra `chatResponseShape` contra el stack Docker levantado en `http://localhost:8080`.
- **T8.5:** suite `pytest` de `recommender` (16/16 en `Python 3.13.18`), `benchmark.py` (`p99` de `/v1/search` en `5.17 ms` dentro de contenedor) y `POST /api/chat` end-to-end exitosos sobre el stack reconstruido.
