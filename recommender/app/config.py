"""Configuration loader reading environment variables with contract defaults."""

from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path


def _env_bool(name: str, default: bool) -> bool:
    raw = os.getenv(name)
    if raw is None:
        return default
    return raw.strip().lower() in {"1", "true", "yes", "on"}


def _env_int(name: str, default: int) -> int:
    raw = os.getenv(name)
    if raw is None or not raw.strip():
        return default
    return int(raw.strip())


def _env_float(name: str, default: float) -> float:
    raw = os.getenv(name)
    if raw is None or not raw.strip():
        return default
    return float(raw.strip())


@dataclass(frozen=True)
class Settings:
    """Runtime settings for the recommender service."""

    service_name: str = "recommender"
    port: int = 8000
    log_level: str = "info"

    rabbitmq_uri: str = "amqp://app:app@rabbitmq:5672/"
    rabbitmq_timeout_s: float = 10.0
    catalog_api_url: str = "http://catalog-api:8000"
    catalog_api_timeout_s: float = 120.0
    retry_max_backoff_s: float = 30.0

    model_dir: Path = Path("/data/model")
    min_user_ratings: int = 5
    local_dev_mode: bool = False
    local_data_dir: Path | None = None
    enable_review_consumer: bool = True

    # Content-based TF-IDF hyperparameters
    content_top_k: int = 50
    content_candidate_k: int = 120
    content_batch_size: int = 1024
    content_sim_weight: float = 0.85

    # Explicit Regularized Biased ALS hyperparameters
    als_factors: int = 24
    als_iters: int = 12
    als_reg_latent: float = 0.08
    als_reg_bias: float = 0.15
    als_seed: int = 42
    hybrid_collab_weight: float = 0.85

    @classmethod
    def from_env(cls) -> "Settings":
        """Build Settings from environment variables."""
        local_dir_raw = os.getenv("LOCAL_DATA_DIR", "").strip()
        return cls(
            port=_env_int("PORT", 8000),
            log_level=os.getenv("LOG_LEVEL", "info").strip().lower(),
            rabbitmq_uri=os.getenv("RABBITMQ_URI", "amqp://app:app@rabbitmq:5672/").strip(),
            rabbitmq_timeout_s=_env_float("RABBITMQ_TIMEOUT_S", 10.0),
            catalog_api_url=os.getenv("CATALOG_API_URL", "http://catalog-api:8000").strip().rstrip("/"),
            catalog_api_timeout_s=_env_float("CATALOG_API_TIMEOUT_S", 120.0),
            retry_max_backoff_s=_env_float("RETRY_MAX_BACKOFF_S", 30.0),
            model_dir=Path(os.getenv("MODEL_DIR", "/data/model").strip()),
            min_user_ratings=_env_int("MIN_USER_RATINGS", 5),
            local_dev_mode=_env_bool("LOCAL_DEV_MODE", False),
            local_data_dir=Path(local_dir_raw) if local_dir_raw else None,
            enable_review_consumer=_env_bool("ENABLE_REVIEW_CONSUMER", True),
            content_top_k=_env_int("CONTENT_TOP_K", 50),
            content_candidate_k=_env_int("CONTENT_CANDIDATE_K", 120),
            content_batch_size=_env_int("CONTENT_BATCH_SIZE", 1024),
            content_sim_weight=_env_float("CONTENT_SIM_WEIGHT", 0.85),
            als_factors=_env_int("ALS_FACTORS", 24),
            als_iters=_env_int("ALS_ITERS", 12),
            als_reg_latent=_env_float("ALS_REG_LATENT", 0.08),
            als_reg_bias=_env_float("ALS_REG_BIAS", 0.15),
            als_seed=_env_int("ALS_SEED", 42),
            hybrid_collab_weight=_env_float("HYBRID_COLLAB_WEIGHT", 0.85),
        )
