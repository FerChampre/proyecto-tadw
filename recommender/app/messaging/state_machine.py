"""Lifecycle coordinator implementing Cold Start, Warm Start, and standalone dev mode."""

from __future__ import annotations

import asyncio
import logging
import time
from pathlib import Path

from app.config import Settings
from app.data.catalog_client import CatalogClient
from app.data.local_loader import load_local_dataset
from app.engine.hybrid import HybridRecommender
from app.engine.storage import has_valid_model, load_model, save_model
from app.messaging.rabbitmq import SystemStateClient
from app.messaging.review_consumer import ReviewUpdatesConsumer

logger = logging.getLogger(__name__)

_STATE_ORDER: dict[str, int] = {
    "initializing": 0,
    "curation_started": 1,
    "curation_finished": 2,
    "indexed": 3,
}


class RecommenderCoordinator:
    """Coordinates system.state, model training/loading, atomic persistence, and review updates."""

    def __init__(
        self,
        settings: Settings,
        catalog_client: CatalogClient | None = None,
        state_client: SystemStateClient | None = None,
        review_consumer: ReviewUpdatesConsumer | None = None,
        settle_cold_s: float = 0.5,
        settle_warm_s: float = 0.5,
    ) -> None:
        self.settings = settings
        self.catalog_client = catalog_client or CatalogClient(
            base_url=settings.catalog_api_url,
            timeout_s=settings.catalog_api_timeout_s,
            max_backoff_s=settings.retry_max_backoff_s,
        )
        self.state_client = state_client or SystemStateClient(
            rabbitmq_uri=settings.rabbitmq_uri,
            timeout_s=settings.rabbitmq_timeout_s,
            max_backoff_s=settings.retry_max_backoff_s,
            service_name=settings.service_name,
        )
        self.review_consumer = review_consumer or ReviewUpdatesConsumer(
            rabbitmq_uri=settings.rabbitmq_uri,
            engine_provider=lambda: self.engine,
            timeout_s=settings.rabbitmq_timeout_s,
            max_backoff_s=settings.retry_max_backoff_s,
            model_dir=settings.model_dir,
        )
        self.settle_cold_s = settle_cold_s
        self.settle_warm_s = settle_warm_s

        self.state: str = "initializing"
        self.engine: HybridRecommender | None = None
        self._indexed_published: bool = False
        self._seen_message_ids: set[str] = set()
        self._last_state_ts: float = 0.0
        self._stop_event = asyncio.Event()
        self._init_lock = asyncio.Lock()
        self._tasks: list[asyncio.Task[None]] = []
        self._activation_task: asyncio.Task[None] | None = None
        self._review_started: bool = False

    async def start(self) -> None:
        """Start lifecycle orchestration in background tasks."""
        self._stop_event.clear()
        if self.settings.local_dev_mode:
            logger.info("Starting recommender in LOCAL_DEV_MODE (RabbitMQ disabled)")
            self._tasks.append(asyncio.create_task(self._run_local_dev()))
            return

        self._tasks.append(
            asyncio.create_task(
                self.state_client.consume_forever(
                    on_state=self.handle_state,
                    stop_event=self._stop_event,
                )
            )
        )

    async def stop(self) -> None:
        """Stop all background tasks cleanly."""
        self._stop_event.set()
        tasks = list(self._tasks)
        if self._activation_task is not None:
            tasks.append(self._activation_task)
        for task in tasks:
            task.cancel()
        if tasks:
            await asyncio.gather(*tasks, return_exceptions=True)
        self._tasks.clear()
        self._activation_task = None

    async def handle_state(self, new_state: str, message_id: str | None = None) -> None:
        """Idempotent monotonic reaction to system.state stream messages."""
        self._last_state_ts = time.monotonic()

        if message_id:
            if message_id in self._seen_message_ids:
                return
            self._seen_message_ids.add(message_id)

        # Strictly monotonic transitions: never regress (e.g. curation_finished -> curation_started
        # or indexed -> anything earlier) per 02-maquina-de-estados.md §3.
        if _STATE_ORDER.get(new_state, -1) < _STATE_ORDER.get(self.state, 0):
            return

        if new_state == "indexed":
            self._indexed_published = True

        if self.state != new_state:
            logger.info("System state updated", extra={"prev_state": self.state, "state": new_state})
        self.state = new_state

        if new_state in {"curation_finished", "indexed"}:
            if self._activation_task is None or self._activation_task.done():
                self._activation_task = asyncio.create_task(self._ensure_ready_and_publish())

    async def _wait_stream_settle(self) -> None:
        """Resettable debounce so Warm Start replay sees tail 'indexed' before publishing."""
        while not self._stop_event.is_set() and self.state != "indexed":
            target = (
                self.settle_warm_s
                if has_valid_model(self.settings.model_dir)
                else self.settle_cold_s
            )
            elapsed = time.monotonic() - self._last_state_ts
            remaining = target - elapsed
            if remaining <= 0:
                return
            try:
                await asyncio.wait_for(self._stop_event.wait(), timeout=remaining)
                return
            except asyncio.TimeoutError:
                continue

    async def _ensure_ready_and_publish(self) -> None:
        """Wait for stream replay settle, load/train model with backoff, and publish indexed."""
        await self._wait_stream_settle()
        if self._stop_event.is_set():
            return
        if self.state not in {"curation_finished", "indexed"}:
            return

        backoff = 1.0
        while not self._stop_event.is_set():
            try:
                async with self._init_lock:
                    if self.state not in {"curation_finished", "indexed"}:
                        return

                    if self.engine is None:
                        if has_valid_model(self.settings.model_dir):
                            try:
                                self.engine = await asyncio.to_thread(
                                    load_model,
                                    self.settings.model_dir,
                                    self.settings.min_user_ratings,
                                    self.settings.hybrid_collab_weight,
                                )
                            except Exception as exc:
                                logger.error(
                                    "Persisted model is corrupt, falling back to full training",
                                    extra={"model_dir": str(self.settings.model_dir), "error": str(exc)},
                                )

                        if self.engine is None:
                            dataset = await self.catalog_client.fetch_dataset(stop_event=self._stop_event)
                            if not dataset.movies:
                                raise RuntimeError("Catalog export returned zero movies")
                            engine = await asyncio.to_thread(HybridRecommender.fit, dataset, self.settings)
                            await asyncio.to_thread(save_model, engine, self.settings.model_dir)
                            self.engine = engine

                    if self.state == "curation_finished" and not self._indexed_published:
                        await self.state_client.publish_indexed_with_retry(self._stop_event)
                        self._indexed_published = True
                        self.state = "indexed"

                    if (
                        self.settings.enable_review_consumer
                        and not self._review_started
                        and not self.settings.local_dev_mode
                    ):
                        self._review_started = True
                        self._tasks.append(
                            asyncio.create_task(self.review_consumer.consume_forever(self._stop_event))
                        )
                    return
            except asyncio.CancelledError:
                raise
            except Exception as exc:
                logger.error(
                    "Recommender activation failed, retrying with backoff",
                    extra={"backoff_s": backoff, "error": str(exc)},
                )
                try:
                    await asyncio.wait_for(self._stop_event.wait(), timeout=backoff)
                except asyncio.TimeoutError:
                    pass
                backoff = min(self.settings.retry_max_backoff_s, backoff * 2.0)

    def _resolve_local_data_dir(self) -> Path:
        if self.settings.local_data_dir is not None:
            return self.settings.local_data_dir
        for candidate in (Path("/app/dataset"), Path("dataset/dataset"), Path("../dataset/dataset")):
            if candidate.is_dir():
                return candidate
        raise FileNotFoundError(
            "LOCAL_DEV_MODE=true requires LOCAL_DATA_DIR pointing to directory with movies and reviews files"
        )

    async def _run_local_dev(self) -> None:
        """Standalone local mode: load persisted model or train from LOCAL_DATA_DIR."""
        async with self._init_lock:
            if has_valid_model(self.settings.model_dir):
                try:
                    self.engine = await asyncio.to_thread(
                        load_model,
                        self.settings.model_dir,
                        self.settings.min_user_ratings,
                        self.settings.hybrid_collab_weight,
                    )
                except Exception as exc:
                    logger.error(
                        "Persisted model is corrupt in LOCAL_DEV_MODE, rebuilding",
                        extra={"error": str(exc)},
                    )
            if self.engine is None:
                try:
                    data_dir = self._resolve_local_data_dir()
                    dataset = await asyncio.to_thread(load_local_dataset, data_dir)
                    engine = await asyncio.to_thread(HybridRecommender.fit, dataset, self.settings)
                    await asyncio.to_thread(save_model, engine, self.settings.model_dir)
                    self.engine = engine
                except Exception as exc:
                    logger.error(
                        "Failed to build model in LOCAL_DEV_MODE",
                        extra={"error": str(exc)},
                    )
                    return
            self.state = "indexed"
            logger.info("Recommender ready in LOCAL_DEV_MODE")
