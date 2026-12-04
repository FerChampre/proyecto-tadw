# Worker sin HTTP: no expone puertos ni healthcheck (plan §7).
FROM python:3.13-slim

# uv desde su imagen oficial.
COPY --from=ghcr.io/astral-sh/uv:0.13 /uv /uvx /bin/

ENV UV_COMPILE_BYTECODE=1 \
    UV_LINK_MODE=copy \
    UV_PYTHON_DOWNLOADS=never

WORKDIR /app

# Primero las dependencias, para aprovechar la caché de capas.
COPY pyproject.toml uv.lock .python-version ./
RUN uv sync --frozen --no-dev --no-install-project

# Después el código del paquete.
COPY src/ src/
RUN uv sync --frozen --no-dev

# Usuario sin privilegios.
RUN useradd --system --no-create-home app
USER app

CMD ["/app/.venv/bin/python", "-m", "sanitizer"]
