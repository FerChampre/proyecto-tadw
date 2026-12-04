"""T17: `Publisher` contra RabbitMQ real, con la topología de `rabbitmq/definitions.json`."""

import dataclasses
import json
import re
import uuid
from collections.abc import Generator
from datetime import UTC, datetime
from typing import Any

import pika
import pytest
from pika.adapters.blocking_connection import BlockingChannel
from pika.exceptions import NackError, StreamLostError

from sanitizer.config import Config
from sanitizer.infra.publisher import Publisher, UnroutableMessage
from sanitizer.model import Action, AuditRecord, Category
from tests.support.rabbit_reader import read_queue, read_stream

pytestmark = pytest.mark.integration

QUEUE = "auditor.curation-changes"
ISO_Z = re.compile(r"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,6})?Z$")


def _config(amqp_uri: str) -> Config:
    return Config(
        mongo_uri="mongodb://unused/db",
        mongo_timeout_s=5,
        rabbitmq_uri=amqp_uri,
        rabbitmq_timeout_s=5,
        llm_adapter_url="http://unused",
        llm_adapter_timeout_s=5,
        retry_max_backoff_s=30,
        llm_batch_size=20,
    )


@pytest.fixture
def sleeps() -> list[float]:
    return []


@pytest.fixture
def publisher(clean_broker: str, sleeps: list[float]) -> Generator[Publisher]:
    p = Publisher(_config(clean_broker), sleep=sleeps.append)
    yield p
    p.close()


def _record(n: int = 1, occurred_at: datetime | None = None) -> AuditRecord:
    return AuditRecord(
        record_id=str(uuid.UUID(int=n)),
        category=Category.TITLE_WHITESPACE,
        action=Action.NORMALIZED,
        collection="movies",
        document_id=f"{n:024x}",
        field="title",
        before=" Metropolis ",
        after="Metropolis",
        source="rule",
        justification=None,
        occurred_at=occurred_at,
    )


def _assert_common(message: dict[str, Any]) -> None:
    assert str(uuid.UUID(message["message_id"])) == message["message_id"]
    assert uuid.UUID(message["message_id"]).version == 4
    assert message["schema_version"] == 1
    assert message["emitted_by"] == "sanitizer"
    assert ISO_Z.match(message["emitted_at"])


def _get_one(amqp_uri: str, queue: str) -> tuple[pika.spec.BasicProperties, bytes]:
    """Lee un mensaje con sus propiedades (`read_queue` solo devuelve el cuerpo)."""
    connection = pika.BlockingConnection(pika.URLParameters(amqp_uri))
    try:
        channel = connection.channel()
        method, props, body = channel.basic_get(queue, auto_ack=True)
        assert method is not None, "la cola está vacía"
        return props, body
    finally:
        connection.close()


# --- Formato -----------------------------------------------------------------


def test_publish_state_llega_al_stream_con_el_formato_de_04(
    publisher: Publisher, clean_broker: str
) -> None:
    publisher.publish_state("curation_started")
    publisher.publish_state("curation_finished")

    messages = read_stream(clean_broker, expected=2)

    assert [m["state"] for m in messages] == ["curation_started", "curation_finished"]
    for message in messages:
        _assert_common(message)
        assert set(message) == {
            "message_id",
            "schema_version",
            "emitted_by",
            "emitted_at",
            "state",
        }
    assert messages[0]["message_id"] != messages[1]["message_id"]


def test_publish_record_llega_a_la_cola_del_auditor_con_el_formato_de_04(
    publisher: Publisher, clean_broker: str
) -> None:
    when = datetime(2026, 12, 1, 14, 3, 22, tzinfo=UTC)
    record = _record(1, occurred_at=when)

    publisher.publish_record(record)

    (message,) = read_queue(clean_broker, QUEUE, expected=1)
    _assert_common(message)
    assert set(message) == {"message_id", "schema_version", "emitted_by", "emitted_at", "record"}
    assert message["record"] == record.to_dict()
    assert message["record"]["occurred_at"] == "2026-12-01T14:03:22.000Z"


def test_las_propiedades_del_mensaje(publisher: Publisher, clean_broker: str) -> None:
    publisher.publish_record(_record(1))

    props, body = _get_one(clean_broker, QUEUE)

    assert props.delivery_mode == 2
    assert props.content_type == "application/json"
    assert uuid.UUID(props.message_id).version == 4
    assert json.loads(body)["message_id"] == props.message_id


def test_las_propiedades_del_mensaje_de_estado(publisher: Publisher, clean_broker: str) -> None:
    publisher.publish_state("curation_started")

    # Un stream se lee con `consume`; las propiedades se ven con el cuerpo.
    connection = pika.BlockingConnection(pika.URLParameters(clean_broker))
    try:
        channel = connection.channel()
        channel.basic_qos(prefetch_count=10)
        method, props, _body = next(
            iter(
                channel.consume(
                    "system.state", arguments={"x-stream-offset": "first"}, inactivity_timeout=3
                )
            )
        )
        assert method is not None
        channel.basic_ack(method.delivery_tag)
        channel.cancel()
    finally:
        connection.close()

    assert props.delivery_mode == 2
    assert props.content_type == "application/json"
    assert props.message_id


def test_publish_record_completa_occurred_at_si_es_none(
    publisher: Publisher, clean_broker: str
) -> None:
    before = datetime.now(UTC)

    published = publisher.publish_record(_record(1, occurred_at=None))

    after = datetime.now(UTC)
    assert published.occurred_at is not None
    assert published.occurred_at.tzinfo is not None
    assert before <= published.occurred_at <= after
    assert dataclasses.replace(published, occurred_at=None) == _record(1)
    (message,) = read_queue(clean_broker, QUEUE, expected=1)
    assert message["record"] == published.to_dict()
    assert ISO_Z.match(message["record"]["occurred_at"])


def test_publish_record_conserva_occurred_at_si_ya_viene(
    publisher: Publisher, clean_broker: str
) -> None:
    when = datetime(2020, 1, 2, 3, 4, 5, tzinfo=UTC)

    published = publisher.publish_record(_record(1, occurred_at=when))

    assert published.occurred_at == when


def test_los_registros_llegan_en_orden(publisher: Publisher, clean_broker: str) -> None:
    for n in range(1, 21):
        publisher.publish_record(_record(n))

    messages = read_queue(clean_broker, QUEUE, expected=20)

    assert [m["record"]["record_id"] for m in messages] == [
        str(uuid.UUID(int=n)) for n in range(1, 21)
    ]


# --- Errores -----------------------------------------------------------------


def test_un_mensaje_sin_cola_de_destino_da_unroutable_message(
    publisher: Publisher, clean_broker: str, sleeps: list[float]
) -> None:
    connection = pika.BlockingConnection(pika.URLParameters(clean_broker))
    try:
        channel = connection.channel()
        channel.queue_unbind(QUEUE, "curation", "curation.change_applied")
        try:
            with pytest.raises(UnroutableMessage):
                publisher.publish_record(_record(1))
        finally:
            channel.queue_bind(QUEUE, "curation", "curation.change_applied")
    finally:
        connection.close()

    assert sleeps == []  # es un error de configuración: no se reintenta
    # Después de un `UnroutableMessage` el publicador sigue sirviendo.
    publisher.publish_record(_record(2))
    assert len(read_queue(clean_broker, QUEUE, expected=1)) == 1


def test_si_se_cierra_la_conexion_el_siguiente_publish_reconecta(
    publisher: Publisher, clean_broker: str
) -> None:
    publisher.publish_record(_record(1))
    publisher._connection.close()  # type: ignore[union-attr]

    publisher.publish_record(_record(2))
    publisher.publish_state("curation_started")

    messages = read_queue(clean_broker, QUEUE, expected=2)
    assert [m["record"]["record_id"] for m in messages] == [
        str(uuid.UUID(int=1)),
        str(uuid.UUID(int=2)),
    ]
    assert [m["state"] for m in read_stream(clean_broker, expected=1)] == ["curation_started"]


@pytest.mark.parametrize(
    "error",
    [StreamLostError("se perdió la conexión"), NackError([])],
    ids=["stream_lost", "nack"],
)
def test_ante_un_error_transitorio_reintenta_el_mismo_mensaje(
    publisher: Publisher,
    clean_broker: str,
    sleeps: list[float],
    monkeypatch: pytest.MonkeyPatch,
    error: Exception,
) -> None:
    publisher.publish_record(_record(1))  # abre la conexión
    original = BlockingChannel.basic_publish
    calls = {"n": 0}

    def flaky(self: BlockingChannel, *args: Any, **kwargs: Any) -> None:
        calls["n"] += 1
        if calls["n"] <= 2:
            raise error
        original(self, *args, **kwargs)

    monkeypatch.setattr(BlockingChannel, "basic_publish", flaky)

    publisher.publish_record(_record(2))

    assert sleeps == [1, 2]
    messages = read_queue(clean_broker, QUEUE, expected=2)
    assert [m["record"]["record_id"] for m in messages] == [
        str(uuid.UUID(int=1)),
        str(uuid.UUID(int=2)),
    ]


def test_se_conecta_la_primera_vez_que_publica_y_reintenta_si_el_broker_no_esta(
    sleeps: list[float],
) -> None:
    class Stop(Exception):
        pass

    def sleep(seconds: float) -> None:
        sleeps.append(seconds)
        if len(sleeps) == 2:
            raise Stop

    p = Publisher(_config("amqp://app:app@127.0.0.1:1/"), sleep=sleep)  # no conecta al crear
    try:
        with pytest.raises(Stop):
            p.publish_state("curation_started")
    finally:
        p.close()

    assert sleeps == [1, 2]


# --- keepalive y close -------------------------------------------------------


def test_keepalive_sin_conexion_no_hace_nada(clean_broker: str) -> None:
    p = Publisher(_config(clean_broker))

    p.keepalive()
    p.close()  # tampoco falla sin conexión


def test_keepalive_con_conexion_cerrada_no_falla_y_el_publish_reconecta(
    publisher: Publisher, clean_broker: str
) -> None:
    publisher.publish_record(_record(1))
    publisher._connection.close()  # type: ignore[union-attr]

    publisher.keepalive()
    publisher.publish_record(_record(2))

    assert len(read_queue(clean_broker, QUEUE, expected=2)) == 2


def test_keepalive_con_conexion_abierta(publisher: Publisher, clean_broker: str) -> None:
    publisher.publish_record(_record(1))

    publisher.keepalive()
    publisher.publish_record(_record(2))

    assert len(read_queue(clean_broker, QUEUE, expected=2)) == 2
