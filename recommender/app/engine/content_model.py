"""Content-based similarity using weighted multi-field sparse TF-IDF + quality re-ranking."""

from __future__ import annotations

import logging
from dataclasses import dataclass

import numpy as np
from scipy.sparse import csr_matrix, hstack
from sklearn.feature_extraction.text import TfidfVectorizer
from sklearn.preprocessing import normalize

from app.data.validation import MovieRecord

logger = logging.getLogger(__name__)


def _token_list_text(values: tuple[str, ...], prefix: str = "") -> str:
    tokens = []
    for val in values:
        slug = "_".join(val.lower().split())
        if slug:
            tokens.append(f"{prefix}{slug}" if prefix else slug)
    return " ".join(tokens)


def _metadata_text(movie: MovieRecord) -> str:
    tokens = [f"type_{movie.media_type}"]
    if movie.year is not None:
        decade = (movie.year // 10) * 10
        tokens.append(f"decade_{decade}")
    for lang in movie.languages[:3]:
        slug = "_".join(lang.lower().split())
        if slug:
            tokens.append(f"lang_{slug}")
    for country in movie.countries[:2]:
        slug = "_".join(country.lower().split())
        if slug:
            tokens.append(f"country_{slug}")
    return " ".join(tokens)


def _build_tfidf_block(
    texts: list[str],
    weight: float,
    max_features: int | None = None,
    min_df: int = 1,
    stop_words: str | None = None,
    ngram_range: tuple[int, int] = (1, 1),
) -> csr_matrix | None:
    if not any(texts):
        return None
    # Adjust min_df safely when catalog is tiny (e.g. unit tests)
    effective_min_df = min_df if len(texts) >= 20 else 1
    vec = TfidfVectorizer(
        max_features=max_features,
        min_df=effective_min_df,
        stop_words=stop_words,
        ngram_range=ngram_range,
        token_pattern=r"(?u)\b\w[\w-]*\b",
        dtype=np.float32,
    )
    try:
        mat = vec.fit_transform(texts)
    except ValueError:
        return None
    if mat.shape[1] == 0:
        return None
    return (mat * np.float32(weight)).tocsr()


@dataclass
class ContentModel:
    """Precomputed Top-K similar movies per item (int32 indices + float32 scores)."""

    similar_indices: np.ndarray  # shape (N, K), int32 (-1 padded if N-1 < K)
    similar_scores: np.ndarray   # shape (N, K), float32

    @classmethod
    def fit(
        cls,
        movies: list[MovieRecord],
        wr_norm: np.ndarray,
        top_k: int = 50,
        candidate_k: int = 120,
        batch_size: int = 512,
        sim_weight: float = 0.85,
    ) -> "ContentModel":
        n = len(movies)
        if n == 0:
            return cls(
                similar_indices=np.zeros((0, top_k), dtype=np.int32),
                similar_scores=np.zeros((0, top_k), dtype=np.float32),
            )

        genre_texts = [_token_list_text(m.genres, "g_") for m in movies]
        director_texts = [_token_list_text(m.directors, "d_") for m in movies]
        cast_texts = [_token_list_text(m.cast[:6], "c_") for m in movies]
        writer_texts = [_token_list_text(m.writers[:4], "w_") for m in movies]
        plot_texts = [f"{m.title} {m.plot}".strip() for m in movies]
        meta_texts = [_metadata_text(m) for m in movies]

        blocks = [
            _build_tfidf_block(genre_texts, weight=2.0, min_df=1),
            _build_tfidf_block(director_texts, weight=1.6, min_df=2),
            _build_tfidf_block(cast_texts, weight=1.3, min_df=2, max_features=20000),
            _build_tfidf_block(writer_texts, weight=0.9, min_df=2, max_features=12000),
            _build_tfidf_block(
                plot_texts,
                weight=1.1,
                min_df=2,
                max_features=18000,
                stop_words="english",
                ngram_range=(1, 1),
            ),
            _build_tfidf_block(meta_texts, weight=0.5, min_df=2),
        ]
        valid_blocks = [b for b in blocks if b is not None]

        if not valid_blocks:
            # Degenerate fallback if all texts are empty: rank by popularity excluding self
            k = top_k
            indices = np.full((n, k), -1, dtype=np.int32)
            scores = np.zeros((n, k), dtype=np.float32)
            pop_order = np.argsort(-wr_norm, kind="stable")
            for i in range(n):
                others = [idx for idx in pop_order if idx != i][:k]
                indices[i, : len(others)] = others
                scores[i, : len(others)] = wr_norm[others]
            return cls(similar_indices=indices, similar_scores=scores)

        feature_matrix = normalize(hstack(valid_blocks, format="csr"), norm="l2", axis=1).astype(np.float32)
        feature_matrix_t = feature_matrix.T.tocsr()

        actual_k = min(top_k, max(0, n - 1))
        similar_indices = np.full((n, top_k), -1, dtype=np.int32)
        similar_scores = np.zeros((n, top_k), dtype=np.float32)

        if actual_k == 0:
            return cls(similar_indices=similar_indices, similar_scores=similar_scores)

        cand_k = min(max(candidate_k, actual_k), max(1, n - 1))
        wr_f32 = wr_norm.astype(np.float32, copy=False)
        w_sim = np.float32(sim_weight)
        w_qual = np.float32(1.0 - sim_weight)

        for start in range(0, n, batch_size):
            end = min(n, start + batch_size)
            sims = (feature_matrix[start:end] @ feature_matrix_t).toarray().astype(np.float32, copy=False)

            row_ids = np.arange(end - start)
            col_ids = np.arange(start, end)
            sims[row_ids, col_ids] = -1.0

            if n - 1 > cand_k:
                cand_idx = np.argpartition(-sims, cand_k, axis=1)[:, :cand_k]
                cand_sim = np.take_along_axis(sims, cand_idx, axis=1)
            else:
                cand_idx = np.argsort(-sims, axis=1)[:, :cand_k]
                cand_sim = np.take_along_axis(sims, cand_idx, axis=1)

            # Gate quality boost by similarity so unrelated high-IMDb movies never overtake real matches.
            sim_clamped = np.clip(cand_sim, 0.0, 1.0)
            gate = np.minimum(np.float32(1.0), sim_clamped / np.float32(0.10))
            rerank = w_sim * sim_clamped + w_qual * wr_f32[cand_idx] * gate

            top_pos = np.argsort(-rerank, axis=1)[:, :actual_k]
            chosen_idx = np.take_along_axis(cand_idx, top_pos, axis=1).astype(np.int32)
            chosen_score = np.clip(np.take_along_axis(rerank, top_pos, axis=1), 0.0, 1.0).astype(np.float32)

            similar_indices[start:end, :actual_k] = chosen_idx
            similar_scores[start:end, :actual_k] = chosen_score

        logger.info(
            "Content model trained",
            extra={"movies": n, "features": feature_matrix.shape[1], "top_k": actual_k},
        )
        return cls(similar_indices=similar_indices, similar_scores=similar_scores)
