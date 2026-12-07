"""HTTP routes for health and /v1 recommendation endpoints."""

from __future__ import annotations

import re

from fastapi import APIRouter, Query, Request

from app.api.errors import APIError
from app.api.schemas import (
    HealthResponse,
    RecommendationItem,
    SearchMoviesResponse,
    SimilarMoviesResponse,
    UserRecommendationsResponse,
)

OBJECT_ID_RE = re.compile(r"^[0-9a-f]{24}$")

CLOSED_GENRES: frozenset[str] = frozenset(
    {
        "action",
        "adventure",
        "animation",
        "biography",
        "comedy",
        "crime",
        "documentary",
        "drama",
        "family",
        "fantasy",
        "film-noir",
        "history",
        "horror",
        "music",
        "musical",
        "mystery",
        "news",
        "reality-tv",
        "romance",
        "sci-fi",
        "short",
        "sport",
        "talk-show",
        "thriller",
        "war",
        "western",
    }
)

router = APIRouter()


@router.get("/health", response_model=HealthResponse)
async def health() -> HealthResponse:
    """Liveness probe; independent of model readiness or RabbitMQ state."""
    return HealthResponse(status="ok")


def _require_ready_engine(request: Request):
    coordinator = request.app.state.coordinator
    engine = coordinator.engine
    if engine is None:
        raise APIError(
            status_code=503,
            code="not_ready",
            message="Recommender model is not loaded yet.",
            details={"state": coordinator.state},
            headers={"Retry-After": "5"},
        )
    return engine


@router.get(
    "/v1/users/{user_id}/recommendations",
    response_model=UserRecommendationsResponse,
)
async def get_user_recommendations(
    user_id: str,
    request: Request,
    limit: int = Query(default=10, ge=1, le=50),
) -> UserRecommendationsResponse:
    """Return personalized or fallback recommendations for user_id in < 100 ms."""
    engine = _require_ready_engine(request)
    strategy, items = engine.recommend_for_user(user_id=user_id, limit=limit)
    return UserRecommendationsResponse(
        strategy=strategy,
        items=[RecommendationItem(movie_id=mid, score=round(score, 4)) for mid, score in items],
    )


@router.get(
    "/v1/movies/{movie_id}/similar",
    response_model=SimilarMoviesResponse,
)
async def get_similar_movies(
    movie_id: str,
    request: Request,
    limit: int = Query(default=10, ge=1, le=50),
) -> SimilarMoviesResponse:
    """Return precomputed content+quality similar movies for movie_id in < 100 ms."""
    if not OBJECT_ID_RE.match(movie_id):
        raise APIError(
            status_code=400,
            code="invalid_request",
            message="movie_id must be a 24-character lowercase hexadecimal string.",
            details={"field": "movie_id"},
        )

    engine = _require_ready_engine(request)
    items = engine.similar_movies(movie_id=movie_id, limit=limit)
    if items is None:
        raise APIError(
            status_code=404,
            code="not_found",
            message="Movie not found in recommender index.",
            details={"movie_id": movie_id},
        )
    return SimilarMoviesResponse(
        items=[RecommendationItem(movie_id=mid, score=round(score, 4)) for mid, score in items],
    )


@router.get(
    "/v1/search",
    response_model=SearchMoviesResponse,
)
async def search_movies(
    request: Request,
    q: str = Query(default="", max_length=300),
    genre: str | None = Query(default=None, max_length=40),
    year_from: int | None = Query(default=None, ge=1880, le=2100),
    year_to: int | None = Query(default=None, ge=1880, le=2100),
    limit: int = Query(default=8, ge=1, le=50),
) -> SearchMoviesResponse:
    """In-memory TF-IDF + structured filter search returning movie IDs in < 50 ms."""
    q_clean = q.strip()
    genre_clean: str | None = None
    if genre is not None:
        g_norm = genre.strip().lower()
        if g_norm:
            if g_norm not in CLOSED_GENRES:
                raise APIError(
                    status_code=400,
                    code="invalid_request",
                    message="Unsupported genre filter.",
                    details={"field": "genre"},
                )
            genre_clean = g_norm

    if year_from is not None and year_to is not None and year_from > year_to:
        raise APIError(
            status_code=400,
            code="invalid_request",
            message="year_from must be less than or equal to year_to.",
            details={"field": "year_from"},
        )

    if not q_clean and genre_clean is None and year_from is None and year_to is None:
        raise APIError(
            status_code=400,
            code="invalid_request",
            message="At least one of q, genre, year_from, or year_to must be provided.",
            details={"field": "q"},
        )

    engine = _require_ready_engine(request)
    items = engine.search_movies(
        query=q_clean,
        genre=genre_clean,
        year_from=year_from,
        year_to=year_to,
        limit=limit,
    )
    return SearchMoviesResponse(
        items=[RecommendationItem(movie_id=mid, score=round(score, 4)) for mid, score in items],
    )
