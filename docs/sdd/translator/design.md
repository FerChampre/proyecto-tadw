## Context

`translator` es el microservicio interno en Go 1.24 (`app_net`) encargado de la traducción dinámica `{en, es}` en **DCIC-Flix26**, manteniendo caché persistente en SQLite WAL (`/data/cache/translations.db`) y delegando fallos de caché en `llm-adapter` (`POST /v1/translate`, siempre sobre el `ollama` local en `llm_net`). La negociación del idioma en la API pública se realiza mediante la cookie HTTP `lang` (`es` o inglés por defecto sin error), encabezados `Content-Language` y `Vary: Cookie`, pares `{value, label}` en `GET /api/genres` y cascada de timeouts donde `nginx` (`70s`) > `backend` (`TRANSLATOR_TIMEOUT_S=55`) > `translator` (`LLM_ADAPTER_TIMEOUT_S=48`).

Restricciones técnicas clave del entorno:
- Solo `llm-adapter` tiene visibilidad sobre `ollama` (`llm_net` interna sin salida a internet), por lo que `translator` delega las llamadas al LLM a través de `llm-adapter` (`app_net`) sin duplicar cliente de Ollama ni gestión de slots compartidos (`LLM_MAX_CONCURRENCY`).
- Durante el *Cold Start* (`initializing` → `curation_started`), `sanitizer` ocupa slots de `ollama` con la imputación de reseñas y la base aún está en curación; `backend` omite traducir hasta `curation_finished`.
- `movies` queda de solo lectura tras la curación (decisión D10) y el sistema evita dependencias de infraestructura superfluas (sin Redis adicional únicamente para caché de traducciones).

## Goals / Non-Goals

**Goals:**
- Evitar llamadas repetitivas al LLM local mediante una caché persistente por contenido en SQLite WAL (`translator_cache`), con deduplicación intra-lote y `singleflight` concurrente.
- Desacoplar la cancelación del contexto HTTP del llamador respecto del progreso en segundo plano de lotes compartidos (*singleflight*) garantizando drenado completo antes de cerrar SQLite.
- Proteger al `ollama` local frente a saturación compartiendo un único semáforo global (`LLM_MAX_CONCURRENCY`) en `llm-adapter`.
- Adaptar `backend` al contrato exacto del `frontend` (`docs/contratos/05-apis.md` §1.1): lectura de cookie `lang`, cabeceras `Content-Language` y `Vary: Cookie`, `GET /api/genres` con `{value, label}`, `CanTranslate()` interno sin exponer `translate` en `GET /api/status`, y degradación coherente `200 OK` + `Content-Language: en`.
- Acotar todo el flujo de traducción estrictamente a `{en, es}`, eliminar configuración muerta (`RETRY_MAX_BACKOFF_S`) y ejecutar el contenedor con usuario no-root (`appuser`, UID `10001`).

**Non-Goals:**
- No incorpora idiomas adicionales más allá de `en` y `es`.
- No incorpora servidor Redis ni acceso de `translator` a MongoDB (`data_net`) o RabbitMQ.
- No traduce listados `MovieSummary`, datos de auditoría (`before`, `after`, `justification`) ni envía `preserve_terms` asimétrico solo en `/api/users/{id}/reviews` (para no fragmentar claves de caché frente a `/api/movies/{id}/reviews`).
- No usa el proveedor remoto Gemini para traducir (`/v1/translate` opera siempre contra `ollama` local; `LLM_TRANSLATION_MODEL` referencia `*llm-model`).

## Decisions

### 1. Arquitectura inter-servicio y flujo con cookie `lang`, `Content-Language` y `Vary: Cookie`
- **Decisión:** Mantener `translator` en `app_net` detrás de `backend` y delante de `llm-adapter`:

```text
frontend (frontend_net, nginx proxy_read_timeout=70s)
   |  GET /api/genres | GET /api/movies/{id} | .../reviews   [Cookie: lang=es opcional]
   v
backend (frontend_net, app_net)
   |---> [GET /api/genres] -------------------------> 200 OK {value,label} | Vary: Cookie
   |---> catalog-api (app_net, data_net) ---> mongo (data_net)
   +---> [lang != "es" o !CanTranslate()] ----------> 200 OK | Content-Language: en | Vary: Cookie
   +---> [lang == "es" y CanTranslate()]  (timeout TRANSLATOR_TIMEOUT_S=55s)
            |
            v
       translator (app_net) <===> SQLite WAL (/data/cache/translations.db)
            |  (target_lang="es", dedup intra-lote + singleflight sobre misses)
            v
       llm-adapter (app_net, llm_net)  [POST /v1/translate, semáforo compartido]
            |  (1 texto por llamada, siempre local)
            v
       ollama (llm_net) [LLM_TRANSLATION_MODEL: *llm-model]
```

- **Justificación:** Respeta el aislamiento de red (`frontend` fuera de `mongo`, `llm-adapter` único adaptador de LLM, `translator` aislado de `data_net` y `llm_net`) y asegura que los timeouts decrecientes (`70s > 55s > 48s`) permitan degradar en el `backend` a `200 OK` + `Content-Language: en` antes de que nginx devuelva `504`.
- **Alternativas descartadas:** Agregar persistencia SQLite dentro de `llm-adapter` (rompería su rol stateless) o conectar `translator` directo a `ollama` (duplicaría cliente HTTP y perdería control de concurrencia).

### 2. Microservicio `translator` en Go 1.24 con `modernc.org/sqlite` (sin CGO)
- **Decisión:** Implementar `translator/` en **Go 1.24** con estructura modular (`cmd/translator`, `internal/{config,logging,cache,translation,client,httpapi}`), usando `modernc.org/sqlite` (`database/sql`, Go puro con `CGO_ENABLED=0`), `net/http` con rutas sin método para respuestas JSON `404`/`405` + `recoverMiddleware`, y `log/slog` JSON.
- **Justificación:** Mantiene todo el camino HTTP de traducción en el mismo stack que `backend` y `llm-adapter` con bajo consumo de RAM e imagen ~28 MB sin GCC en runtime.
- **Alternativas descartadas:** `mattn/go-sqlite3` (requiere CGO), Python/FastAPI o Redis separado.

### 3. Caché SQLite WAL, clave determinista, poda LRU y tolerancia a fallos de disco
- **Decisión:** Persistir en `CACHE_DB_PATH` (`/data/cache/translations.db`, volumen `translator_cache:/data/cache`) con `PRAGMA journal_mode=WAL`, `PRAGMA synchronous=NORMAL`, `PRAGMA busy_timeout=5000` y pool con `SetMaxOpenConns(1)` para serializar escrituras sin `SQLITE_BUSY`:
  ```sql
  CREATE TABLE IF NOT EXISTS translations (
    cache_key        TEXT PRIMARY KEY,
    target_lang      TEXT NOT NULL,
    translated_text  TEXT NOT NULL,
    created_at       INTEGER NOT NULL,
    last_accessed_at INTEGER NOT NULL
  );
  CREATE INDEX IF NOT EXISTS idx_translations_lru
    ON translations (last_accessed_at ASC);
  ```
  - **`cache_key`:** `hex(sha256("v1|" + target_lang + "|" + strings.TrimSpace(text) + "|" + strings.Join(sortedUniquePreserveTerms, "\x1f")))`.
  - **Poda LRU:** tras insertar o actualizar, si el conteo supera `CACHE_MAX_ENTRIES` (`50000`), eliminar excedente ordenado por `last_accessed_at ASC`.
  - **Degradación de almacenamiento:** ante error de apertura o lectura/escritura en SQLite, registrar log `warn` y operar vía `llm-adapter` sin tirar `/health`. Nunca persistir `invalid_output` ni errores `503`/`500`.

### 4. Deduplicación intra-lote, `singleflight` cancelable con `sync.WaitGroup` y orden de apagado
- **Decisión:** Al recibir `POST /v1/translate` (`target_lang` en `{en, es}`, `1..TRANSLATION_MAX_ITEMS`):
  1. Para `target_lang == "en"`, devolver texto recortado (`cached: false`, `error: null`) sin consultar SQLite ni `llm-adapter`.
  2. Para `target_lang == "es"`, calcular `cache_key` por ítem, deduplicar claves dentro del lote y consultar hits en bloque en SQLite.
  3. Para las claves únicas con *miss*, particionar en chunks de hasta `LLM_BATCH_SIZE` (`20`) y ejecutar `fetchAndPersistBatches(targetLang, toFetch)` en una goroutine registrada en `s.wg` bajo `s.serviceCtx` (`defer s.wg.Done()`).
  4. Unificar la espera del pedido HTTP mediante `select` sobre `entry.done` y `ctx.Done()`: si el cliente cancela o agota timeout, el handler retorna `503 dependency_unavailable` de inmediato mientras el lote activo concluye y persiste traducciones exitosas en SQLite para otros solicitantes concurrentes y futuros reintentos. Al iniciar cada chunk, comprobar `s.serviceCtx.Err()` para abortar lotes no iniciados durante el apagado (`failInflight`).
  5. En `cmd/translator/main.go`: invocar `cancelSvc()` **antes** de `server.Shutdown(shutdownCtx)` (cubriendo tanto señales `SIGINT`/`SIGTERM` como falla de `ListenAndServe` vía `errCh`) y llamar `svc.Wait()` **después** de `server.Shutdown` y **antes** de cerrar `sqliteStore.Close()`.
- **Justificación:** Evita bloquear goroutines HTTP ante cancelaciones de clientes, garantiza cero carreras contra SQLite durante el apagado y conserva el trabajo ya completado en CPU local.

### 5. Configuración efectiva sin variables muertas e integración con `llm-adapter` y `backend`
- **Decisión:**
  - En `translator/internal/config`: leer únicamente `PORT`, `LLM_ADAPTER_URL`, `LLM_ADAPTER_TIMEOUT_S`, `LLM_BATCH_SIZE`, `TRANSLATION_MAX_ITEMS`, `CACHE_DB_PATH` y `CACHE_MAX_ENTRIES` (eliminando `RETRY_MAX_BACKOFF_S` de código y Compose, ya que `translator` no realiza reintentos con backoff).
  - En `llm-adapter`: compartir `concurrency.Semaphore` entre inferencia, traducción y chat; exponer `POST /v1/translate` restringido a `target_lang == "es"`, enviando 1 texto por llamada al modelo local (`LLM_TRANSLATION_MODEL: *llm-model`), con `temperature: 0`, `json_schema` estricto y filtrado case-insensitive de `preserve_terms` presentes en `item.Text`.
  - En `backend`: mantener `Tracker.CanTranslate()` interno (`curation_finished` / `indexed`) sin exponer `translate` en `GET /api/status`; leer la primera cookie `lang` (`"es"` activa español, cualquier otro valor o ausencia es `"en"`); emitir `Vary: Cookie` en las 4 rutas dependientes de idioma (`GET /api/genres`, ficha de película y reseñas por película/usuario); devolver `{value, label}` estático en `GET /api/genres`; pasar `[title] + directors + cast` (hasta 20 términos) en `preserve_terms` en `MovieDetail` conservando `title`; y degradar el bloque completo a `200 OK` + `Content-Language: en` ante fallo parcial o *Cold Start*.

### 6. Contenedor no-root en `translator/Dockerfile`
- **Decisión:** Imagen multi-stage (`golang:1.24-alpine` con `CGO_ENABLED=0` → `alpine:3.21` con `ca-certificates`), creación de `appuser` (`adduser -D -u 10001 appuser`), asignación `chown -R appuser:appuser /data/cache`, `USER appuser` y `HEALTHCHECK` usando `/usr/local/bin/translator -healthcheck`.

## Risks / Trade-offs

- **[Volumen Docker `translator_cache` preexistente con propietario `root`]** → Si un entorno ya tenía `translator_cache` creado antes del cambio a `USER appuser`, SQLite no tendrá permisos de escritura hasta recrear volúmenes con `docker compose down -v`.
- **[Lote en curso sigue activo tras timeout del cliente HTTP]** → Queda acotado a un chunk máximo (`LLM_BATCH_SIZE=20`, timeout `48s` en Compose), respeta cancelación global al apagar y guarda las traducciones exitosas en caché evitando repetir trabajo.
- **[Calidad de traducción con `qwen2.5:0.5b` en sinopsis largas]** → Se mantiene como modelo por defecto por restricciones de CPU/RAM; `LLM_TRANSLATION_MODEL` permite cambiar de modelo sin modificar código, `v1` en `cache_key` permite invalidación limpia y el filtrado de `preserve_terms` reduce alucinaciones.
- **[Tamaño del binario Go al incluir `modernc.org/sqlite` sin CGO]** → Incrementa el binario/imagen en ~12–15 MB (~28.5 MB final), menor costo que agregar Redis o habilitar CGO en Alpine.
