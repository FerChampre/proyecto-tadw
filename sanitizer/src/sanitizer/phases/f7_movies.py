"""F7: normaliza los campos de `movies` (spec §5.7, plan §5.8)."""

from collections.abc import Callable
from datetime import datetime
from typing import Any

from sanitizer.model import MISSING, Category, Change
from sanitizer.phases.common import Document, Snapshot, get_path, set_change
from sanitizer.rules.compare import same_value
from sanitizer.rules.normalize import (
    normalize_genres,
    normalize_imdb_rating,
    normalize_imdb_votes,
    normalize_runtime,
    normalize_title,
    normalize_year,
)

# Campo → categoría, en el orden en que se planifican (`title` y `year` van aparte).
_SIMPLE_FIELDS: tuple[tuple[str, Category, Callable[[Any], Any]], ...] = (
    ("runtime", Category.INVALID_RUNTIME, normalize_runtime),
    ("genres", Category.MALFORMED_GENRES, normalize_genres),
    ("imdb.rating", Category.INVALID_IMDB_RATING, normalize_imdb_rating),
    ("imdb.votes", Category.INVALID_IMDB_VOTES, normalize_imdb_votes),
)


def _changed(raw: Any, norm: Any) -> bool:
    """Hay cambio si difiere en valor o tipo; ausente que da `None` no se materializa (A9)."""
    if same_value(raw, norm):
        return False
    return not (raw is MISSING and norm is None)


def _movie_changes(movie: Document, reference_year: int) -> list[Change]:
    movie_id = movie["_id"]
    title = get_path(movie, "title")
    norm_title = normalize_title(title)
    if norm_title is None:
        raise ValueError(
            f"La película {movie_id} tiene un `title` irrecuperable ({title!r}): "
            "F2 y F6 tendrían que haberla eliminado"
        )
    year = get_path(movie, "year")
    candidates: list[tuple[str, Category, Any, Any]] = [
        ("title", Category.TITLE_WHITESPACE, title, norm_title),
        (
            "year",
            Category.INVALID_YEAR,
            year,
            normalize_year(year, get_path(movie, "released"), reference_year),
        ),
    ]
    for field, category, normalize in _SIMPLE_FIELDS:
        raw = get_path(movie, field)
        candidates.append((field, category, raw, normalize(raw)))
    return [
        set_change("movies", movie_id, field, raw, norm, category)
        for field, category, raw, norm in candidates
        if _changed(raw, norm)
    ]


def plan(snapshot: Snapshot, now: datetime) -> list[Change]:
    """Un `set` por cada campo que cambia, película por película y en orden de `_id`."""
    changes: list[Change] = []
    for movie in sorted(snapshot.movies, key=lambda m: m["_id"]):
        changes.extend(_movie_changes(movie, now.year))
    return changes
