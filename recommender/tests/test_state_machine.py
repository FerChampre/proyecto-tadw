"""Tests for Cold Start, Warm Start, and review.stored message parsing."""

from __future__ import annotations

import asyncio
import json
from pathlib import Path

import pytest

from app.config import Settings
from app.engine.hybrid import HybridRecommender
from app.engine.storage import has_valid_model, save_model
from app.messaging.review_consumer import parse_review_stored_message
from app.messaging.state_machine import RecommenderCoordinator
from tests.test_engine import _sample_bundle


class _FakeCatalogClient:
    def __init__(self, bundle) -> None:
        self.bundle = bundle
        self.calls = 0

    async def fetch_dataset(self, stop_event=None):
        self.calls += 1
        return self.bundle


class _FakeStateClient:
    def __init__(self) -> None:
        self.published = 0

    async def publish_indexed_with_retry(self, stop_event) -> None:
        self.published += 1


@pytest.mark.asyncio
async def test_cold_start_trains_saves_and_publishes_indexed(tmp_path: Path) -> None:
    cfg = Settings(model_dir=tmp_path, als_factors=4, als_iters=4, enable_review_consumer=False)
    catalog = _FakeCatalogClient(_sample_bundle())
    state_client = _FakeStateClient()
    coord = RecommenderCoordinator(settings=cfg, catalog_client=catalog, state_client=state_client)

    await coord.handle_state("curation_started")
    assert coord.engine is None
    assert state_client.published == 0

    await coord.handle_state("curation_finished")
    assert coord._activation_task is not None
    await coord._activation_task

    assert coord.engine is not None
    assert coord.state == "indexed"
    assert catalog.calls == 1
    assert state_client.published == 1
    assert has_valid_model(tmp_path)


@pytest.mark.asyncio
async def test_warm_start_loads_volume_and_never_publishes(tmp_path: Path) -> None:
    cfg = Settings(model_dir=tmp_path, als_factors=4, als_iters=4, enable_review_consumer=False)
    pre_engine = HybridRecommender.fit(_sample_bundle(), cfg)
    save_model(pre_engine, tmp_path)

    catalog = _FakeCatalogClient(_sample_bundle())
    state_client = _FakeStateClient()
    coord = RecommenderCoordinator(settings=cfg, catalog_client=catalog, state_client=state_client)

    # Replay from stream 'first': curation_started -> curation_finished -> indexed
    await coord.handle_state("curation_started")
    await coord.handle_state("curation_finished")
    await coord.handle_state("indexed")
    assert coord._activation_task is not None
    await coord._activation_task

    assert coord.engine is not None
    assert coord.state == "indexed"
    assert catalog.calls == 0
    assert state_client.published == 0


def test_parse_review_stored_message_validation() -> None:
    valid_body = json.dumps(
        {
            "message_id": "11111111-1111-1111-1111-111111111111",
            "schema_version": 1,
            "emitted_by": "catalog-api",
            "emitted_at": "2026-12-01T14:03:22Z",
            "movie_id": "573a13a4f29313caabd10527",
            "user_id": "usr_0042",
            "rating": 5,
            "date": "2026-12-01T14:03:20Z",
        }
    ).encode("utf-8")
    uid, mid, rating, ts = parse_review_stored_message(valid_body)
    assert uid == "usr_0042"
    assert mid == "573a13a4f29313caabd10527"
    assert rating == 5
    assert ts is not None

    with pytest.raises(ValueError):
        parse_review_stored_message(b"{bad json")

    with pytest.raises(ValueError):
        parse_review_stored_message(json.dumps({"schema_version": 2}).encode("utf-8"))

    with pytest.raises(ValueError):
        parse_review_stored_message(
            json.dumps(
                {
                    "schema_version": 1,
                    "movie_id": "573a13a4f29313caabd10527",
                    "user_id": "usr_0042",
                    "rating": 6,
                    "date": "2026-12-01T14:03:20Z",
                }
            ).encode("utf-8")
        )
