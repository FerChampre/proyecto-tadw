"""Content-based similarity using weighted multi-field sparse TF-IDF + quality re-ranking."""

from __future__ import annotations

import logging
import re
from dataclasses import dataclass, field

import numpy as np
from scipy.sparse import csc_matrix, csr_matrix, hstack
from sklearn.feature_extraction.text import ENGLISH_STOP_WORDS, TfidfVectorizer
from sklearn.preprocessing import normalize

from app.data.validation import MovieRecord

logger = logging.getLogger(__name__)
_QUERY_TOKEN_RE = re.compile(r"(?u)\b\w[\w-]*\b")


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
class SearchIndex:
    """In-memory L2-normalized TF-IDF search matrix and structured metadata filters."""

    vocabulary: dict[str, int]
    idf: np.ndarray            # shape (V,), float32
    indptr: np.ndarray         # shape (N + 1,), int32
    indices: np.ndarray        # shape (nnz,), int32
    data: np.ndarray           # shape (nnz,), float32
    movie_years: np.ndarray    # shape (N,), int32 (0 = unknown)
    movie_genres: list[tuple[str, ...]]
    matrix: csc_matrix = field(init=False, repr=False)
    _genre_masks: dict[str, np.ndarray] = field(init=False, repr=False, default_factory=dict)

    def __post_init__(self) -> None:
        n_movies = len(self.movie_years)
        n_terms = len(self.idf)
        self.matrix = csr_matrix(
            (self.data, self.indices, self.indptr),
            shape=(n_movies, n_terms),
            dtype=np.float32,
        ).tocsc()

    @classmethod
    def empty(cls, n_movies: int = 0) -> "SearchIndex":
        return cls(
            vocabulary={},
            idf=np.zeros(0, dtype=np.float32),
            indptr=np.zeros(n_movies + 1, dtype=np.int32),
            indices=np.zeros(0, dtype=np.int32),
            data=np.zeros(0, dtype=np.float32),
            movie_years=np.zeros(n_movies, dtype=np.int32),
            movie_genres=[() for _ in range(n_movies)],
        )

    @classmethod
    def fit(cls, movies: list[MovieRecord]) -> "SearchIndex":
        n = len(movies)
        years = np.array([int(m.year) if m.year is not None else 0 for m in movies], dtype=np.int32)
        genres = [tuple(g.strip().lower() for g in m.genres if g.strip()) for m in movies]
        if n == 0:
            return cls.empty(0)

        texts = [
            " ".join(
                part
                for part in (
                    m.title,
                    m.title,
                    " ".join(m.genres),
                    " ".join(m.directors),
                    " ".join(m.cast[:6]),
                    " ".join(m.writers[:4]),
                    m.plot,
                )
                if part
            )
            for m in movies
        ]
        if not any(texts):
            return cls(
                vocabulary={},
                idf=np.zeros(0, dtype=np.float32),
                indptr=np.zeros(n + 1, dtype=np.int32),
                indices=np.zeros(0, dtype=np.int32),
                data=np.zeros(0, dtype=np.float32),
                movie_years=years,
                movie_genres=genres,
            )

        vec = TfidfVectorizer(
            max_features=50000,
            min_df=1,
            sublinear_tf=True,
            lowercase=True,
            token_pattern=r"(?u)\b\w[\w-]*\b",
            dtype=np.float32,
        )
        try:
            mat = vec.fit_transform(texts)
        except ValueError:
            mat = None

        if mat is None or mat.shape[1] == 0:
            return cls(
                vocabulary={},
                idf=np.zeros(0, dtype=np.float32),
                indptr=np.zeros(n + 1, dtype=np.int32),
                indices=np.zeros(0, dtype=np.int32),
                data=np.zeros(0, dtype=np.float32),
                movie_years=years,
                movie_genres=genres,
            )

        norm_mat = normalize(mat, norm="l2", axis=1).astype(np.float32).tocsr()
        vocab = {str(term): int(idx) for term, idx in vec.vocabulary_.items()}
        idf = vec.idf_.astype(np.float32, copy=False)
        return cls(
            vocabulary=vocab,
            idf=idf,
            indptr=norm_mat.indptr.astype(np.int32, copy=False),
            indices=norm_mat.indices.astype(np.int32, copy=False),
            data=norm_mat.data.astype(np.float32, copy=False),
            movie_years=years,
            movie_genres=genres,
        )

    def _genre_mask(self, genre_norm: str) -> np.ndarray:
        cached = self._genre_masks.get(genre_norm)
        if cached is None:
            cached = np.fromiter(
                (genre_norm in gs for gs in self.movie_genres),
                dtype=bool,
                count=len(self.movie_genres),
            )
            self._genre_masks[genre_norm] = cached
        return cached

    def search(
        self,
        query: str,
        wr_norm: np.ndarray,
        popular_order: np.ndarray,
        genre: str | None = None,
        year_from: int | None = None,
        year_to: int | None = None,
        limit: int = 8,
    ) -> list[tuple[int, float]]:
        n = len(self.movie_years)
        if n == 0 or limit <= 0:
            return []

        mask = np.ones(n, dtype=bool)
        if genre:
            mask &= self._genre_mask(genre.strip().lower())
        if year_from is not None:
            mask &= (self.movie_years >= year_from) & (self.movie_years > 0)
        if year_to is not None:
            mask &= (self.movie_years <= year_to) & (self.movie_years > 0)

        q_clean = query.strip().lower()
        if not q_clean:
            results: list[tuple[int, float]] = []
            for idx in popular_order:
                m_idx = int(idx)
                if not mask[m_idx]:
                    continue
                results.append((m_idx, float(wr_norm[m_idx])))
                if len(results) >= limit:
                    break
            return results

        if self.matrix.shape[1] == 0:
            return []

        raw_tokens = _QUERY_TOKEN_RE.findall(q_clean)
        non_stop = [tok for tok in raw_tokens if tok not in ENGLISH_STOP_WORDS]
        active_tokens = non_stop if non_stop else raw_tokens

        counts: dict[int, int] = {}
        for tok in active_tokens:
            col = self.vocabulary.get(tok)
            if col is not None:
                counts[col] = counts.get(col, 0) + 1
        if not counts:
            return []

        cols = np.fromiter(counts.keys(), dtype=np.int32, count=len(counts))
        tfs = np.array([1.0 + np.log(c) for c in counts.values()], dtype=np.float32)
        weights = tfs * self.idf[cols]
        norm = float(np.linalg.norm(weights))
        if norm > 0.0:
            weights = weights / np.float32(norm)

        # Multiply only the active query columns for sub-millisecond scoring.
        sims = (self.matrix[:, cols] @ weights).astype(np.float32, copy=False)
        valid_mask = mask & (sims > 0.0)
        cand_idx = np.flatnonzero(valid_mask)
        if len(cand_idx) == 0:
            return []

        wr_f32 = wr_norm.astype(np.float32, copy=False)
        cand_scores = np.float32(0.85) * np.clip(sims[cand_idx], 0.0, 1.0) + np.float32(0.15) * wr_f32[cand_idx]
        take = min(limit, len(cand_idx))
        if len(cand_idx) > take * 2:
            part_pos = np.argpartition(-cand_scores, take)[:take]
            order = part_pos[np.argsort(-cand_scores[part_pos], kind="stable")]
        else:
            order = np.argsort(-cand_scores, kind="stable")[:take]

        return [(int(cand_idx[pos]), float(cand_scores[pos])) for pos in order]


@dataclass
class ContentModel:
    """Precomputed Top-K similar movies per item (int32 indices + float32 scores)."""

    similar_indices: np.ndarray  # shape (N, K), int32 (-1 padded if N-1 < K)
    similar_scores: np.ndarray   # shape (N, K), float32
    search_index: SearchIndex | None = None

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
        search_index = SearchIndex.fit(movies)
        if n == 0:
            return cls(
                similar_indices=np.zeros((0, top_k), dtype=np.int32),
                similar_scores=np.zeros((0, top_k), dtype=np.float32),
                search_index=search_index,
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
            return cls(similar_indices=indices, similar_scores=scores, search_index=search_index)

        feature_matrix = normalize(hstack(valid_blocks, format="csr"), norm="l2", axis=1).astype(np.float32)
        feature_matrix_t = feature_matrix.T.tocsr()

        actual_k = min(top_k, max(0, n - 1))
        similar_indices = np.full((n, top_k), -1, dtype=np.int32)
        similar_scores = np.zeros((n, top_k), dtype=np.float32)

        if actual_k == 0:
            return cls(similar_indices=similar_indices, similar_scores=similar_scores, search_index=search_index)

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
        return cls(similar_indices=similar_indices, similar_scores=similar_scores, search_index=search_index)
