"""F2: elimina las películas cuyo grupo de `imdb.id` no tiene ningún título (spec §5.2)."""

from datetime import datetime

from sanitizer.model import Category, Change
from sanitizer.phases.canonical import group_by_imdb_id
from sanitizer.phases.common import Snapshot, delete_change, get_path
from sanitizer.rules.normalize import normalize_title


def plan(snapshot: Snapshot, now: datetime) -> list[Change]:
    """Elimina el grupo entero si ninguna copia tiene título; si alguna lo tiene, lo resuelve F6."""
    doomed = [
        movie
        for group in group_by_imdb_id(snapshot.movies)
        if all(normalize_title(get_path(m, "title")) is None for m in group)
        for movie in group
    ]
    return [
        delete_change("movies", movie, Category.MISSING_TITLE)
        for movie in sorted(doomed, key=lambda m: m["_id"])
    ]
