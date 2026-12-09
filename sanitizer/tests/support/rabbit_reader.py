"""Lectura y publicación de mensajes en RabbitMQ para los tests (docs/contratos/04 y 02 §4)."""

import json
from typing import Any

import pika

STATE_STREAM = "system.state"


def _connect(amqp_uri: str) -> pika.BlockingConnection:
    params = pika.URLParameters(amqp_uri)
    params.socket_timeout = 10
    return pika.BlockingConnection(params)


def _drain(
    amqp_uri: str,
    queue: str,
    timeout_s: float,
    arguments: dict[str, Any] | None,
    expected: int | None,
) -> list[dict[str, Any]]:
    """Consume con ack manual hasta `expected` mensajes o `timeout_s` sin mensajes nuevos."""
    bodies: list[dict[str, Any]] = []
    connection = _connect(amqp_uri)
    try:
        channel = connection.channel()
        channel.basic_qos(prefetch_count=100)  # los streams exigen prefetch > 0
        for method, _props, body in channel.consume(
            queue, arguments=arguments, inactivity_timeout=timeout_s
        ):
            if method is None:  # pasó `timeout_s` sin mensajes
                break
            bodies.append(json.loads(body))
            channel.basic_ack(method.delivery_tag)
            if expected is not None and len(bodies) >= expected:
                break
        channel.cancel()
    finally:
        connection.close()
    return bodies


def read_queue(
    amqp_uri: str, queue: str, timeout_s: float = 1.0, expected: int | None = None
) -> list[dict[str, Any]]:
    """Consume y confirma los mensajes de una cola; devuelve sus cuerpos JSON, en orden.

    Termina cuando pasan `timeout_s` sin mensajes nuevos o, si se pasa `expected`, apenas
    llegan esa cantidad (más rápido cuando se sabe cuántos esperar).
    """
    return _drain(amqp_uri, queue, timeout_s, None, expected)


def read_stream(
    amqp_uri: str, stream: str = STATE_STREAM, timeout_s: float = 1.0, expected: int | None = None
) -> list[dict[str, Any]]:
    """Lee un stream desde el principio (`x-stream-offset: first`, ack manual; 02 §4).

    Leer no borra: se puede llamar varias veces. Termina como `read_queue`.
    """
    return _drain(amqp_uri, stream, timeout_s, {"x-stream-offset": "first"}, expected)


def publish_json(amqp_uri: str, exchange: str, routing_key: str, body: dict[str, Any]) -> None:
    """Publica un mensaje JSON persistente con confirmación.

    Falla si el broker no lo rutea a ninguna cola. Para el stream: `exchange=""` y
    `routing_key="system.state"`.
    """
    connection = _connect(amqp_uri)
    try:
        channel = connection.channel()
        channel.confirm_delivery()
        channel.basic_publish(
            exchange,
            routing_key,
            json.dumps(body).encode(),
            pika.BasicProperties(content_type="application/json", delivery_mode=2),
            mandatory=True,
        )
    finally:
        connection.close()
