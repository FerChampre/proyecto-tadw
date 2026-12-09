"""Publicador de RabbitMQ con confirmaciones (plan §5.3, contrato 04)."""

import dataclasses
import json
import logging
import time
import uuid
from collections.abc import Callable
from datetime import UTC, datetime
from typing import Any

import pika
from pika.adapters.blocking_connection import BlockingChannel, BlockingConnection
from pika.exceptions import AMQPChannelError, AMQPConnectionError, AMQPError, UnroutableError

from sanitizer.config import Config
from sanitizer.model import AuditRecord
from sanitizer.retry import retry_forever

log = logging.getLogger(__name__)

SCHEMA_VERSION = 1
EMITTED_BY = "sanitizer"
STATE_ROUTING_KEY = "system.state"  # se publica en el exchange por defecto (es un stream)
CURATION_EXCHANGE = "curation"
RECORD_ROUTING_KEY = "curation.change_applied"


class UnroutableMessage(Exception):
    """El broker no entregó el mensaje a ninguna cola: topología mal cargada. No se reintenta."""


def _is_transient(exc: BaseException) -> bool:
    # Cubre conexión caída (`StreamLostError` incluido), canal cerrado y `NackError`.
    # `UnroutableMessage` no es una `AMQPError`, así que no entra.
    return isinstance(exc, AMQPConnectionError | AMQPChannelError)


def _now_iso() -> str:
    return datetime.now(UTC).strftime("%Y-%m-%dT%H:%M:%S.%f")[:-3] + "Z"


class Publisher:
    def __init__(self, config: Config, *, sleep: Callable[[float], None] = time.sleep) -> None:
        self._config = config
        self._sleep = sleep
        self._connection: BlockingConnection | None = None
        self._channel: BlockingChannel | None = None

    # --- API -------------------------------------------------------------

    def publish_state(self, state: str) -> None:
        """Publica un estado en el stream `system.state` (04 §5.1)."""
        self._publish("", STATE_ROUTING_KEY, {"state": state})

    def publish_record(self, record: AuditRecord) -> AuditRecord:
        """Publica un registro de auditoría (04 §5.3) y devuelve el registro publicado.

        Si `occurred_at` es `None`, se completa con el momento actual.
        """
        if record.occurred_at is None:
            record = dataclasses.replace(record, occurred_at=datetime.now(UTC))
        self._publish(CURATION_EXCHANGE, RECORD_ROUTING_KEY, {"record": record.to_dict()})
        return record

    def keepalive(self) -> None:
        """Atiende los heartbeats durante una espera larga. Con la conexión caída, no hace nada."""
        connection = self._connection
        if connection is None or not connection.is_open:
            return
        try:
            connection.process_data_events(0)
        except AMQPError:
            self._drop()  # el próximo publish reconecta

    def close(self) -> None:
        self._drop()

    # --- Internos --------------------------------------------------------

    def _publish(self, exchange: str, routing_key: str, extra: dict[str, Any]) -> None:
        message_id = str(uuid.uuid4())
        body = json.dumps(
            {
                "message_id": message_id,
                "schema_version": SCHEMA_VERSION,
                "emitted_by": EMITTED_BY,
                "emitted_at": _now_iso(),
                **extra,
            },
            ensure_ascii=False,
        ).encode()
        properties = pika.BasicProperties(
            content_type="application/json", delivery_mode=2, message_id=message_id
        )

        def attempt() -> None:
            channel = self._ensure_channel()
            try:
                channel.basic_publish(exchange, routing_key, body, properties, mandatory=True)
            except UnroutableError as exc:
                raise UnroutableMessage(
                    f"sin cola de destino para {exchange!r} / {routing_key!r}"
                ) from exc
            except AMQPError:
                self._drop()  # el próximo intento reconecta
                raise

        retry_forever(
            attempt,
            is_transient=_is_transient,
            what=f"rabbitmq.publish.{routing_key}",
            max_backoff_s=self._config.retry_max_backoff_s,
            sleep=self._sleep,
        )

    def _ensure_channel(self) -> BlockingChannel:
        connection, channel = self._connection, self._channel
        if connection is not None and channel is not None:
            if connection.is_open and channel.is_open:
                return channel
            self._drop()
        try:
            params = pika.URLParameters(self._config.rabbitmq_uri)
            params.socket_timeout = self._config.rabbitmq_timeout_s
            params.blocked_connection_timeout = self._config.rabbitmq_timeout_s
            self._connection = pika.BlockingConnection(params)
            self._channel = self._connection.channel()
            self._channel.confirm_delivery()
        except AMQPError:
            self._drop()
            raise
        return self._channel

    def _drop(self) -> None:
        """Cierra lo que quede de la conexión, sin fallar si ya estaba caída."""
        connection = self._connection
        self._connection = None
        self._channel = None
        if connection is not None and connection.is_open:
            try:
                connection.close()
            except (AMQPError, OSError):
                pass
