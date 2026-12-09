## 1. Inicialización, configuración efectiva y observabilidad de `translator`

- [x] 1.1 Inicializar el módulo Go `translator/go.mod` con Go 1.24, `modernc.org/sqlite` y `golang.org/x/sync/singleflight`, creando la estructura `cmd/translator` e `internal/{config,logging,cache,client,translation,httpapi}`.
- [x] 1.2 Implementar `internal/config` validando únicamente las variables efectivas (`PORT`, `LLM_ADAPTER_URL`, `LLM_ADAPTER_TIMEOUT_S`, `LLM_BATCH_SIZE`, `TRANSLATION_MAX_ITEMS`, `CACHE_DB_PATH`, `CACHE_MAX_ENTRIES`), eliminando la variable muerta `RETRY_MAX_BACKOFF_S` y verificando con tests en `config_test.go`.
- [x] 1.3 Implementar `internal/logging` sobre `log/slog` emitiendo líneas JSON a `stdout` (`ts`, `level`, `service: "translator"`, `msg`) sin exponer textos completos de sinopsis ni reseñas.

## 2. Caché SQLite WAL, cliente HTTP y motor concurrente (`singleflight` + `WaitGroup`)

- [x] 2.1 Implementar `internal/cache` con SQLite en modo WAL (`PRAGMA busy_timeout=5000`, `synchronous=NORMAL`, `SetMaxOpenConns(1)`), cálculo determinista de `cache_key` SHA-256 (`v1|target_lang|text|preserve_terms`), consultas/escrituras en lote, actualización de `last_accessed_at`, poda LRU por `CACHE_MAX_ENTRIES` y degradación no fatal con log `warn` ante fallos de disco; verificar en `cache_test.go`.
- [x] 2.2 Implementar `internal/client` para invocar `POST /v1/translate` en `llm-adapter` con `LLM_ADAPTER_TIMEOUT_S`, clasificando respuestas `200`, `503` (`ErrUnavailable`) y errores `4xx`/`5xx` (`ErrConfig`), verificando con `httptest`.
- [x] 2.3 Implementar `internal/translation` restringido a `{en, es}` (bypass directo en `"en"`), deduplicación intra-lote, `singleflight` por `cache_key`, ejecución de `fetchAndPersistBatches` en goroutine bajo `s.serviceCtx` controlada con `sync.WaitGroup` (`Wait()`), espera HTTP cancelable con `select` sobre `entry.done` y `ctx.Done()`, corte limpio entre chunks ante cancelación global (`failInflight`) y persistencia exclusiva de resultados válidos (`error == null`); verificar cancelación concurrente y drenado en `service_test.go`.

## 3. API HTTP, entrypoint y apagado ordenado

- [x] 3.1 Implementar `internal/httpapi` (`GET /health`, `POST /v1/translate`, rutas sin método con `405` + `Allow`, catch-all `/` con `404 not_found`, sobre estándar JSON, `503` + `Retry-After`, `recoverMiddleware`) y corregir verificaciones `if err != nil` en `router_test.go` dejando `go vet ./...` sin avisos `httpresponse`.
- [x] 3.2 Implementar `cmd/translator/main.go` integrando `-healthcheck`, arranque del servidor HTTP y orden estricto de apagado (`cancelSvc()` antes de `server.Shutdown` cubriendo también `errCh`, y `svc.Wait()` antes de `sqliteStore.Close()`), verificando con `main_test.go`.

## 4. Integración en `llm-adapter` y `backend`

- [x] 4.1 Extender `llm-adapter` con semáforo global compartido (`concurrency.Semaphore`), `LLM_TRANSLATION_MODEL`, `POST /v1/translate` restringido a `"es"` (1 texto por llamada al modelo local, `temperature: 0`, `json_schema` estricto), filtrado case-insensitive de `preserve_terms` presentes en `item.Text` y soporte determinista `"[es] "` en proveedor `fake`.
- [x] 4.2 Extender `backend`: agregar etiquetas estáticas en español para los 25 géneros (`GET /api/genres`), mantener `Tracker.CanTranslate()` interno sin exponer `translate` en `GET /api/status`, leer la primera cookie `lang` (`es` o default silencioso `en`), emitir `Vary: Cookie` solo en las 4 rutas dependientes de idioma, traducir `plot`/`fullplot` (con `preserve_terms` `[title] + directors + cast`) y `comment` con degradación coherente a `200 OK` + `Content-Language: en`, y configurar `TRANSLATOR_URL` / `TRANSLATOR_TIMEOUT_S`.

## 5. Contenedor no-root, Docker Compose y documentación

- [x] 5.1 Configurar `translator/Dockerfile` multi-stage (`golang:1.24-alpine` → `alpine:3.21` con `ca-certificates`), usuario no-root `appuser` (`uid 10001`), `chown -R appuser:appuser /data/cache`, `HEALTHCHECK` con `-healthcheck` y `.dockerignore`; verificar `id -u == 10001`, `/health` y escritura SQLite en `/data/cache`.
- [x] 5.2 Actualizar `docker-compose.yml` con el servicio `translator` (`<<: *llm-batch` sin `*retry-env`), volumen `translator_cache`, `LLM_TRANSLATION_MODEL: *llm-model` en `llm-adapter` y cascada de timeouts (`nginx` `70s` > `backend` `TRANSLATOR_TIMEOUT_S: "55"` > `translator` `LLM_ADAPTER_TIMEOUT_S: "48"`).
- [x] 5.3 Sincronizar `docs/contratos/02-maquina-de-estados.md`, `03-convenciones.md`, `05-apis.md` (§1.1, §5, §6), `docs/REQUERIMIENTOS_FUNCIONALES.md` (`RF-LLM-01`) y `docs/DECISIONES_ARQUITECTURA.md`.

## 6. Verificación integral

- [x] 6.1 Ejecutar `go vet ./...`, `go test -race -count=1 ./...` en `translator`, `backend` y `llm-adapter`, validar `docker compose config --quiet` y comprobar `GET /health` y persistencia en `/data/cache` en contenedor no-root y flujo completo por el proxy de `frontend`.
