# Plan técnico — Cambio 01: Búsqueda CSC, precomputación Top-50 y endurecimiento

**Estado:** implementado en `97e0b65` y `7478b89`. Complementa al diseño base ([design.md](../../design.md)).

---

## 1. Archivos modificados y añadidos

```text
recommender/
├── Dockerfile                        # Usuario no-root appuser (uid/gid 10001) y ownership de /data/model
├── pyproject.toml                    # NUEVO: [tool.pytest.ini_options] (pythonpath, asyncio_mode=auto)
├── benchmark.py                      # Agrega sección HTTP latency para GET /v1/search (p99 < 50 ms)
├── README.md                         # Documenta SearchIndex CSC, Top-50 precomputado O(1) y métricas v2
└── app/
    ├── __main__.py                   # Logging unificado sin instanciar app en import time
    ├── main.py                       # Elimina create_app() global al importar app/main.py
    ├── api/routes.py                 # GET /v1/search (25 géneros sin reality-tv, q opcional con filtros),
    │                                 # handlers síncronos `def` para no bloquear event loop
    ├── api/schemas.py                # SearchMoviesResponse
    └── engine/
        ├── content_model.py          # SearchIndex en formato CSC float32, stop_words=None + filtro en queries
        ├── collaborative_model.py    # Parámetro reg_bias respetado en fold_in_user
        ├── hybrid.py                 # _build_user_top_cache (Top-50 por lotes BLAS) + persistencia durable-first
        └── storage.py                # ARTIFACT_SCHEMA_VERSION = 2 (arrays search_* sin pickle)
    └── messaging/
        ├── state_machine.py          # _STATE_ORDER monotónico, settle_warm_s = 0.5
        ├── rabbitmq.py               # try/except en connection.close()
        └── review_consumer.py        # Espera in-process si engine is None, _persist_delta antes de RAM/ACK, try/except close()
```

---

## 2. Decisiones técnicas clave

1. **Formato CSC en `SearchIndex`:** en `/v1/search`, cada consulta activa solo unas pocas columnas (términos) del vocabulario; almacenar la matriz en **CSC** (`indptr`/`indices`/`data` por columna) hace cada lookup de términos `O(nnz_query)` mucho más veloz que CSR.
2. **Precomputación Top-50 por lotes BLAS:** calcular `mu + bu + bi + P @ Q.T` por lotes de `256` usuarios durante el arranque (`fit`/`load_model`) mueve todo el cómputo matricial fuera del camino crítico HTTP, dejando `/v1/users/{id}/recommendations` en `O(1)` (`p99 < 4 ms`) aun con alta concurrencia.
3. **Mutación atómica en disco antes de RAM/ACK (`apply_review`):** ejecutar el callback `_persist_delta` (`append_online_review`) antes de actualizar `user_ratings`/`_user_top_cache` y hacer `await message.ack()` evita divergencias entre memoria y disco ante fallos de I/O.
4. **Handlers `def` en FastAPI:** las operaciones de `scipy`/`numpy` son CPU-bound; usar funciones `def` hace que FastAPI/AnyIO las despache en worker threads y el `/health` o las coroutines de RabbitMQ nunca se congelen.
