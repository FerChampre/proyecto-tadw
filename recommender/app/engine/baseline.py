"""IMDb weighted-rating baseline for quality re-ranking and cold-start fallback."""

from __future__ import annotations

from dataclasses import dataclass

import numpy as np

from app.data.validation import MovieRecord


@dataclass
class BaselineModel:
    """Precomputed IMDb Weighted Rating scores and popularity ordering."""

    wr_norm: np.ndarray        # shape (N,), float32 in [0.0, 1.0]
    popular_order: np.ndarray  # shape (N,), int32 movie indices sorted descending
    global_mean: float
    min_votes_m: float

    @classmethod
    def fit(cls, movies: list[MovieRecord]) -> "BaselineModel":
        n = len(movies)
        if n == 0:
            return cls(
                wr_norm=np.zeros(0, dtype=np.float32),
                popular_order=np.zeros(0, dtype=np.int32),
                global_mean=6.0,
                min_votes_m=500.0,
            )

        ratings = np.array(
            [m.imdb_rating if m.imdb_rating is not None else np.nan for m in movies],
            dtype=np.float64,
        )
        votes = np.array(
            [float(m.imdb_votes) if m.imdb_votes is not None else 0.0 for m in movies],
            dtype=np.float64,
        )

        valid_ratings = ratings[~np.isnan(ratings)]
        c_mean = float(np.mean(valid_ratings)) if valid_ratings.size > 0 else 6.0

        positive_votes = votes[votes > 0]
        if positive_votes.size > 0:
            m_threshold = float(max(500.0, np.quantile(positive_votes, 0.70)))
        else:
            m_threshold = 500.0

        safe_ratings = np.where(np.isnan(ratings), c_mean, ratings)
        denom = votes + m_threshold
        wr = np.where(
            denom > 0,
            (votes / denom) * safe_ratings + (m_threshold / denom) * c_mean,
            c_mean,
        )
        wr_norm = np.clip(wr / 10.0, 0.0, 1.0).astype(np.float32)

        # Sort descending by weighted rating, tie-breaking by votes descending.
        order = np.lexsort((-votes, -wr)).astype(np.int32)
        return cls(
            wr_norm=wr_norm,
            popular_order=order,
            global_mean=c_mean,
            min_votes_m=m_threshold,
        )
