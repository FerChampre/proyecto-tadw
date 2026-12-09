"""F8: normaliza los campos de `reviews` y limpia comentarios basura (spec §5.8)."""

from datetime import datetime

from sanitizer.model import MISSING, Category, Change
from sanitizer.phases.common import Document, Snapshot, get_path, set_change
from sanitizer.rules.compare import same_value
from sanitizer.rules.dates import clamp_future
from sanitizer.rules.normalize import normalize_review_date, normalize_review_rating
from sanitizer.rules.spam import is_spam_comment


def _review_changes(review: Document, now: datetime) -> list[Change]:
    review_id = review["_id"]
    changes: list[Change] = []

    # Solo un rating en texto que se puede leer; los nulos o fuera de rango los resolvió F5.
    rating = get_path(review, "rating")
    if isinstance(rating, str) and (number := normalize_review_rating(rating)) is not None:
        changes.append(
            set_change("reviews", review_id, "rating", rating, number, Category.RATING_WRONG_TYPE)
        )

    # Una fecha futura pasa al momento de referencia (A15), dentro de la misma regla.
    date = get_path(review, "date")
    norm_date = clamp_future(normalize_review_date(date), now)
    if not same_value(date, norm_date) and not (date is MISSING and norm_date is None):
        changes.append(
            set_change("reviews", review_id, "date", date, norm_date, Category.INVALID_DATE)
        )

    comment = get_path(review, "comment")
    if is_spam_comment(comment):
        changes.append(
            set_change("reviews", review_id, "comment", comment, None, Category.SPAM_COMMENT)
        )
    return changes


def plan(snapshot: Snapshot, now: datetime) -> list[Change]:
    """Un `set` por cada campo que cambia, reseña por reseña y en orden de `_id`."""
    changes: list[Change] = []
    for review in sorted(snapshot.reviews, key=lambda r: r["_id"]):
        changes.extend(_review_changes(review, now))
    return changes
