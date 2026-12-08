"""HTTP contract tests for recommender endpoints and error envelopes."""

from __future__ import annotations

from pathlib import Path

from fastapi.testclient import TestClient

from app.config import Settings
from app.engine.hybrid import HybridRecommender
from app.main import create_app
from app.messaging.state_machine import RecommenderCoordinator
from tests.test_engine import _sample_bundle


def test_not_ready_returns_503_while_health_returns_200(tmp_path: Path) -> None:
    cfg = Settings(model_dir=tmp_path)
    coord = RecommenderCoordinator(settings=cfg)
    coord.state = "curation_started"
    app = create_app(settings=cfg, coordinator=coord, start_coordinator=False)
    with TestClient(app) as client:
        health = client.get("/health")
        assert health.status_code == 200
        assert health.json() == {"status": "ok"}

        resp_user = client.get("/v1/users/usr_0001/recommendations")
        assert resp_user.status_code == 503
        assert "Retry-After" in resp_user.headers
        assert resp_user.json()["error"]["code"] == "not_ready"
        assert resp_user.json()["error"]["details"]["state"] == "curation_started"

        resp_sim = client.get(f"/v1/movies/{1:024x}/similar")
        assert resp_sim.status_code == 503
        assert resp_sim.json()["error"]["code"] == "not_ready"


def test_ready_endpoints_and_validation_errors(tmp_path: Path) -> None:
    cfg = Settings(model_dir=tmp_path, min_user_ratings=5, als_factors=4, als_iters=6)
    coord = RecommenderCoordinator(settings=cfg)
    coord.state = "indexed"
    coord.engine = HybridRecommender.fit(_sample_bundle(), cfg)
    app = create_app(settings=cfg, coordinator=coord, start_coordinator=False)
    with TestClient(app) as client:
        # Valid personalized recommendations
        r1 = client.get("/v1/users/usr_0001/recommendations?limit=2")
        assert r1.status_code == 200
        body1 = r1.json()
        assert body1["strategy"] == "personalized"
        assert len(body1["items"]) == 2
        assert set(body1["items"][0].keys()) == {"movie_id", "score"}

        # Unknown user never 404s -> popular_fallback
        r_unknown = client.get("/v1/users/usr_9999/recommendations?limit=3")
        assert r_unknown.status_code == 200
        assert r_unknown.json()["strategy"] == "popular_fallback"
        assert len(r_unknown.json()["items"]) == 3

        # Invalid limit -> 400 invalid_request (NOT 422)
        r_bad_limit = client.get("/v1/users/usr_0001/recommendations?limit=51")
        assert r_bad_limit.status_code == 400
        assert r_bad_limit.json()["error"]["code"] == "invalid_request"

        # Valid similar movies
        r_sim = client.get(f"/v1/movies/{1:024x}/similar?limit=3")
        assert r_sim.status_code == 200
        assert len(r_sim.json()["items"]) == 3

        # Invalid movie_id format -> 400 invalid_request
        r_bad_id = client.get("/v1/movies/not-hex-id/similar")
        assert r_bad_id.status_code == 400
        assert r_bad_id.json()["error"]["code"] == "invalid_request"

        # Valid hex format but missing movie -> 404 not_found
        r_missing = client.get(f"/v1/movies/{99999:024x}/similar")
        assert r_missing.status_code == 404
        assert r_missing.json()["error"]["code"] == "not_found"


def test_search_endpoint_and_error_contracts(tmp_path: Path) -> None:
    cfg = Settings(model_dir=tmp_path, min_user_ratings=5, als_factors=4, als_iters=8)
    coord = RecommenderCoordinator(settings=cfg)
    coord.state = "indexing"
    coord.engine = None
    unready_app = create_app(settings=cfg, coordinator=coord, start_coordinator=False)
    with TestClient(unready_app) as client:
        r_503 = client.get("/v1/search?q=dream")
        assert r_503.status_code == 503
        assert r_503.json()["error"]["code"] == "not_ready"
        assert r_503.headers.get("Retry-After") == "5"

    coord.state = "indexed"
    coord.engine = HybridRecommender.fit(_sample_bundle(), cfg)
    app = create_app(settings=cfg, coordinator=coord, start_coordinator=False)
    with TestClient(app) as client:
        r_ok = client.get("/v1/search?q=inception&genre=Sci-Fi&year_from=2000&year_to=2010&limit=5")
        assert r_ok.status_code == 200
        items = r_ok.json()["items"]
        assert len(items) == 1
        assert items[0]["movie_id"] == f"{1:024x}"

        # Empty query + no filters -> 400 invalid_request
        r_empty = client.get("/v1/search")
        assert r_empty.status_code == 400
        assert r_empty.json()["error"]["code"] == "invalid_request"

        # Invalid genre (including removed Reality-TV) -> 400 invalid_request
        r_bad_genre = client.get("/v1/search?genre=NotAGenre")
        assert r_bad_genre.status_code == 400
        assert r_bad_genre.json()["error"]["code"] == "invalid_request"

        r_reality = client.get("/v1/search?genre=Reality-TV")
        assert r_reality.status_code == 400
        assert r_reality.json()["error"]["code"] == "invalid_request"

        # Year bounds: 1870 accepted, 1869 rejected
        r_year_ok = client.get("/v1/search?year_from=1870&year_to=2010")
        assert r_year_ok.status_code == 200
        r_year_bad = client.get("/v1/search?year_from=1869")
        assert r_year_bad.status_code == 400
        assert r_year_bad.json()["error"]["code"] == "invalid_request"

        # Inverted year range -> 400 invalid_request
        r_bad_years = client.get("/v1/search?year_from=2020&year_to=2010")
        assert r_bad_years.status_code == 400
        assert r_bad_years.json()["error"]["code"] == "invalid_request"

        # Out-of-bounds limit -> 400 invalid_request
        r_bad_limit = client.get("/v1/search?q=dream&limit=51")
        assert r_bad_limit.status_code == 400
        assert r_bad_limit.json()["error"]["code"] == "invalid_request"
