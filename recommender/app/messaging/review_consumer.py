"""Idempotent consumer for optional review.stored messages (recommender.review-updates)."""

from __future__ import annotations

import asyncio
import json
import logging
from pathlib import Path
from typing import Callable

import aio_pika

from app.data.validation import OBJECT_ID_RE, is_valid_user_id, parse_timestamp
from app.engine.hybrid import HybridRecommender
from app.engine.storage import append_online_review

logger = logging.getLogger(__name__)

REVIEW_UPDATES_QUEUE = "recommender.review-updates"


def parse_review_stored_message(raw_body: bytes) -> tuple[str, str, int, float | None]:
    """Parse and validate a review.stored payload; raises ValueError on permanent errors."""
    try:
        payload = json.loads(raw_body.decode("utf-8"))
    except (UnicodeDecodeError, json.JSONDecodeError) as exc:
        raise ValueError(f"Malformed JSON: {exc}") from exc

    if not isinstance(payload, dict):
        raise ValueError("Payload must be a JSON object")

    schema_version = payload.get("schema_version")
    if type(schema_version) is not int or schema_version != 1:
        raise ValueError(f"Unsupported schema_version: {schema_version!r}")

    movie_id = payload.get("movie_id")
    if not isinstance(movie_id, str) or not OBJECT_ID_RE.match(movie_id):
        raise ValueError(f"Invalid movie_id: {movie_id!r}")

    user_id = payload.get("user_id")
    if not is_valid_user_id(user_id):
        raise ValueError(f"Invalid user_id: {user_id!r}")

    rating = payload.get("rating")
    if type(rating) is not int or not (1 <= rating <= 5):
        raise ValueError(f"Invalid rating: {rating!r}")

    if "date" not in payload or payload["date"] is None:
        raise ValueError("Missing required date field")
    ts = parse_timestamp(payload["date"])
    if ts is None:
        raise ValueError(f"Invalid date format: {payload['date']!r}")

    return user_id, movie_id, rating, ts


class ReviewUpdatesConsumer:
    """Consumes recommender.review-updates with manual ack and DLQ rejection on invalid payloads."""

    def __init__(
        self,
        rabbitmq_uri: str,
        engine_provider: Callable[[], HybridRecommender | None],
        timeout_s: float = 10.0,
        max_backoff_s: float = 30.0,
        model_dir: Path | None = None,
    ) -> None:
        self.rabbitmq_uri = rabbitmq_uri
        self.engine_provider = engine_provider
        self.timeout_s = timeout_s
        self.max_backoff_s = max_backoff_s
        self.model_dir = model_dir

    async def consume_forever(self, stop_event: asyncio.Event) -> None:
        """Consume review.stored messages until stop_event is set."""
        backoff = 1.0
        while not stop_event.is_set():
            connection: aio_pika.abc.AbstractConnection | None = None
            try:
                connection = await aio_pika.connect(
                    self.rabbitmq_uri,
                    timeout=self.timeout_s,
                )
                channel = await connection.channel()
                await channel.set_qos(prefetch_count=20)
                # Passive lookup: topology is declared solely by RabbitMQ definitions.
                queue = await channel.get_queue(REVIEW_UPDATES_QUEUE, ensure=True)

                logger.info("Consuming review updates", extra={"queue": REVIEW_UPDATES_QUEUE})
                backoff = 1.0

                async with queue.iterator(no_ack=False) as queue_iter:
                    async for message in queue_iter:
                        if stop_event.is_set():
                            break
                        # Wait in-process without nack(requeue=True) so quorum x-delivery-limit=5
                        # never dead-letters valid messages while engine initializes.
                        engine = self.engine_provider()
                        while engine is None and not stop_event.is_set():
                            await asyncio.sleep(0.25)
                            engine = self.engine_provider()
                        if stop_event.is_set() or engine is None:
                            break

                        try:
                            user_id, movie_id, rating, ts = parse_review_stored_message(message.body)
                        except ValueError as exc:
                            logger.warning(
                                "Rejecting invalid review.stored message to DLQ",
                                extra={"error": str(exc)},
                            )
                            await message.reject(requeue=False)
                            continue

                        def _persist_delta() -> None:
                            if self.model_dir is not None:
                                append_online_review(
                                    self.model_dir,
                                    user_id,
                                    movie_id,
                                    rating,
                                    ts,
                                )

                        updated = await asyncio.to_thread(
                            engine.apply_review,
                            user_id,
                            movie_id,
                            rating,
                            ts,
                            _persist_delta if self.model_dir is not None else None,
                        )
                        await message.ack()
                        logger.debug(
                            "Processed review.stored message",
                            extra={"user_id": user_id, "movie_id": movie_id, "applied": updated},
                        )
            except asyncio.CancelledError:
                raise
            except Exception as exc:
                logger.warning(
                    "Review consumer disconnected, retrying with backoff",
                    extra={"queue": REVIEW_UPDATES_QUEUE, "backoff_s": backoff, "error": str(exc)},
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
