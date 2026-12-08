"""Dependencias que no responden (T23, spec C5 y C6).

Cada escenario se compara contra una corrida de referencia sin problemas sobre el mismo
dataset, hecha en otra base del mismo Mongo: el estado final de `movies` y `reviews` y
el conjunto de registros publicados (salvo `occurred_at`) tienen que ser iguales.
"""

import threading
import time
from collections.abc import Callable
from datetime import UTC, datetime
from typing import Any
from urllib.parse import urlparse

import docker
import pika
import pytest
from bson import ObjectId
from pymongo import MongoClient
from pymongo.database import Database

from sanitizer.config import Config
from sanitizer.lifecycle import run
from tests.support.clock import NOW
from tests.support.fake_llm import FakeLLM
from tests.support.rabbit_reader import read_queue

pytestmark = pytest.mark.integration

QUEUE = "auditor.curation-changes"


def oid(prefix: str, n: int) -> ObjectId:
    return ObjectId(f"{prefix}{n:020x}")


M1, M2, M3, M4, M5 = (oid("573a", n) for n in range(1, 6))
GHOST = oid("573a", 99)
R = {n: oid("6af3", n) for n in range(1, 12)}


def _movie(_id: ObjectId, imdb_id: int, **fields: Any) -> dict[str, Any]:
    return {
        "_id": _id,
        "title": "Heat",
        "year": 1995,
        "runtime": 170,
        "genres": ["Action"],
        "plot": "Plot.",
        "type": "movie",
        "imdb": {"id": imdb_id, "rating": 8.2, "votes": 3760},
    } | fields


def _review(n: int, movie: ObjectId, user: str, **fields: Any) -> dict[str, Any]:
    return {
        "_id": R[n],
        "movie_id": movie,
        "user_id": user,
        "user_name": "Nombre",
        "user_email": f"{user}@example.com" if user != "usr_0000" else "",
        "rating": 4,
        "comment": "A long and thoughtful comment about the movie.",
        "date": datetime(2024, 1, 1, tzinfo=UTC),
    } | fields


def dataset() -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    movies = [
        _movie(M1, 1, year="1995", runtime=None, imdb={"id": 1, "rating": 8, "votes": "3,760"}),
        _movie(M2, 1, runtime="2h 50m", fullplot="From the copy."),  # copia de M1
        _movie(M3, 2, title="  Ran  ", genres="Drama|War"),
        _movie(M4, 3, title="   "),  # sin título y sin copias: F2
        _movie(M5, 4, year=-1985),
    ]
    reviews = [
        _review(1, M3, "usr_0000"),  # F1
        _review(2, M4, "usr_0002"),  # F3 después de F2
        _review(3, GHOST, "usr_0003"),  # F3
        _review(4, M1, "usr_0010", date=datetime(2024, 1, 1, tzinfo=UTC)),  # F4: pierde
        _review(5, M2, "usr_0010", date=datetime(2024, 5, 1, tzinfo=UTC)),  # F4 gana; F6 reasigna
        _review(6, M3, "usr_0011", rating=None),  # F5 imputa
        _review(7, M3, "usr_0012", rating=999),  # F5: invalid_output → se elimina
        _review(8, M5, "usr_0013", rating=6, comment="..."),  # F5 sin texto útil
        _review(9, M2, "usr_0014", rating=None, date="06/04/2024"),  # F5, F6 y F8
        _review(10, M5, "usr_0015", rating="4", comment="N/A", date=1707057516000),  # F8
        _review(11, M1, "usr_0016", rating=5, date="yesterday"),  # F8
    ]
    return movies, reviews


def program_llm(fake: FakeLLM) -> None:
    fake.set_rating(str(R[6]), 4)
    fake.set_invalid_output(str(R[7]))
    fake.set_rating(str(R[9]), 2)


def insert(db: Database[Any]) -> None:
    movies, reviews = dataset()
    db.movies.insert_many(movies)
    db.reviews.insert_many(reviews)


def final_state(db: Database[Any]) -> tuple[list[Any], list[Any]]:
    return list(db.movies.find().sort("_id")), list(db.reviews.find().sort("_id"))


def without_time(record: dict[str, Any]) -> dict[str, Any]:
    return {k: v for k, v in record.items() if k != "occurred_at"}


def make_config(mongo_uri: str, amqp_uri: str, llm_url: str, **extra: str) -> Config:
    return Config.from_env(
        {"MONGO_URI": mongo_uri, "RABBITMQ_URI": amqp_uri, "LLM_ADAPTER_URL": llm_url} | extra
    )


def no_sleep(_: float) -> None:
    pass


def purge(amqp_uri: str) -> None:
    connection = pika.BlockingConnection(pika.URLParameters(amqp_uri))
    try:
        connection.channel().queue_purge(QUEUE)
    finally:
        connection.close()


# --- Corrida de referencia --------------------------------------------------


@pytest.fixture(scope="session")
def baseline(
    mongo_uri: str, mongo_client: MongoClient[dict[str, Any]], rabbit_uri: str, make_httpserver: Any
) -> dict[str, Any]:
    """Corrida sin cortes en la base `baseline`. Se calcula una vez por sesión."""
    db = mongo_client["baseline"]
    mongo_client.drop_database("baseline")
    insert(db)
    purge(rabbit_uri)
    make_httpserver.clear()  # sin handlers de tests anteriores
    fake = FakeLLM(make_httpserver)
    program_llm(fake)
    uri = mongo_uri.rsplit("/", 1)[0] + "/baseline"
    run(make_config(uri, rabbit_uri, fake.url), now=NOW, sleep=no_sleep)
    records = [m["record"] for m in read_queue(rabbit_uri, QUEUE)]
    make_httpserver.clear()
    return {
        "final": final_state(db),
        "records": records,
        "by_id": {r["record_id"]: without_time(r) for r in records},
    }


def assert_like_baseline(
    baseline: dict[str, Any], db: Database[Any], records: list[dict[str, Any]]
) -> None:
    assert final_state(db) == baseline["final"]
    # Mismo conjunto de `record_id` y, cada vez que se publicó uno, el mismo contenido (P1).
    assert {r["record_id"] for r in records} == set(baseline["by_id"])
    for record in records:
        assert without_time(record) == baseline["by_id"][record["record_id"]]


def test_la_referencia_cubre_todas_las_fases(baseline: dict[str, Any]) -> None:
    categories = {r["category"] for r in baseline["records"]}
    assert {
        "anonymous_review",
        "missing_title",
        "orphan_review",
        "duplicate_vote",
        "missing_rating",
        "rating_out_of_range",
        "duplicate_movie",
        "invalid_year",
        "invalid_date",
        "spam_comment",
        "rating_wrong_type",
    } <= categories


# --- C5 y C6: dependencias que no responden -------------------------------------


def _container_on_port(uri: str, image: str) -> Any:
    """El contenedor de la sesión que publica el puerto del URI."""
    port = str(urlparse(uri).port)
    for container in docker.from_env().containers.list(filters={"ancestor": image}):
        for bindings in container.attrs["NetworkSettings"]["Ports"].values():
            if any(b["HostPort"] == port for b in bindings or []):
                return container
    raise AssertionError(f"no encontré el contenedor {image} en el puerto {port}")


def _run_pausing(
    config: Config, fake_llm: FakeLLM, container: Any, pause_s: float
) -> BaseException | None:
    """Corre el sanitizer en un hilo y congela el contenedor mientras espera al LLM (F5)."""
    errors: list[BaseException] = []

    def target() -> None:
        try:
            run(config, now=NOW, sleep=no_sleep)
        except BaseException as exc:  # noqa: BLE001 - se reporta en el test
            errors.append(exc)

    fake_llm.delay(2.0, calls=1)  # da tiempo a congelar antes de que llegue la respuesta
    thread = threading.Thread(target=target, daemon=True)
    thread.start()
    _wait(lambda: fake_llm.call_count >= 1, "la primera llamada al LLM")
    container.pause()
    try:
        time.sleep(pause_s)
    finally:
        container.unpause()
    thread.join(timeout=120)
    assert not thread.is_alive(), "el sanitizer no terminó después de reanudar el contenedor"
    return errors[0] if errors else None


def _wait(condition: Callable[[], bool], what: str, timeout_s: float = 30) -> None:
    deadline = time.monotonic() + timeout_s
    while not condition():
        if time.monotonic() > deadline:
            raise AssertionError(f"no llegó {what}")
        time.sleep(0.05)


def test_C5_rabbitmq_congelado_en_medio_de_una_fase(
    baseline: dict[str, Any],
    mongo_db: Database[Any],
    mongo_uri: str,
    clean_broker: str,
    fake_llm: FakeLLM,
) -> None:
    insert(mongo_db)
    program_llm(fake_llm)
    # Heartbeat corto para que la conexión congelada se detecte en segundos, no en minutos.
    config = make_config(
        mongo_uri, clean_broker + "?heartbeat=2", fake_llm.url, RABBITMQ_TIMEOUT_S="2"
    )
    error = _run_pausing(config, fake_llm, _container_on_port(clean_broker, "rabbitmq:4"), 6)
    assert error is None, repr(error)
    assert_like_baseline(baseline, mongo_db, [m["record"] for m in read_queue(clean_broker, QUEUE)])


def test_C5_mongo_congelado_en_medio_de_una_fase(
    baseline: dict[str, Any],
    mongo_db: Database[Any],
    mongo_uri: str,
    clean_broker: str,
    fake_llm: FakeLLM,
) -> None:
    insert(mongo_db)
    program_llm(fake_llm)
    config = make_config(mongo_uri, clean_broker, fake_llm.url, MONGO_TIMEOUT_S="2")
    error = _run_pausing(config, fake_llm, _container_on_port(mongo_uri, "mongo:8.0"), 6)
    assert error is None, repr(error)
    assert_like_baseline(baseline, mongo_db, [m["record"] for m in read_queue(clean_broker, QUEUE)])


def test_C6_503_del_adaptador_no_elimina_resenas_de_mas(
    baseline: dict[str, Any],
    mongo_db: Database[Any],
    mongo_uri: str,
    clean_broker: str,
    fake_llm: FakeLLM,
) -> None:
    insert(mongo_db)
    program_llm(fake_llm)
    fake_llm.fail_with_503(3)
    sleeps: list[float] = []
    run(make_config(mongo_uri, clean_broker, fake_llm.url), now=NOW, sleep=sleeps.append)
    assert fake_llm.call_count >= 4
    # El primer lote se reenvió igual cada 5 s (LLM_ADAPTER_RETRY_S), sin avanzar al siguiente.
    assert sleeps == [5, 5, 5]
    assert all(body == fake_llm.requests[0] for body in fake_llm.requests[:4])
    assert_like_baseline(baseline, mongo_db, [m["record"] for m in read_queue(clean_broker, QUEUE)])
