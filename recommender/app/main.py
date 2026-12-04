"""FastAPI application factory and lifecycle management."""

from __future__ import annotations

import logging
from contextlib import asynccontextmanager

from fastapi import FastAPI

from app.api.errors import register_exception_handlers
from app.api.routes import router
from app.config import Settings
from app.logging_config import configure_logging
from app.messaging.state_machine import RecommenderCoordinator

logger = logging.getLogger(__name__)


def create_app(
    settings: Settings | None = None,
    coordinator: RecommenderCoordinator | None = None,
    start_coordinator: bool = True,
) -> FastAPI:
    """Create the recommender FastAPI app."""
    cfg = settings or Settings.from_env()
    configure_logging(level=cfg.log_level, service_name=cfg.service_name)
    coord = coordinator or RecommenderCoordinator(settings=cfg)

    @asynccontextmanager
    async def lifespan(app: FastAPI):
        app.state.settings = cfg
        app.state.coordinator = coord
        if start_coordinator:
            await coord.start()
        try:
            yield
        finally:
            if start_coordinator:
                await coord.stop()

    app = FastAPI(
        title="DCIC-Flix26 Recommender",
        version="1.0.0",
        lifespan=lifespan,
    )
    app.state.settings = cfg
    app.state.coordinator = coord
    register_exception_handlers(app)
    app.include_router(router)
    return app


app = create_app()
