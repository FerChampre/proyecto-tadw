"""Mongo con el dataset completo, inicializado como en el compose (T24, plan §6.3).

Usa el `mongo-init.sh` de la cátedra con el mismo truco del compose: el dataset se
monta de solo lectura en `/seed` y se copia a `/docker-entrypoint-initdb.d` al arrancar.
RabbitMQ se reutiliza de los tests de integración.
"""

from collections.abc import Generator
from pathlib import Path
from typing import Any

import pytest
from pymongo import MongoClient
from testcontainers.core.container import DockerContainer

from tests.integration.conftest import _wait_until, clean_broker, rabbit_uri  # noqa: F401

REPO_ROOT = Path(__file__).resolve().parents[3]
DATASET_DIR = REPO_ROOT / "dataset" / "dataset"
DATABASE = "peliculas-proyectos"
MOVIES, REVIEWS = 19842, 61488


@pytest.fixture(scope="session")
def dataset_mongo_uri() -> Generator[str]:
    container = (
        DockerContainer("mongo:8.0")
        .with_exposed_ports(27017)
        .with_volume_mapping(str(DATASET_DIR), "/seed", "ro")
        .with_kwargs(
            entrypoint=[
                "bash",
                "-c",
                "cp /seed/* /docker-entrypoint-initdb.d/ "
                "&& chown -R mongodb /docker-entrypoint-initdb.d "
                "&& exec docker-entrypoint.sh mongod",
            ]
        )
    )
    with container:
        uri = (
            f"mongodb://{container.get_container_host_ip()}:"
            f"{container.get_exposed_port(27017)}/{DATABASE}"
        )

        def loaded() -> None:
            # Durante la carga mongod solo escucha en localhost: desde afuera se conecta
            # recién cuando terminó el script de la cátedra.
            with MongoClient(uri, serverSelectionTimeoutMS=2000) as client:
                db = client[DATABASE]
                assert db.movies.estimated_document_count() == MOVIES
                assert db.reviews.estimated_document_count() == REVIEWS

        _wait_until(loaded, "mongo con el dataset", timeout_s=300)
        yield uri


@pytest.fixture(scope="session")
def dataset_client(dataset_mongo_uri: str) -> Generator[MongoClient[dict[str, Any]]]:
    with MongoClient(dataset_mongo_uri, tz_aware=True) as client:
        yield client
