"""F1: elimina las reseñas de usuarios inválidos (spec §5.1)."""

from datetime import datetime

from sanitizer.model import Category, Change
from sanitizer.phases.common import Snapshot, delete_change, get_path
from sanitizer.rules.users import is_valid_user_id


def plan(snapshot: Snapshot, now: datetime) -> list[Change]:
    """Un `delete` por cada reseña cuyo `user_id` no es `usr_0001..usr_2000` (ni ausente)."""
    return [
        delete_change("reviews", review, Category.ANONYMOUS_REVIEW)
        for review in sorted(snapshot.reviews, key=lambda r: r["_id"])
        if not is_valid_user_id(get_path(review, "user_id"))
    ]
