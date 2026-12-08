# Plan técnico — Cambio 02: Unificación a Python 3.13 y `uv`

**Estado:** implementado en `fb4dcb6`. Complementa al diseño base ([design.md](../../design.md)) y al [Cambio 01](../01-busqueda-optimizacion-y-endurecimiento/plan.md).

---

## 1. Archivos creados, modificados y eliminados

```text
recommender/
├── .python-version          # NUEVO: 3.13
├── pyproject.toml           # Agrega [project], [dependency-groups].dev, [tool.uv] package = false; conserva [tool.pytest.ini_options]
├── uv.lock                  # NUEVO: lockfile reproducible (42 paquetes resueltos en Python 3.13.18)
├── Dockerfile               # Migra python:3.12-slim + pip -> python:3.13-slim + uv 0.13 (`uv sync --frozen --no-dev`), /app/.venv/bin/python
├── requirements.txt         # ELIMINADO
└── requirements-dev.txt     # ELIMINADO
```

---

## 2. Decisiones técnicas clave

1. **Fuente única de dependencias con `uv.lock`:** reemplazar `requirements*.txt` + `pip` por `pyproject.toml` + `uv.lock` + `uv sync --frozen` elimina instalaciones flotantes entre máquinas y garantiza hashes idénticos entre builds locales y evaluación.
2. **`[tool.uv] package = false`:** `recommender` es un servicio autocontenido ejecutado como `python -m app` (con `WORKDIR /app` y `pythonpath = ["."]`); marcarlo como proyecto no empaquetable evita configurar hatchling/setuptools manteniendo `uv sync --frozen --no-dev` idéntico en estructura al patrón de `sanitizer`.
3. **Verificación de compatibilidad de librerías científicas en Python 3.13:** todas las dependencias (`numpy`, `scipy`, `scikit-learn`, `pydantic-core`, `uvloop`, `fastapi`, `aio-pika`) resuelven con *wheels* binarios precompilados sin requerir compilador C (`gcc`) en la imagen final.
