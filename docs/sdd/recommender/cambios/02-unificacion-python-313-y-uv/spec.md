# `recommender` — Cambio 02: Unificación a Python 3.13 y `uv` con `sanitizer`

**Estado:** implementado en `fb4dcb6` (PR #21).  
**Cómo se lee.** Este documento describe **únicamente los cambios de empaquetado, versión de runtime y gestión de dependencias** respecto de la base ([spec.md](../../spec.md)) y del [Cambio 01](../01-busqueda-optimizacion-y-endurecimiento/spec.md). La lógica funcional, endpoints HTTP y algoritmos del motor no cambian.

---

## 1. Requisitos añadidos o modificados

### Requirement: Runtime unificado con `sanitizer` en Python 3.13 + `uv 0.13`
- `recommender` SHALL fijar `Python 3.13` mediante `.python-version` (`3.13`) y `requires-python = "==3.13.*"` en `pyproject.toml`, unificando imagen base y gestor de paquetes con `sanitizer`.
- `recommender/pyproject.toml` MUST actuar como única fuente de verdad de dependencias (`[project].dependencies` para runtime, `[dependency-groups].dev` para `pytest` y `pytest-asyncio`, `[tool.uv] package = false` y `[tool.pytest.ini_options]`), respaldado por el lockfile reproducible `recommender/uv.lock` y eliminando `requirements.txt` y `requirements-dev.txt`.
- `recommender/Dockerfile` MUST partir de `python:3.13-slim`, copiar `uv` desde `ghcr.io/astral-sh/uv:0.13`, instalar dependencias con `uv sync --frozen --no-dev` hacia `/app/.venv`, ejecutar tanto `HEALTHCHECK` como `CMD` con `/app/.venv/bin/python`, y conservar la ejecución no-root bajo `appuser` (`uid 10001`, propiedad sobre `/app` y `/data/model`).

#### Scenario: Build reproducible y verificación completa en Python 3.13 + `uv`
- **WHEN** se construye la imagen Docker de `recommender` o se sincroniza con `uv sync --frozen`
- **THEN** instala exactamente los `34` paquetes de producción (o `40` con dev) bloqueados en `uv.lock` bajo CPython `3.13`, pasa la suite `pytest -v` (`16/16`), mantiene las métricas de `benchmark.py` (`RMSE 0.8242`, `p99 < 6 ms`) y levanta `healthy` con `id -u == 10001`
