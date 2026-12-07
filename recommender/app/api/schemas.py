"""Pydantic schemas for recommender HTTP endpoints."""

from __future__ import annotations

from typing import Literal

from pydantic import BaseModel


class HealthResponse(BaseModel):
    status: Literal["ok"] = "ok"


class RecommendationItem(BaseModel):
    movie_id: str
    score: float


class UserRecommendationsResponse(BaseModel):
    strategy: Literal["personalized", "popular_fallback"]
    items: list[RecommendationItem]


class SimilarMoviesResponse(BaseModel):
    items: list[RecommendationItem]


class SearchMoviesResponse(BaseModel):
    items: list[RecommendationItem]
