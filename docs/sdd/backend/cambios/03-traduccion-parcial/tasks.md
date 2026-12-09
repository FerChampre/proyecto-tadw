# `backend` — Cambio 03: tareas

Partición de [plan.md](plan.md). Continúa la numeración del [cambio 02](../02-chat-precision-y-endurecimiento/tasks.md).

| # | Tarea | Estado |
|---|---|---|
| T9.1 | `translateBestEffort` y `setTranslatedContentLanguage` en `httpapi/translate.go` | ✅ |
| T9.2 | Ficha, reseñas de la película y reseñas del usuario con traducción parcial | ✅ |
| T9.3 | Tests: parcial en reseñas, ficha y reseñas del usuario; nada traducido; error del cliente | ✅ |
| T9.4 | `go test ./...` y `go vet ./...` | ✅ |

## Verificación

- `go vet ./...` y `go test -race ./...` en `golang:1.24`. `TestTranslationEmptyBypassPartialAndFallbackToEnglish` y `TestPartialTranslationOfMovieDetailAndUserReviews` cubren los escenarios de [spec.md](spec.md).
- La prueba de punta a punta con el `translator` real está en el [cambio 01 del `translator`](../../../translator/cambios/01-traduccion-parcial/tasks.md) (C1.5).
