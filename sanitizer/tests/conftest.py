"""Fixtures comunes a `tests/integration/` y `tests/dataset/`.

Acá vive `fake_llm` porque los tests del dataset completo también lo usan. Los
contenedores (Mongo, RabbitMQ) están en `tests/integration/conftest.py`: el dataset
completo levanta su propio Mongo.
"""

from collections.abc import Generator

import pytest
from pytest_httpserver import HTTPServer

from tests.support.fake_llm import FakeLLM


def pytest_configure(config: pytest.Config) -> None:
    # `pika` 1.5 avisa en cada `BlockingConnection`; el sanitizer la usa a propósito (plan §5).
    config.addinivalue_line(
        "filterwarnings", "ignore:BlockingConnection is deprecated:DeprecationWarning"
    )


@pytest.fixture(scope="session")
def make_httpserver() -> Generator[HTTPServer]:
    """Servidor del plugin, con hilos y puerto libre.

    Con hilos, una respuesta demorada (prueba de timeout) no bloquea el reintento del
    cliente. El puerto libre evita choques con el 4000 por defecto del plugin.
    """
    server = HTTPServer(host="127.0.0.1", port=0, threaded=True)
    server.start()
    yield server
    server.clear()
    if server.is_running():
        server.stop()


@pytest.fixture
def fake_llm(httpserver: HTTPServer) -> Generator[FakeLLM]:
    """`llm-adapter` falso. Usar `fake_llm.url` como `LLM_ADAPTER_URL`."""
    fake = FakeLLM(httpserver)
    yield fake
    fake.release()
    # El plugin limpia al empezar cada test que usa `httpserver`, no al terminar: sin esto,
    # el handler queda registrado y le responde a quien use el servidor sin ese fixture.
    httpserver.clear()
