"""Unit tests for baseline, content TF-IDF, explicit ALS, fold-in, and persistence."""

from __future__ import annotations

import json
import time
from pathlib import Path

from scipy.sparse import csc_matrix

from app.config import Settings
from app.data.validation import DatasetBundle, MovieRecord, RatingRecord
from app.engine.hybrid import HybridRecommender
from app.engine.storage import (
    ONLINE_REVIEWS_FILE,
    append_online_review,
    has_valid_model,
    load_model,
    save_model,
)


def _make_movie(idx: int, genres: tuple[str, ...], director: str, plot: str, rating: float, votes: int) -> MovieRecord:
    return MovieRecord(
        id=f"{idx:024x}",
        title=f"Movie {idx}",
        year=2000 + (idx % 20),
        genres=genres,
        directors=(director,),
        cast=(f"Actor {idx % 5}", "Shared Star"),
        writers=(f"Writer {idx % 3}",),
        countries=("USA",),
        languages=("English",),
        plot=plot,
        imdb_rating=rating,
        imdb_votes=votes,
        media_type="movie",
    )


def _sample_bundle() -> DatasetBundle:
    movies = [
        _make_movie(1, ("Sci-Fi", "Action"), "Christopher Nolan", "dream heist mind inception", 8.8, 200000),
        _make_movie(2, ("Sci-Fi", "Action"), "Christopher Nolan", "space wormhole dream time", 8.6, 180000),
        _make_movie(3, ("Sci-Fi", "Thriller"), "Denis Villeneuve", "alien language time vision", 7.9, 120000),
        _make_movie(4, ("Comedy", "Romance"), "Nora Ephron", "bookstore love coffee city", 6.7, 45000),
        _make_movie(5, ("Comedy", "Romance"), "Nancy Meyers", "holiday house romance comedy", 6.5, 40000),
        _make_movie(6, ("Horror", "Mystery"), "James Wan", "haunted house ghost family", 7.5, 90000),
        _make_movie(7, ("Drama",), "Drama Dir", "quiet family drama story", 7.2, 30000),
        _make_movie(8, ("Animation", "Adventure"), "Pete Docter", "balloons house adventure sky", 8.2, 150000),
    ]
    ratings: list[RatingRecord] = []
    # usr_0001 has 5 ratings (personalized threshold = 5)
    for m_idx, rat in [(1, 5), (2, 5), (3, 4), (4, 1), (5, 2)]:
        ratings.append(RatingRecord("usr_0001", f"{m_idx:024x}", rat, 1700000000.0))
    # usr_0002 has 2 ratings (cold start -> popular_fallback)
    for m_idx, rat in [(8, 5), (6, 4)]:
        ratings.append(RatingRecord("usr_0002", f"{m_idx:024x}", rat, 1700000000.0))
    # Extra users so ALS has dense signals
    for u in range(3, 12):
        for m_idx in range(1, 9):
            rat = 5 if m_idx <= 3 else 2
            ratings.append(RatingRecord(f"usr_{u:04d}", f"{m_idx:024x}", rat, 1700000000.0))

    return DatasetBundle(movies=movies, ratings=ratings)


def test_hybrid_recommendations_similar_persistence_and_fold_in(tmp_path: Path) -> None:
    cfg = Settings(model_dir=tmp_path, min_user_ratings=5, als_factors=4, als_iters=8)
    bundle = _sample_bundle()
    engine = HybridRecommender.fit(bundle, cfg)

    # 1. Similar movies for movie 1 (Nolan Sci-Fi) should rank movie 2 (Nolan Sci-Fi) first
    sim = engine.similar_movies(f"{1:024x}", limit=3)
    assert sim is not None
    assert len(sim) == 3
    assert sim[0][0] == f"{2:024x}"
    assert all(mid != f"{1:024x}" for mid, _ in sim)

    # 2. Personalized user excludes seen movies
    strat1, recs1 = engine.recommend_for_user("usr_0001", limit=10)
    assert strat1 == "personalized"
    rec_ids1 = {mid for mid, _ in recs1}
    assert rec_ids1 == {f"{6:024x}", f"{7:024x}", f"{8:024x}"}

    # 3. Cold-start user falls back to popular_fallback and excludes seen movies (8 and 6)
    strat2, recs2 = engine.recommend_for_user("usr_0002", limit=3)
    assert strat2 == "popular_fallback"
    rec_ids2 = [mid for mid, _ in recs2]
    assert f"{8:024x}" not in rec_ids2
    assert f"{6:024x}" not in rec_ids2
    assert rec_ids2[0] == f"{1:024x}"  # Highest IMDb weighted rating among unseen

    # 4. Atomic save + warm start load
    save_model(engine, tmp_path)
    assert has_valid_model(tmp_path)
    loaded = load_model(tmp_path, min_user_ratings=5)
    assert loaded.similar_movies(f"{1:024x}", limit=3)[0][0] == f"{2:024x}"

    # 5. Idempotent apply_review with fold-in
    # Older timestamp should be ignored
    assert loaded.apply_review("usr_0002", f"{8:024x}", 1, 1600000000.0) is False
    # Add 3 new ratings to cross MIN_USER_RATINGS=5 threshold -> transitions to personalized
    assert loaded.apply_review("usr_0002", f"{1:024x}", 5, 1700000100.0) is True
    assert loaded.apply_review("usr_0002", f"{2:024x}", 5, 1700000200.0) is True
    assert loaded.apply_review("usr_0002", f"{3:024x}", 4, 1700000300.0) is True

    strat2_after, recs2_after = loaded.recommend_for_user("usr_0002", limit=10)
    assert strat2_after == "personalized"
    assert {mid for mid, _ in recs2_after} == {f"{4:024x}", f"{5:024x}", f"{7:024x}"}

    # 6. Persisted online reviews survive Warm Start load_model()
    append_online_review(tmp_path, "usr_0002", f"{1:024x}", 5, 1700000100.0)
    append_online_review(tmp_path, "usr_0002", f"{2:024x}", 5, 1700000200.0)
    append_online_review(tmp_path, "usr_0002", f"{3:024x}", 4, 1700000300.0)
    assert (tmp_path / ONLINE_REVIEWS_FILE).is_file()

    warm_reloaded = load_model(tmp_path, min_user_ratings=5)
    strat2_warm, recs2_warm = warm_reloaded.recommend_for_user("usr_0002", limit=10)
    assert strat2_warm == "personalized"
    assert {mid for mid, _ in recs2_warm} == {f"{4:024x}", f"{5:024x}", f"{7:024x}"}

    # Full save_model supersedes and clears stale online_reviews.ndjson
    save_model(warm_reloaded, tmp_path)
    assert not (tmp_path / ONLINE_REVIEWS_FILE).exists()


def test_search_index_ranking_filters_latency_and_v2_persistence(tmp_path: Path) -> None:
    cfg = Settings(model_dir=tmp_path, min_user_ratings=5, als_factors=4, als_iters=8)
    bundle = _sample_bundle()
    engine = HybridRecommender.fit(bundle, cfg)

    # 1. Text relevance: "christopher nolan dream" ranks Nolan movies top-2, "inception heist" ranks movie 1 first
    hits = engine.search_movies(query="christopher nolan dream", limit=5)
    assert len(hits) >= 2
    assert {hits[0][0], hits[1][0]} == {f"{1:024x}", f"{2:024x}"}
    assert engine.search_movies(query="inception heist", limit=2)[0][0] == f"{1:024x}"

    # 2. Structured genre & year range filters without query text
    scifi_2002_plus = engine.search_movies(query="", genre="Sci-Fi", year_from=2002, year_to=2003, limit=5)
    assert {mid for mid, _ in scifi_2002_plus} == {f"{2:024x}", f"{3:024x}"}

    # 3. Unknown term returns empty list
    assert engine.search_movies(query="nonexistent_token_xyz", limit=5) == []

    # 4. Persistence v2 round-trip preserves search index without pickle
    save_model(engine, tmp_path)
    assert has_valid_model(tmp_path)
    loaded = load_model(tmp_path, min_user_ratings=5)
    assert loaded.search_movies(query="alien language", limit=2)[0][0] == f"{3:024x}"

    # 5. Latency budget (< 50 ms on in-memory search)
    t0 = time.perf_counter()
    loaded.search_movies(query="dream mind heist", genre="Sci-Fi", year_from=2000, year_to=2020, limit=8)
    elapsed_ms = (time.perf_counter() - t0) * 1000.0
    assert elapsed_ms < 50.0

    # 6. v1 manifest triggers invalidation so search index is rebuilt
    manifest_path = tmp_path / "manifest.json"
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    manifest["schema_version"] = 1
    manifest_path.write_text(json.dumps(manifest), encoding="utf-8")
    assert has_valid_model(tmp_path) is False

    # 7. SearchIndex uses CSC storage and filters English stopwords safely
    assert isinstance(loaded.content.search_index.matrix, csc_matrix)
    stop_hits = loaded.search_movies(query="the dream in mind", limit=2)
    assert stop_hits and stop_hits[0][0] == f"{1:024x}"


def test_apply_review_aborts_atomically_if_persist_fails(tmp_path: Path) -> None:
    cfg = Settings(model_dir=tmp_path, min_user_ratings=5, als_factors=4, als_iters=8)
    engine = HybridRecommender.fit(_sample_bundle(), cfg)

    def _boom() -> None:
        raise OSError("disk full")

    try:
        engine.apply_review("usr_0002", f"{1:024x}", 5, 1700000100.0, on_before_commit=_boom)
        assert False, "Expected OSError"
    except OSError:
        pass

    # In-memory state must remain untouched so a redelivery succeeds
    assert 0 not in engine.user_ratings["usr_0002"]
    assert engine.apply_review("usr_0002", f"{1:024x}", 5, 1700000100.0) is True
    assert 0 in engine.user_ratings["usr_0002"]
