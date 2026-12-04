"""Streaming NDJSON export client for catalog-api with timeout and exponential backoff."""

from __future__ import annotations

import asyncio
import json
import logging
from typing import Any

import httpx

from app.data.validation import (
    DatasetBundle,
    MovieRecord,
    RatingRecord,
    assemble_dataset,
)

logger = logging.getLogger(__name__)


class CatalogClient:
    """Streams /v1/export/movies and /v1/export/ratings from catalog-api."""

    def __init__(
        self,
        base_url: str,
        timeout_s: float = 120.0,
        max_backoff_s: float = 30.0,
    ) -> None:
        self.base_url = base_url.rstrip("/")
        self.timeout_s = timeout_s
        self.max_backoff_s = max_backoff_s

    async def _stream_ndjson(self, path: str, stop_event: asyncio.Event | None = None) -> list[dict[str, Any]]:
        url = f"{self.base_url}{path}"
        backoff = 1.0
        attempt = 0

        while True:
            if stop_event and stop_event.is_set():
                raise asyncio.CancelledError()
            attempt += 1
            records: list[dict[str, Any]] = []
            try:
                timeout = httpx.Timeout(self.timeout_s, connect=min(10.0, self.timeout_s))
                async with httpx.AsyncClient(timeout=timeout) as client:
                    async with client.stream("GET", url) as response:
                        if response.status_code == 503 or response.status_code >= 500:
                            raise httpx.HTTPStatusError(
                                f"Transient HTTP {response.status_code}",
                                request=response.request,
                                response=response,
                            )
                        response.raise_for_status()
                        async for line in response.aiter_lines():
                            text = line.strip()
                            if not text:
                                continue
                            try:
                                parsed = json.loads(text)
                            except json.JSONDecodeError:
                                logger.warning("Skipping malformed NDJSON line", extra={"path": path})
                                continue
                            if isinstance(parsed, dict):
                                records.append(parsed)
                logger.info(
                    "Export stream completed",
                    extra={"path": path, "lines": len(records), "attempt": attempt},
                )
                return records
            except asyncio.CancelledError:
                raise
            except (httpx.HTTPError, httpx.TimeoutException) as exc:
                logger.warning(
                    "Export request failed, retrying with backoff",
                    extra={
                        "path": path,
                        "attempt": attempt,
                        "backoff_s": backoff,
                        "error": str(exc),
                    },
                )
                await asyncio.sleep(backoff)
                backoff = min(self.max_backoff_s, backoff * 2.0)

    async def fetch_dataset(self, stop_event: asyncio.Event | None = None) -> DatasetBundle:
        """Fetch and defensively assemble movies and ratings from catalog-api."""
        raw_movies = await self._stream_ndjson("/v1/export/movies", stop_event=stop_event)
        raw_ratings = await self._stream_ndjson("/v1/export/ratings", stop_event=stop_event)
        return assemble_dataset(raw_movies, raw_ratings)
