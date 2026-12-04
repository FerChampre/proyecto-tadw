"""Local fixture/dataset loader for standalone development without catalog-api."""

from __future__ import annotations

import gzip
import json
import logging
from pathlib import Path
from typing import Any, Iterator

from app.data.validation import DatasetBundle, assemble_dataset

logger = logging.getLogger(__name__)


def _iter_json_lines(path: Path) -> Iterator[Any]:
    opener = gzip.open if path.suffix == ".gz" else open
    with opener(path, "rt", encoding="utf-8") as fh:
        for line in fh:
            text = line.strip()
            if not text:
                continue
            try:
                yield json.loads(text)
            except json.JSONDecodeError:
                logger.warning("Skipping malformed JSON line in local file", extra={"file": str(path)})


def _resolve_file(data_dir: Path, candidates: tuple[str, ...]) -> Path:
    for name in candidates:
        candidate = data_dir / name
        if candidate.is_file():
            return candidate
    raise FileNotFoundError(
        f"Could not find any of {candidates} in local data directory {data_dir}"
    )


def load_local_dataset(data_dir: Path) -> DatasetBundle:
    """Load movies and ratings from NDJSON or .json.gz files inside data_dir."""
    movies_path = _resolve_file(
        data_dir,
        ("movies.ndjson", "movies.json", "movies.ndjson.gz", "movies.json.gz"),
    )
    ratings_path = _resolve_file(
        data_dir,
        ("ratings.ndjson", "reviews.ndjson", "reviews.json", "ratings.json.gz", "reviews.json.gz"),
    )
    logger.info(
        "Loading dataset from local files",
        extra={"movies_file": str(movies_path), "ratings_file": str(ratings_path)},
    )
    return assemble_dataset(
        _iter_json_lines(movies_path),
        _iter_json_lines(ratings_path),
    )
