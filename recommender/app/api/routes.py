"""HTTP routes for health and /v1 recommendation endpoints."""

from __future__ import annotations

import re

from fastapi import APIRouter, Query, Request

from app.api.errors import APIError
from app.api.schemas import (
    HealthResponse,
    RecommendationItem,
    SimilarMoviesResponse,
    UserRecommendationsResponse,
)

OBJECT_ID_RE = re.compile(r"^[0-9a-f]{24}$")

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
