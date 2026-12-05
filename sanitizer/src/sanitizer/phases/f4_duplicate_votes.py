"""F4: votos duplicados (spec §5.4, 06 §3 regla 6).

Agrupa las reseñas por usuario y película **canónica**, así que detecta también las
colisiones que aparecerían al reasignar las reseñas de las copias (F6). En cada grupo
queda una reseña y se eliminan las demás. Los valores normalizados que se usan para
desempatar se calculan en memoria: esta fase solo elimina (P4).
"""

from collections import defaultdict
from datetime import UTC, datetime
from typing import Any

from bson import ObjectId

from sanitizer.model import MISSING, Category, Change
from sanitizer.phases.canonical import canonical_map
from sanitizer.phases.common import Document, Snapshot, delete_change
from sanitizer.rules.dates import clamp_future
from sanitizer.rules.normalize import normalize_review_date, normalize_review_rating
from sanitizer.rules.spam import is_spam_comment

_OLDEST = datetime.min.replace(tzinfo=UTC)


def _has_useful_comment(review: Document) -> bool:
    comment = review.get("comment", MISSING)
    return isinstance(comment, str) and not is_spam_comment(comment)


def _keep_key(review: Document, now: datetime) -> tuple[Any, ...]:
    """Clave de A5: la reseña con la clave mayor es la que se conserva.

    La fecha es la normalizada y ajustada al momento de referencia (A15).
    """
    date = clamp_future(normalize_review_date(review.get("date", MISSING)), now)
    return (
        date is not None,  # 1. una fecha irrecuperable pierde contra cualquier válida
        date or _OLDEST,  # 1. fecha más reciente
        normalize_review_rating(review.get("rating", MISSING)) is not None,  # 2. rating válido
        _has_useful_comment(review),  # 3. comentario que no es basura
        review["_id"],  # 4. mayor _id
    )


def plan(snapshot: Snapshot, now: datetime) -> list[Change]:
    """Eliminaciones `duplicate_vote`, ordenadas por `_id` de la reseña eliminada."""
    canonical = canonical_map(snapshot.movies)
    groups: dict[tuple[Any, ObjectId], list[Document]] = defaultdict(list)
    for review in snapshot.reviews:
        movie = canonical.get(review.get("movie_id"))
        if movie is None:  # huérfana: la elimina F3
            continue
        groups[(review.get("user_id"), movie)].append(review)

    losers: list[Document] = []
    for group in groups.values():
        if len(group) > 1:
            keep = max(group, key=lambda r: _keep_key(r, now))
            losers.extend(r for r in group if r is not keep)
    losers.sort(key=lambda r: r["_id"])
    return [delete_change("reviews", r, Category.DUPLICATE_VOTE) for r in losers]
