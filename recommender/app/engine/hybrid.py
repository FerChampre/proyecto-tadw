"""Hybrid recommendation orchestrator combining ALS, Content TF-IDF, IMDb baseline, and online fold-in."""

from __future__ import annotations

import logging
import threading
from typing import Callable

import numpy as np

from app.config import Settings
from app.data.validation import DatasetBundle
from app.engine.baseline import BaselineModel
from app.engine.collaborative_model import ALSModel
from app.engine.content_model import ContentModel

logger = logging.getLogger(__name__)

PRECOMPUTED_USER_TOP_K = 50


class HybridRecommender:
    """Thread-safe in-memory recommender engine serving sub-10ms recommendations."""

    def __init__(
        self,
        movie_ids: list[str],
        user_id_to_idx: dict[str, int],
        baseline: BaselineModel,
        content: ContentModel,
        als: ALSModel,
        user_ratings: dict[str, dict[int, tuple[int, float | None]]],
        min_user_ratings: int = 5,
        collab_weight: float = 0.85,
        top_cache_k: int = PRECOMPUTED_USER_TOP_K,
    ) -> None:
        self._lock = threading.RLock()
        self.movie_ids = movie_ids
        self.movie_id_to_idx = {mid: idx for idx, mid in enumerate(movie_ids)}
        self.user_id_to_idx = user_id_to_idx
        self.baseline = baseline
        self.content = content
        self.als = als
        self.user_ratings = user_ratings
        self.min_user_ratings = min_user_ratings
        self.collab_weight = float(collab_weight)
        self.top_cache_k = top_cache_k
        self.online_users: dict[str, tuple[float, np.ndarray]] = {}
        self._user_top_cache: dict[str, list[tuple[int, float]]] = {}
        self._build_user_top_cache()

    def _score_to_top_list(
        self,
        raw_preds: np.ndarray,
        seen_indices: set[int],
        limit: int,
    ) -> list[tuple[int, float]]:
        n_items = len(self.movie_ids)
        available = n_items - len(seen_indices)
        take = min(limit, available)
        if take <= 0:
            return []

        als_norm = np.clip((raw_preds - 1.0) / 4.0, 0.0, 1.0)
        scores = self.collab_weight * als_norm + (1.0 - self.collab_weight) * self.baseline.wr_norm

        if seen_indices:
            seen_arr = np.fromiter(seen_indices, dtype=np.int32, count=len(seen_indices))
            scores = scores.copy()
            scores[seen_arr] = -1.0

        if available > take * 2:
            cand_idx = np.argpartition(-scores, take)[:take]
            top_idx = cand_idx[np.argsort(-scores[cand_idx], kind="stable")]
        else:
            top_idx = np.argsort(-scores, kind="stable")[:take]

        return [(int(idx), float(scores[int(idx)])) for idx in top_idx]

    def _build_user_top_cache(self, batch_size: int = 256) -> None:
        """Precompute Top-K personalized recommendations per eligible user for O(1) HTTP reads."""
        n_items = len(self.movie_ids)
        if n_items == 0 or not self.user_id_to_idx:
            return

        eligible: list[tuple[str, int, set[int]]] = []
        for uid, u_idx in self.user_id_to_idx.items():
            seen_map = self.user_ratings.get(uid)
            if seen_map and len(seen_map) >= self.min_user_ratings and len(seen_map) < n_items:
                eligible.append((uid, u_idx, set(seen_map.keys())))

        if not eligible:
            return

        q_t = self.als.Q.T  # (k, N_items) float32
        bi = self.als.bi
        wr_norm = self.baseline.wr_norm
        w_c = np.float32(self.collab_weight)
        w_b = np.float32(1.0 - self.collab_weight)
        mu = np.float32(self.als.mu)

        for start in range(0, len(eligible), batch_size):
            batch = eligible[start : start + batch_size]
            u_indices = np.array([item[1] for item in batch], dtype=np.int32)
            p_batch = self.als.P[u_indices]  # (B, k)
            bu_batch = self.als.bu[u_indices]  # (B,)

            raw_batch = (mu + bu_batch[:, None]) + bi[None, :] + (p_batch @ q_t)
            als_norm = np.clip((raw_batch - np.float32(1.0)) / np.float32(4.0), np.float32(0.0), np.float32(1.0))
            scores_batch = w_c * als_norm + w_b * wr_norm[None, :]

            for row_pos, (uid, _, seen_indices) in enumerate(batch):
                row_scores = scores_batch[row_pos]
                if seen_indices:
                    seen_arr = np.fromiter(seen_indices, dtype=np.int32, count=len(seen_indices))
                    row_scores[seen_arr] = -1.0
                available = n_items - len(seen_indices)
                take = min(self.top_cache_k, available)
                if take <= 0:
                    continue
                if available > take * 2:
                    cand_idx = np.argpartition(-row_scores, take)[:take]
                    top_idx = cand_idx[np.argsort(-row_scores[cand_idx], kind="stable")]
                else:
                    top_idx = np.argsort(-row_scores, kind="stable")[:take]
                self._user_top_cache[uid] = [(int(idx), float(row_scores[int(idx)])) for idx in top_idx]

    @classmethod
    def fit(cls, dataset: DatasetBundle, settings: Settings) -> "HybridRecommender":
        """Train baseline, content Top-K, and explicit ALS models from a DatasetBundle."""
        movies = dataset.movies
        movie_ids = [m.id for m in movies]
        movie_id_to_idx = {mid: idx for idx, mid in enumerate(movie_ids)}

        baseline = BaselineModel.fit(movies)
        content = ContentModel.fit(
            movies=movies,
            wr_norm=baseline.wr_norm,
            top_k=settings.content_top_k,
            candidate_k=settings.content_candidate_k,
            batch_size=settings.content_batch_size,
            sim_weight=settings.content_sim_weight,
        )

        user_id_to_idx: dict[str, int] = {}
        user_ratings: dict[str, dict[int, tuple[int, float | None]]] = {}
        u_indices: list[int] = []
        i_indices: list[int] = []
        r_values: list[int] = []

        for r in dataset.ratings:
            m_idx = movie_id_to_idx.get(r.movie_id)
            if m_idx is None:
                continue
            u_idx = user_id_to_idx.get(r.user_id)
            if u_idx is None:
                u_idx = len(user_id_to_idx)
                user_id_to_idx[r.user_id] = u_idx
            user_ratings.setdefault(r.user_id, {})[m_idx] = (r.rating, r.timestamp)
            u_indices.append(u_idx)
            i_indices.append(m_idx)
            r_values.append(r.rating)

        als = ALSModel.fit(
            user_idx=np.array(u_indices, dtype=np.int32),
            item_idx=np.array(i_indices, dtype=np.int32),
            ratings=np.array(r_values, dtype=np.float32),
            n_users=len(user_id_to_idx),
            n_items=len(movie_ids),
            n_factors=settings.als_factors,
            n_iters=settings.als_iters,
            reg_latent=settings.als_reg_latent,
            reg_bias=settings.als_reg_bias,
            seed=settings.als_seed,
        )

        return cls(
            movie_ids=movie_ids,
            user_id_to_idx=user_id_to_idx,
            baseline=baseline,
            content=content,
            als=als,
            user_ratings=user_ratings,
            min_user_ratings=settings.min_user_ratings,
            collab_weight=settings.hybrid_collab_weight,
        )

    def recommend_for_user(self, user_id: str, limit: int) -> tuple[str, list[tuple[str, float]]]:
        """Return (strategy, [(movie_id, score), ...]) in O(1) from precomputed Top-K cache."""
        with self._lock:
            seen_map = self.user_ratings.get(user_id)
            seen_indices = set(seen_map.keys()) if seen_map else set()
            n_items = len(self.movie_ids)
            if n_items == 0 or len(seen_indices) >= n_items:
                return "popular_fallback", []

            # Cold-start user fallback
            if len(seen_indices) < self.min_user_ratings:
                return "popular_fallback", self._popular_excluding(seen_indices, limit)

            cached = self._user_top_cache.get(user_id)
            if cached is not None and limit <= len(cached):
                return "personalized", [
                    (self.movie_ids[idx], score) for idx, score in cached[:limit]
                ]

            online = self.online_users.get(user_id)
            if online is not None:
                bu_u, pu_u = online
            else:
                u_idx = self.user_id_to_idx.get(user_id)
                if u_idx is None:
                    return "popular_fallback", self._popular_excluding(seen_indices, limit)
                bu_u = float(self.als.bu[u_idx])
                pu_u = self.als.P[u_idx]

            raw_preds = self.als.predict_all_for_vector(bu_u, pu_u)
            top = self._score_to_top_list(raw_preds, seen_indices, max(limit, self.top_cache_k))
            self._user_top_cache[user_id] = top
            return "personalized", [(self.movie_ids[idx], score) for idx, score in top[:limit]]

    def _popular_excluding(self, seen_indices: set[int], limit: int) -> list[tuple[str, float]]:
        items: list[tuple[str, float]] = []
        for idx in self.baseline.popular_order:
            i_idx = int(idx)
            if i_idx in seen_indices:
                continue
            items.append((self.movie_ids[i_idx], float(self.baseline.wr_norm[i_idx])))
            if len(items) >= limit:
                break
        return items

    def similar_movies(self, movie_id: str, limit: int) -> list[tuple[str, float]] | None:
        """O(1) lookup of precomputed Top-K similar movies; returns None if movie_id unknown."""
        idx = self.movie_id_to_idx.get(movie_id)
        if idx is None:
            return None
        row_idx = self.content.similar_indices[idx]
        row_scores = self.content.similar_scores[idx]
        items: list[tuple[str, float]] = []
        for sim_idx, score in zip(row_idx[:limit], row_scores[:limit]):
            if sim_idx < 0:
                break
            items.append((self.movie_ids[int(sim_idx)], float(score)))
        return items

    def search_movies(
        self,
        query: str = "",
        genre: str | None = None,
        year_from: int | None = None,
        year_to: int | None = None,
        limit: int = 8,
    ) -> list[tuple[str, float]]:
        """In-memory TF-IDF + metadata search returning [(movie_id, score), ...]."""
        if self.content.search_index is None:
            return []
        hits = self.content.search_index.search(
            query=query,
            wr_norm=self.baseline.wr_norm,
            popular_order=self.baseline.popular_order,
            genre=genre,
            year_from=year_from,
            year_to=year_to,
            limit=limit,
        )
        return [(self.movie_ids[idx], score) for idx, score in hits]

    def apply_review(
        self,
        user_id: str,
        movie_id: str,
        rating: int,
        timestamp: float | None,
        on_before_commit: Callable[[], None] | None = None,
    ) -> bool:
        """Idempotently incorporate a stored review; calls on_before_commit before mutating RAM."""
        if not (1 <= rating <= 5):
            return False
        m_idx = self.movie_id_to_idx.get(movie_id)
        if m_idx is None:
            return False

        with self._lock:
            existing_map = self.user_ratings.get(user_id, {})
            existing = existing_map.get(m_idx)
            if existing is not None:
                _, old_ts = existing
                if old_ts is not None and timestamp is not None and timestamp < old_ts:
                    return False
                if old_ts is not None and timestamp is None:
                    return False
                if old_ts == timestamp and existing[0] == rating:
                    return False

            candidate_map = dict(existing_map)
            candidate_map[m_idx] = (int(rating), timestamp)

            item_arr = np.fromiter(candidate_map.keys(), dtype=np.int32, count=len(candidate_map))
            rating_arr = np.fromiter(
                (val[0] for val in candidate_map.values()),
                dtype=np.float32,
                count=len(candidate_map),
            )
            bu_u, pu_u = self.als.fold_in_user(item_arr, rating_arr)
            new_top: list[tuple[int, float]] | None = None
            if len(candidate_map) >= self.min_user_ratings:
                raw_preds = self.als.predict_all_for_vector(bu_u, pu_u)
                new_top = self._score_to_top_list(raw_preds, set(candidate_map.keys()), self.top_cache_k)

            # Persist durable delta before mutating in-memory state so retries never skip disk write.
            if on_before_commit is not None:
                on_before_commit()

            self.user_ratings[user_id] = candidate_map
            self.online_users[user_id] = (bu_u, pu_u)
            if new_top is not None:
                self._user_top_cache[user_id] = new_top
            return True
