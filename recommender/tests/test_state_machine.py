"""Tests for Cold Start, Warm Start, resilience, logging, and review.stored validation."""

from __future__ import annotations

import json
import logging
from pathlib import Path

import pytest

from app.config import Settings
from app.data.validation import DatasetBundle
from app.engine.hybrid import HybridRecommender
from app.engine.storage import ARRAYS_FILE, MANIFEST_FILE, has_valid_model, save_model
from app.logging_config import configure_logging
from app.messaging.review_consumer import parse_review_stored_message
from app.messaging.state_machine import RecommenderCoordinator
from tests.test_engine import _sample_bundle


class _FakeCatalogClient:
    def __init__(self, bundles: list[DatasetBundle]) -> None:
        self.bundles = bundles
        self.calls = 0

    async def fetch_dataset(self, stop_event=None) -> DatasetBundle:
        idx = min(self.calls, len(self.bundles) - 1)
        self.calls += 1
        return self.bundles[idx]


class _FakeStateClient:
    def __init__(self) -> None:
        self.published = 0

    async def publish_indexed_with_retry(self, stop_event) -> None:
        self.published += 1


@pytest.mark.asyncio
async def test_cold_start_trains_saves_and_publishes_indexed(tmp_path: Path) -> None:
    cfg = Settings(model_dir=tmp_path, als_factors=4, als_iters=4, enable_review_consumer=False)
    catalog = _FakeCatalogClient([_sample_bundle()])
    state_client = _FakeStateClient()
    coord = RecommenderCoordinator(
        settings=cfg,
        catalog_client=catalog,
        state_client=state_client,
        settle_cold_s=0.05,
        settle_warm_s=0.05,
    )

    await coord.handle_state("curation_started", message_id="m1")
    assert coord.engine is None
    assert state_client.published == 0

    await coord.handle_state("curation_finished", message_id="m2")
    # Regressive transition curation_finished -> curation_started must be ignored
    await coord.handle_state("curation_started", message_id="m_regress")
    assert coord.state == "curation_finished"

    assert coord._activation_task is not None
    await coord._activation_task

    assert coord.engine is not None
    assert coord.state == "indexed"
    assert catalog.calls == 1
    assert state_client.published == 1
    assert has_valid_model(tmp_path)

    # Replayed messages after reconnect must never regress from 'indexed' or duplicate publish
    await coord.handle_state("curation_started", message_id="m1")  # duplicate message_id
    await coord.handle_state("curation_started", message_id="m3")  # new message_id replayed
    await coord.handle_state("curation_finished", message_id="m4")
    assert coord.state == "indexed"
    assert state_client.published == 1


@pytest.mark.asyncio
async def test_warm_start_loads_volume_and_never_publishes(tmp_path: Path) -> None:
    cfg = Settings(model_dir=tmp_path, als_factors=4, als_iters=4, enable_review_consumer=False)
    pre_engine = HybridRecommender.fit(_sample_bundle(), cfg)
    save_model(pre_engine, tmp_path)

    catalog = _FakeCatalogClient([_sample_bundle()])
    state_client = _FakeStateClient()
    coord = RecommenderCoordinator(
        settings=cfg,
        catalog_client=catalog,
        state_client=state_client,
        settle_cold_s=0.05,
        settle_warm_s=0.05,
    )

    # Replay from stream 'first': curation_started -> curation_finished -> indexed
    await coord.handle_state("curation_started", message_id="m1")
    await coord.handle_state("curation_finished", message_id="m2")
    await coord.handle_state("indexed", message_id="m3")
    assert coord._activation_task is not None
    await coord._activation_task

    assert coord.engine is not None
    assert coord.state == "indexed"
    assert catalog.calls == 0
    assert state_client.published == 0


@pytest.mark.asyncio
async def test_corrupt_artifact_falls_back_to_full_training(tmp_path: Path) -> None:
    cfg = Settings(model_dir=tmp_path, als_factors=4, als_iters=4, enable_review_consumer=False)
    pre_engine = HybridRecommender.fit(_sample_bundle(), cfg)
    save_model(pre_engine, tmp_path)
    # Corrupt arrays file while keeping manifest.json valid
    (tmp_path / ARRAYS_FILE).write_bytes(b"corrupted-zip-bytes")
    assert (tmp_path / MANIFEST_FILE).is_file()

    catalog = _FakeCatalogClient([_sample_bundle()])
    state_client = _FakeStateClient()
    coord = RecommenderCoordinator(
        settings=cfg,
        catalog_client=catalog,
        state_client=state_client,
        settle_cold_s=0.05,
        settle_warm_s=0.05,
    )

    await coord.handle_state("curation_finished", message_id="m1")
    assert coord._activation_task is not None
    await coord._activation_task

    assert coord.engine is not None
    assert coord.state == "indexed"
    assert catalog.calls == 1
    assert state_client.published == 1


@pytest.mark.asyncio
async def test_empty_catalog_retries_before_publishing_indexed(tmp_path: Path) -> None:
    cfg = Settings(
        model_dir=tmp_path,
        als_factors=4,
        als_iters=4,
        enable_review_consumer=False,
        retry_max_backoff_s=1.0,
    )
    empty_bundle = DatasetBundle(movies=[], ratings=[])
    catalog = _FakeCatalogClient([empty_bundle, _sample_bundle()])
    state_client = _FakeStateClient()
    coord = RecommenderCoordinator(
        settings=cfg,
        catalog_client=catalog,
        state_client=state_client,
        settle_cold_s=0.02,
        settle_warm_s=0.02,
    )

    await coord.handle_state("curation_finished", message_id="m1")
    assert coord._activation_task is not None
    await coord._activation_task

    assert catalog.calls == 2
    assert coord.engine is not None
    assert coord.state == "indexed"
    assert state_client.published == 1


def test_parse_review_stored_message_strict_validation() -> None:
    def _encode(overrides: dict) -> bytes:
        base = {
            "message_id": "11111111-1111-1111-1111-111111111111",
            "schema_version": 1,
            "emitted_by": "catalog-api",
            "emitted_at": "2026-12-01T14:03:22Z",
            "movie_id": "573a13a4f29313caabd10527",
            "user_id": "usr_0042",
            "rating": 5,
            "date": "2026-12-01T14:03:20Z",
        }
        base.update(overrides)
        return json.dumps(base).encode("utf-8")

    uid, mid, rating, ts = parse_review_stored_message(_encode({}))
    assert uid == "usr_0042"
    assert mid == "573a13a4f29313caabd10527"
    assert rating == 5
    assert ts is not None

    for bad_payload in [
        b"{bad json",
        _encode({"schema_version": 2}),
        _encode({"schema_version": True}),
        _encode({"movie_id": "573A13A4F29313CAABD10527"}),  # uppercase rejected to DLQ
        _encode({"movie_id": " 573a13a4f29313caabd10527 "}),
        _encode({"user_id": "usr_0000"}),
        _encode({"user_id": "usr_2001"}),
        _encode({"rating": 6}),
        _encode({"rating": True}),
    ]:
        with pytest.raises(ValueError):
            parse_review_stored_message(bad_payload)


def test_uvicorn_loggers_emit_contract_json(capsys: pytest.CaptureFixture[str]) -> None:
    configure_logging(level="info", service_name="recommender")
    logging.getLogger("uvicorn.error").info("Application startup complete.")
    captured = capsys.readouterr()
    assert captured.err == ""
    lines = [line for line in captured.out.strip().splitlines() if line]
    assert len(lines) == 1
    event = json.loads(lines[0])
    assert event["service"] == "recommender"
    assert event["level"] == "info"
    assert event["msg"] == "Application startup complete."
    assert event["ts"].endswith("Z")
