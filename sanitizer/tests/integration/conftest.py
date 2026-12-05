"""Contenedores y limpieza para los tests de integración (plan §6.2).

Uso típico:

    def test_algo(mongo_db, clean_broker, fake_llm):
        mongo_db["reviews"].insert_one(...)        # la base arranca vacía
        config = Config(mongo_uri=..., rabbitmq_uri=clean_broker, llm_adapter_url=fake_llm.url)

Los contenedores son de alcance de sesión (se levantan una vez); la limpieza es por test.
"""

import json
import time
from collections.abc import Generator
from pathlib import Path
from typing import Any

import pika
import pytest
from pymongo import MongoClient
from pymongo.database import Database
from testcontainers.core.container import DockerContainer

REPO_ROOT = Path(__file__).resolve().parents[3]
RABBITMQ_DIR = REPO_ROOT / "rabbitmq"
DATABASE = "peliculas-proyectos"
AMQP_USER = "app"
AMQP_PASSWORD = "app"
STARTUP_TIMEOUT_S = 90


def _wait_until(check: Any, what: str, timeout_s: float = STARTUP_TIMEOUT_S) -> None:
    """Reintenta `check()` hasta que no lance excepción o se agote el tiempo."""
    deadline = time.monotonic() + timeout_s
    while True:
        try:
            check()
            return
        except Exception as exc:  # noqa: BLE001 - cualquier falla significa "todavía no"
            if time.monotonic() > deadline:
                raise TimeoutError(f"{what} no quedó listo en {timeout_s} s: {exc!r}") from exc
            time.sleep(0.5)


# --- Mongo ---------------------------------------------------------------


@pytest.fixture(scope="session")
def mongo_uri() -> Generator[str]:
    """URI del Mongo de prueba. `mongo:8.0` sin autenticación, como el compose."""
    container = DockerContainer("mongo:8.0").with_exposed_ports(27017)
    with container:
        host = container.get_container_host_ip()
        port = container.get_exposed_port(27017)
        uri = f"mongodb://{host}:{port}/{DATABASE}"

        def ping() -> None:
            with MongoClient(uri, serverSelectionTimeoutMS=2000) as client:
                client.admin.command("ping")

        _wait_until(ping, "mongo")
        yield uri


@pytest.fixture(scope="session")
def mongo_client(mongo_uri: str) -> Generator[MongoClient[dict[str, Any]]]:
    """Cliente de Mongo con fechas con zona (`tz_aware=True`), como el sanitizer."""
    with MongoClient(mongo_uri, tz_aware=True) as client:
        yield client


@pytest.fixture
def mongo_db(mongo_client: MongoClient[dict[str, Any]]) -> Database[dict[str, Any]]:
    """Base `peliculas-proyectos` vacía al empezar el test (se borra entera)."""
    mongo_client.drop_database(DATABASE)
    return mongo_client[DATABASE]


# --- RabbitMQ --------------------------------------------------------------


def _definitions() -> dict[str, Any]:
    return json.loads((RABBITMQ_DIR / "definitions.json").read_text())


@pytest.fixture(scope="session")
def rabbit_uri() -> Generator[str]:
    """URI AMQP del broker, con la topología de `rabbitmq/definitions.json` ya cargada."""
    container = (
        DockerContainer("rabbitmq:4")
        .with_exposed_ports(5672)
        .with_kwargs(hostname="rabbitmq")  # igual que el compose
        .with_volume_mapping(
            str(RABBITMQ_DIR / "rabbitmq.conf"), "/etc/rabbitmq/conf.d/20-dcic-flix26.conf", "ro"
        )
        .with_volume_mapping(
            str(RABBITMQ_DIR / "definitions.json"), "/etc/rabbitmq/definitions.json", "ro"
        )
    )
    with container:
        host = container.get_container_host_ip()
        port = container.get_exposed_port(5672)
        uri = f"amqp://{AMQP_USER}:{AMQP_PASSWORD}@{host}:{port}/"

        def ready() -> None:
            # Que el usuario `app` conecte y exista el stream prueba que las
            # definiciones ya se cargaron, no solo que el puerto esté abierto.
            connection = pika.BlockingConnection(pika.URLParameters(uri))
            try:
                connection.channel().queue_declare("system.state", passive=True)
            finally:
                connection.close()

        _wait_until(ready, "rabbitmq")
        yield uri


@pytest.fixture
def clean_broker(rabbit_uri: str) -> str:
    """Deja el broker limpio y devuelve el URI AMQP.

    Vacía las colas quorum (de trabajo y DLQ) y recrea `system.state` con los argumentos
    de `definitions.json`: un stream no se puede vaciar con `purge`. Es la única vez que
    algo declara topología, y es solo para tests.
    """
    queues = _definitions()["queues"]
    connection = pika.BlockingConnection(pika.URLParameters(rabbit_uri))
    try:
        channel = connection.channel()
        for queue in queues:
            if queue["arguments"].get("x-queue-type") == "stream":
                channel.queue_delete(queue["name"])
                channel.queue_declare(
                    queue["name"],
                    durable=queue["durable"],
                    auto_delete=queue["auto_delete"],
                    arguments=queue["arguments"],
                )
            else:
                channel.queue_purge(queue["name"])
    finally:
        connection.close()
    return rabbit_uri
