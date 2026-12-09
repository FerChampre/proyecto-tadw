"""Atomic volume persistence and fast Warm Start loading for HybridRecommender."""

from __future__ import annotations

import json
import logging
import os
import threading
from pathlib import Path
from typing import Any

import numpy as np

from app.engine.baseline import BaselineModel
from app.engine.collaborative_model import ALSModel
from app.engine.content_model import ContentModel, SearchIndex
from app.engine.hybrid import HybridRecommender

logger = logging.getLogger(__name__)

ARTIFACT_SCHEMA_VERSION = 2
MANIFEST_FILE = "manifest.json"
META_FILE = "model_meta.json"
ARRAYS_FILE = "model_arrays.npz"
ONLINE_REVIEWS_FILE = "online_reviews.ndjson"

_ONLINE_LOG_LOCK = threading.Lock()


def _atomic_write_bytes(target: Path, data: bytes) -> None:
    tmp = target.with_name(f".{target.name}.tmp")
    with open(tmp, "wb") as fh:
        fh.write(data)
        fh.flush()
        os.fsync(fh.fileno())
    os.replace(tmp, target)


def has_valid_model(model_dir: Path) -> bool:
    """Return True if model_dir contains a complete, schema-compatible artifact."""
    manifest_path = model_dir / MANIFEST_FILE
    meta_path = model_dir / META_FILE
    arrays_path = model_dir / ARRAYS_FILE
    if not (manifest_path.is_file() and meta_path.is_file() and arrays_path.is_file()):
        return False
    try:
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        return manifest.get("schema_version") == ARTIFACT_SCHEMA_VERSION
    except (OSError, json.JSONDecodeError):
        return False


def save_model(model: HybridRecommender, model_dir: Path) -> None:
    """Persist all recommender structures atomically; manifest.json is written last."""
    model_dir.mkdir(parents=True, exist_ok=True)

    arrays_tmp = model_dir / f".{ARRAYS_FILE}.tmp"
    arrays_final = model_dir / ARRAYS_FILE

    # Pack user ratings compactly into parallel 1D arrays for fast load
    rating_user_ids: list[str] = []
    rating_counts: list[int] = []
    seen_movie_indices: list[int] = []
    seen_ratings: list[int] = []
    seen_timestamps: list[float] = []

    for uid, m_map in model.user_ratings.items():
        rating_user_ids.append(uid)
        rating_counts.append(len(m_map))
        for m_idx, (rat, ts) in m_map.items():
            seen_movie_indices.append(m_idx)
            seen_ratings.append(rat)
            seen_timestamps.append(ts if ts is not None else np.nan)

    search_index = model.content.search_index or SearchIndex.empty(len(model.movie_ids))

    with open(arrays_tmp, "wb") as fh:
        np.savez(
            fh,
            wr_norm=model.baseline.wr_norm,
            popular_order=model.baseline.popular_order,
            similar_indices=model.content.similar_indices,
            similar_scores=model.content.similar_scores,
            search_idf=search_index.idf,
            search_indptr=search_index.indptr,
            search_indices=search_index.indices,
            search_data=search_index.data,
            movie_years=search_index.movie_years,
            bu=model.als.bu,
            bi=model.als.bi,
            P=model.als.P,
            Q=model.als.Q,
            rating_counts=np.array(rating_counts, dtype=np.int32),
            seen_movie_indices=np.array(seen_movie_indices, dtype=np.int32),
            seen_ratings=np.array(seen_ratings, dtype=np.int8),
            seen_timestamps=np.array(seen_timestamps, dtype=np.float64),
        )
        fh.flush()
        os.fsync(fh.fileno())
    os.replace(arrays_tmp, arrays_final)

    meta_payload: dict[str, Any] = {
        "schema_version": ARTIFACT_SCHEMA_VERSION,
        "movie_ids": model.movie_ids,
        "user_id_to_idx": model.user_id_to_idx,
        "rating_user_ids": rating_user_ids,
        "search_vocab": search_index.vocabulary,
        "movie_genres": [list(gs) for gs in search_index.movie_genres],
        "baseline": {
            "global_mean": model.baseline.global_mean,
            "min_votes_m": model.baseline.min_votes_m,
        },
        "als": {
            "mu": model.als.mu,
            "reg_latent": model.als.reg_latent,
            "reg_bias": model.als.reg_bias,
            "bias_damping": model.als.bias_damping,
            "latent_damping": model.als.latent_damping,
        },
        "collab_weight": model.collab_weight,
    }
    _atomic_write_bytes(
        model_dir / META_FILE,
        json.dumps(meta_payload, separators=(",", ":")).encode("utf-8"),
    )

    manifest_payload = {
        "schema_version": ARTIFACT_SCHEMA_VERSION,
        "movies": len(model.movie_ids),
        "users": len(model.user_id_to_idx),
    }
    _atomic_write_bytes(
        model_dir / MANIFEST_FILE,
        json.dumps(manifest_payload, separators=(",", ":")).encode("utf-8"),
    )
    # Remove any previous incremental log superseded by this full training snapshot.
    (model_dir / ONLINE_REVIEWS_FILE).unlink(missing_ok=True)
    logger.info(
        "Model artifacts saved atomically",
        extra={"model_dir": str(model_dir), "movies": len(model.movie_ids)},
    )


def append_online_review(
    model_dir: Path,
    user_id: str,
    movie_id: str,
    rating: int,
    timestamp: float | None,
) -> None:
    """Append one applied review.stored update to disk so Warm Start preserves exclusions/fold-in."""
    model_dir.mkdir(parents=True, exist_ok=True)
    line = json.dumps(
        {
            "user_id": user_id,
            "movie_id": movie_id,
            "rating": rating,
            "timestamp": timestamp,
        },
        separators=(",", ":"),
    ) + "\n"
    log_path = model_dir / ONLINE_REVIEWS_FILE
    with _ONLINE_LOG_LOCK:
        with open(log_path, "a", encoding="utf-8") as fh:
            fh.write(line)
            fh.flush()
            os.fsync(fh.fileno())


def _replay_online_reviews(model: HybridRecommender, model_dir: Path) -> int:
    log_path = model_dir / ONLINE_REVIEWS_FILE
    if not log_path.is_file():
        return 0
    replayed = 0
    with open(log_path, "r", encoding="utf-8") as fh:
        for line in fh:
            text = line.strip()
            if not text:
                continue
            try:
                rec = json.loads(text)
                if not isinstance(rec, dict):
                    continue
                if model.apply_review(
                    user_id=str(rec["user_id"]),
                    movie_id=str(rec["movie_id"]),
                    rating=int(rec["rating"]),
                    timestamp=rec.get("timestamp"),
                ):
                    replayed += 1
            except (json.JSONDecodeError, KeyError, TypeError, ValueError) as exc:
                logger.warning(
                    "Skipping malformed line in online_reviews.ndjson",
                    extra={"error": str(exc)},
                )
    return replayed


def load_model(
    model_dir: Path,
    min_user_ratings: int = 5,
    collab_weight: float | None = None,
) -> HybridRecommender:
    """Load persisted recommender artifacts for Warm Start."""
    if not has_valid_model(model_dir):
        raise FileNotFoundError(f"No valid recommender artifact found in {model_dir}")

    meta = json.loads((model_dir / META_FILE).read_text(encoding="utf-8"))
    with np.load(model_dir / ARRAYS_FILE, allow_pickle=False) as data:
        baseline = BaselineModel(
            wr_norm=data["wr_norm"],
            popular_order=data["popular_order"],
            global_mean=float(meta["baseline"]["global_mean"]),
            min_votes_m=float(meta["baseline"]["min_votes_m"]),
        )
        search_index = SearchIndex(
            vocabulary={str(k): int(v) for k, v in meta["search_vocab"].items()},
            idf=data["search_idf"],
            indptr=data["search_indptr"],
            indices=data["search_indices"],
            data=data["search_data"],
            movie_years=data["movie_years"],
            movie_genres=[tuple(str(g) for g in gs) for gs in meta["movie_genres"]],
        )
        content = ContentModel(
            similar_indices=data["similar_indices"],
            similar_scores=data["similar_scores"],
            search_index=search_index,
        )
        als_meta = meta["als"]
        als = ALSModel(
            mu=float(als_meta["mu"]),
            bu=data["bu"],
            bi=data["bi"],
            P=data["P"],
            Q=data["Q"],
            reg_latent=float(als_meta["reg_latent"]),
            reg_bias=float(als_meta.get("reg_bias", 0.15)),
            bias_damping=float(als_meta["bias_damping"]),
            latent_damping=float(als_meta["latent_damping"]),
        )

        rating_counts = data["rating_counts"]
        seen_movie_indices = data["seen_movie_indices"]
        seen_ratings = data["seen_ratings"]
        seen_timestamps = data["seen_timestamps"]

    user_ratings: dict[str, dict[int, tuple[int, float | None]]] = {}
    offset = 0
    for uid, count in zip(meta["rating_user_ids"], rating_counts):
        c = int(count)
        end = offset + c
        m_map: dict[int, tuple[int, float | None]] = {}
        for m_idx, rat, ts in zip(
            seen_movie_indices[offset:end],
            seen_ratings[offset:end],
            seen_timestamps[offset:end],
        ):
            ts_val = None if np.isnan(ts) else float(ts)
            m_map[int(m_idx)] = (int(rat), ts_val)
        user_ratings[uid] = m_map
        offset = end

    effective_weight = collab_weight if collab_weight is not None else float(meta.get("collab_weight", 0.85))
    model = HybridRecommender(
        movie_ids=meta["movie_ids"],
        user_id_to_idx=meta["user_id_to_idx"],
        baseline=baseline,
        content=content,
        als=als,
        user_ratings=user_ratings,
        min_user_ratings=min_user_ratings,
        collab_weight=effective_weight,
    )
    replayed = _replay_online_reviews(model, model_dir)
    logger.info(
        "Model artifacts loaded from disk",
        extra={
            "model_dir": str(model_dir),
            "movies": len(meta["movie_ids"]),
            "online_reviews_replayed": replayed,
        },
    )
    return model
