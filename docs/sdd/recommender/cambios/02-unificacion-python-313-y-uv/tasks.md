# Tareas — Cambio 02: Unificación a Python 3.13 y `uv`

Continuación de [../../tasks.md](../../tasks.md) y [Cambio 01](../01-busqueda-optimizacion-y-endurecimiento/tasks.md).

## Resumen

| # | Tarea | Estado |
|---|---|---|
| T6.1 | Crear `.python-version` (`3.13`) y completar `[project]` / `[dependency-groups]` en `pyproject.toml` | ✅ |
| T6.2 | Generar `uv.lock` reproducible con `uv 0.13` sobre `python:3.13-slim` y eliminar `requirements*.txt` | ✅ |
| T6.3 | Actualizar `recommender/Dockerfile` a `python:3.13-slim` + `uv sync --frozen --no-dev` (`appuser`) | ✅ |
| T6.4 | Verificar suites unitarias (`recommender` 16/16 y `sanitizer` 348/348 + `ruff`) en Python 3.13 | ✅ |
| T6.5 | Verificar `benchmark.py` y runtime del contenedor reconstruido en vivo | ✅ |

---

## Detalle verificable

- **T6.1–T6.3:** `recommender/.python-version`, `pyproject.toml`, `uv.lock` (42 paquetes en `CPython 3.13.18`) y `Dockerfile` alineados al patrón de `sanitizer` conservando `uid=10001` y `/data/model`.
- **T6.4:**
  - `recommender`: `pytest -v` → **16/16 pasados** (`8.65 s`) sobre `Python 3.13.18`.
  - `sanitizer`: `pytest -v` → **348/348 unitarios pasados** (`8.21 s`, `103 deselected` por defecto) y `ruff check` → **All checks passed!**.
- **T6.5:**
  - Contenedor `recommender` reconstruido en estado `Up (healthy)` con `/app/.venv/bin/python` (`Python 3.13.18`), `id -u = 10001`, carga desde `/data/model` y endpoints `/health`, `/recommendations`, `/similar`, `/search` y `/api/chat` verificados en vivo.
  - `benchmark.py` en contenedor (`19.842` películas, `58.101` reseñas): `RMSE = 0.8242`, artefacto `v2` `18.75 MB`, *Warm Start* `1.71 s`, `p99`: `3.66 ms` (`/recommendations`), `2.78 ms` (`/similar`), `5.17 ms` (`/search`).
