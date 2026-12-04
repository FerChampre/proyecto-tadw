"""F3: elimina las reseñas cuya película no existe (spec §5.3)."""

from datetime import datetime

from sanitizer.model import MISSING, Category, Change
from sanitizer.phases.common import Snapshot, delete_change, get_path


def plan(snapshot: Snapshot, now: datetime) -> list[Change]:
    """Un `delete` por cada reseña cuyo `movie_id` no es el `_id` de ninguna película."""
    movie_ids = {movie["_id"] for movie in snapshot.movies}
    return [
        delete_change("reviews", review, Category.ORPHAN_REVIEW)
        for review in sorted(snapshot.reviews, key=lambda r: r["_id"])
        if (movie_id := get_path(review, "movie_id")) is MISSING or movie_id not in movie_ids
    ]
