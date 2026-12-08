"""Module entrypoint launching Uvicorn with contract JSON logging and configured PORT."""

from __future__ import annotations

import uvicorn

from app.config import Settings
from app.logging_config import configure_logging


def main() -> None:
    """Start the recommender HTTP server using configured PORT and JSON logs."""
    settings = Settings.from_env()
    configure_logging(level=settings.log_level, service_name=settings.service_name)
    uvicorn.run(
        "app.main:create_app",
        factory=True,
        host="0.0.0.0",
        port=settings.port,
        log_config=None,
        access_log=False,
    )


if __name__ == "__main__":
    main()
