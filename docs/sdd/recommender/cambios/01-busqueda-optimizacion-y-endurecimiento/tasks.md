# Tareas — Cambio 01: Búsqueda CSC, precomputación Top-50 y endurecimiento

Continuación de [../../tasks.md](../../tasks.md).

## Resumen

| # | Tarea | Estado |
|---|---|---|
| T5.1 | `SearchIndex` CSC, `ARTIFACT_SCHEMA_VERSION = 2` y `GET /v1/search` | ✅ |
| T5.2 | Precomputación Top-50 por usuario (`_build_user_top_cache`) y `def` handlers | ✅ |
| T5.3 | Persistencia durable-first de `online_reviews.ndjson`, AMQP seguro y máquina monotónica | ✅ |
| T5.4 | Alineación a 25 géneros (sin `reality-tv`), `reg_bias` en *fold-in* y cleanup `app/main.py` | ✅ |
| T5.5 | Usuario no-root `appuser` (`uid 10001`), `pyproject.toml` de pytest y actualización de `benchmark.py` | ✅ |

---

## Detalle verificable

- **T5.1:** `test_search_index_ranking_filters_latency_and_v2_persistence` y `test_search_endpoint_and_error_contracts` verifican relevancia, `"Up"`/`"It"`, filtros por género/año, artefacto v2 sin `pickle` y regeneración v1→v2.
- **T5.2:** `_build_user_top_cache` precomputa Top-50 por usuario elegible en `HybridRecommender.__init__`, refrescando en `apply_review`; `benchmark.py` verifica `p99 < 100 ms` en `/recommendations`, `/similar` y `< 50 ms` en `/search`.
- **T5.3:** `test_apply_review_aborts_atomically_if_persist_fails` verifica aborto limpio si falla `append_online_review`; `test_state_machine.py` verifica bloqueo de transiciones regresivas y espera sin `nack(requeue=True)`.
- **T5.4:** `CLOSED_GENRES` restringido a 25 géneros exactos; `create_app()` removido de import time en `app/main.py`.
- **T5.5:** contenedor corriendo bajo `uid=10001` (`appuser`), `[tool.pytest.ini_options]` configurado en `recommender/pyproject.toml`.
