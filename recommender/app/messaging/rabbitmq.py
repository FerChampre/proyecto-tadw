"""RabbitMQ AMQP client for system.state stream (no topology declaration)."""

from __future__ import annotations

import asyncio
import json
import logging
import uuid
from datetime import datetime, timezone
from typing import Awaitable, Callable

import aio_pika
from aio_pika import DeliveryMode, Message

logger = logging.getLogger(__name__)

VALID_STATES = {"curation_started", "curation_finished", "indexed"}
SYSTEM_STATE_STREAM = "system.state"


def build_state_message(state: str, emitted_by: str = "recommender") -> bytes:
    """Build a contract-compliant system.state JSON payload."""
    payload = {
        "message_id": str(uuid.uuid4()),
        "schema_version": 1,
        "emitted_by": emitted_by,
        "emitted_at": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "state": state,
    }
    return json.dumps(payload, separators=(",", ":")).encode("utf-8")


class SystemStateClient:
    """Consumes the system.state stream from 'first' and publishes 'indexed' with confirms."""

    def __init__(
        self,
        rabbitmq_uri: str,
        timeout_s: float = 10.0,
        max_backoff_s: float = 30.0,
        service_name: str = "recommender",
    ) -> None:
        self.rabbitmq_uri = rabbitmq_uri
        self.timeout_s = timeout_s
        self.max_backoff_s = max_backoff_s
        self.service_name = service_name

    async def consume_forever(
        self,
        on_state: Callable[[str, str | None], Awaitable[None]],
        stop_event: asyncio.Event,
    ) -> None:
        """Continuously consume system.state from offset 'first', reconnecting with backoff."""
        backoff = 1.0
        while not stop_event.is_set():
            connection: aio_pika.abc.AbstractConnection | None = None
            try:
                connection = await aio_pika.connect(
                    self.rabbitmq_uri,
                    timeout=self.timeout_s,
                )
                channel = await connection.channel()
                await channel.set_qos(prefetch_count=50)
                # Passive lookup: topology is declared solely by RabbitMQ definitions.
                queue = await channel.get_queue(SYSTEM_STATE_STREAM, ensure=True)

                logger.info("Subscribed to RabbitMQ stream", extra={"stream": SYSTEM_STATE_STREAM})
                backoff = 1.0

                async with queue.iterator(
                    arguments={"x-stream-offset": "first"},
                    no_ack=False,
                ) as queue_iter:
                    async for message in queue_iter:
                        if stop_event.is_set():
                            break
                        try:
                            data = json.loads(message.body.decode("utf-8"))
                            schema_version = data.get("schema_version")
                            if type(schema_version) is not int or schema_version != 1:
                                logger.warning(
                                    "Ignoring system.state message with unknown schema_version",
                                    extra={"schema_version": schema_version},
                                )
                                await message.ack()
                                continue
                            state = data.get("state")
                            if state not in VALID_STATES:
                                logger.warning(
                                    "Ignoring invalid state in system.state",
                                    extra={"state": state},
                                )
                                await message.ack()
                                continue
                            raw_msg_id = data.get("message_id")
                            msg_id = raw_msg_id if isinstance(raw_msg_id, str) and raw_msg_id else None
                            await on_state(state, msg_id)
                            await message.ack()
                        except Exception as exc:
                            logger.warning(
                                "Failed processing system.state message",
                                extra={"error": str(exc)},
                            )
                            await message.ack()
            except asyncio.CancelledError:
                raise
            except Exception as exc:
                logger.warning(
                    "RabbitMQ stream connection error, retrying with backoff",
                    extra={"backoff_s": backoff, "error": str(exc)},
                )
                try:
                    await asyncio.wait_for(stop_event.wait(), timeout=backoff)
                except asyncio.TimeoutError:
                    pass
                backoff = min(self.max_backoff_s, backoff * 2.0)
            finally:
                if connection is not None and not connection.is_closed:
                    try:
                        await connection.close()
                    except Exception:
                        pass

    async def publish_indexed_with_retry(self, stop_event: asyncio.Event) -> None:
        """Publish state='indexed' to system.state using publisher confirms."""
        backoff = 1.0
        body = build_state_message("indexed", emitted_by=self.service_name)
        while not stop_event.is_set():
            connection: aio_pika.abc.AbstractConnection | None = None
            try:
                connection = await aio_pika.connect(
                    self.rabbitmq_uri,
                    timeout=self.timeout_s,
                )
                channel = await connection.channel(publisher_confirms=True)
                msg = Message(
                    body=body,
                    content_type="application/json",
                    delivery_mode=DeliveryMode.PERSISTENT,
                )
                await asyncio.wait_for(
                    channel.default_exchange.publish(msg, routing_key=SYSTEM_STATE_STREAM),
                    timeout=self.timeout_s,
                )
                logger.info("Published indexed state to system.state stream")
                return
            except asyncio.CancelledError:
                raise
            except Exception as exc:
                logger.warning(
                    "Failed to publish indexed state, retrying with backoff",
                    extra={"backoff_s": backoff, "error": str(exc)},
                )
                try:
                    await asyncio.wait_for(stop_event.wait(), timeout=backoff)
                except asyncio.TimeoutError:
                    pass
                backoff = min(self.max_backoff_s, backoff * 2.0)
            finally:
                if connection is not None and not connection.is_closed:
                    try:
                        await connection.close()
                    except Exception:
                        pass
