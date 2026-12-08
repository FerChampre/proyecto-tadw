# Tareas — Cambio 01: Traducción dinámica e hidratación batch

Continuación de [../../tasks.md](../../tasks.md).

## Resumen

| # | Tarea | Estado |
|---|---|---|
| T7.1 | Variables `TRANSLATOR_URL` y `TRANSLATOR_TIMEOUT_S` en `config` + tests | ✅ |
| T7.2 | `state.Tracker.CanTranslate()` sin alterar contrato `GET /api/status` + tests | ✅ |
| T7.3 | `genres.AllLocalized(lang)` y mapa `spanishLabels` + tests | ✅ |
| T7.4 | Cliente `clients.HTTPTranslatorClient` (`POST /v1/translate`) + tests | ✅ |
| T7.5 | Negociación por cookie `lang`, `Vary`/`Content-Language` y degradación en `httpapi/translate.go` + tests | ✅ |
| T7.6 | Hidratación batch de `movie` (`UserReview`) en `GET /api/users/{user_id}/reviews` + tests | ✅ |

---

## Detalle verificable

- **T7.1 (`internal/config`):** `LoadFromLookup` valida `TRANSLATOR_URL` (`http`/`https` con host) y `TRANSLATOR_TIMEOUT_S` (`> 0`, default `25`). Verificado en `config_test.go`.
- **T7.2 (`internal/state`):** `CanTranslate()` devuelve `true` en `CurationFinished` e `Indexed` y `false` en `Initializing`/`CurationStarted`; `Features()` conserva el contrato sin campo `translate`. Verificado en `state_test.go`.
- **T7.3 (`internal/genres`):** `AllLocalized("es")` retorna los 25 `{value, label}` en español y `AllLocalized("en")` devuelve `label == value`. Verificado en `genres_test.go`.
- **T7.4 (`internal/clients`):** `HTTPTranslatorClient.Translate` envía `{target_lang, items}` a `/v1/translate`, exige HTTP `200` y longitud exacta igual al pedido; si difiere o falla, retorna `ErrDependencyUnavailable`. Verificado en `clients_test.go`.
- **T7.5 (`internal/httpapi`):** cubre `resolveRequestLanguage`, extracción de hasta 20 `preserve_terms`, degradación a `Content-Language: en` ante timeout/error parcial/estado `curation_started`, y bypass sin llamadas a `translator` cuando no hay textos no vacíos. Verificado en `httpapi_test.go`.
- **T7.6 (`internal/httpapi/translate.go`):** `hydrateUserReviewsPage` deduplica IDs válidos, llama a `GetMoviesByIDs` una sola vez, normaliza `Genres == nil` a `[]` y asigna `movie: null` cuando el resumen no existe; ante fallo de `catalog-api` devuelve `503 dependency_unavailable`. Verificado en `httpapi_test.go`.
