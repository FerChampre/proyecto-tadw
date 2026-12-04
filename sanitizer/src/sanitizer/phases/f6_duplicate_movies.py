"""F6: películas duplicadas (spec §5.6, 06 §3 regla 3, A1, A2).

Por cada grupo de `imdb.id` con más de una película:
1. la canónica es la de menor `_id`;
2. sus campos vacíos se completan con el primer valor normalizado no vacío de las copias;
3. las reseñas de las copias se reasignan a la canónica;
4. las copias se eliminan.

Los cambios salen en tres tramos globales (todos los campos, todas las reasignaciones,
todas las eliminaciones). Así una copia se elimina recién cuando todas las reseñas ya se
reasignaron, y el executor puede escribir en lotes grandes.
"""

from collections.abc import Callable
from datetime import datetime
from typing import Any

from bson import ObjectId

from sanitizer.model import MISSING, Action, Category, Change
from sanitizer.phases.canonical import group_by_imdb_id
from sanitizer.phases.common import Document, Snapshot, get_path, set_change
from sanitizer.record_id import make_record
from sanitizer.rules.normalize import (
    normalize_genres,
    normalize_imdb_rating,
    normalize_imdb_votes,
    normalize_runtime,
    normalize_title,
    normalize_year,
)
from sanitizer.serialization import document_to_json


def _identity(value: Any) -> Any:
    return value


# Campos de 01 §3.1 que se pueden completar desde una copia (todos salvo `_id` e `imdb.id`),
# con la regla que da su valor normalizado. `year` va aparte porque depende de `released`.
_FIELDS: tuple[tuple[str, Callable[[Any], Any]], ...] = (
    ("title", normalize_title),
    ("runtime", normalize_runtime),
    ("genres", normalize_genres),
    ("plot", _identity),
    ("fullplot", _identity),
    ("poster", _identity),
    ("cast", _identity),
    ("directors", _identity),
    ("writers", _identity),
    ("countries", _identity),
    ("languages", _identity),
    ("released", _identity),
    ("rated", _identity),
    ("type", _identity),
    ("imdb.rating", normalize_imdb_rating),
    ("imdb.votes", normalize_imdb_votes),
)
_RULES = dict(_FIELDS)
_FIELD_ORDER = ("title", "year") + tuple(name for name, _ in _FIELDS[1:])


def _normalized(movie: Document, field: str, reference_year: int) -> Any:
    if field == "year":
        return normalize_year(get_path(movie, "year"), get_path(movie, "released"), reference_year)
    return _RULES[field](get_path(movie, field))


def _is_empty(value: Any) -> bool:
    return value is MISSING or value is None or value == []


def _fills(group: list[Document], reference_year: int) -> list[Change]:
    """Campos vacíos de la canónica completados desde las copias, en orden de `_id`."""
    canonical, copies = group[0], group[1:]
    changes: list[Change] = []
    for field in _FIELD_ORDER:
        if not _is_empty(_normalized(canonical, field, reference_year)):
            continue  # con valor propio gana la canónica, aunque una copia diga otra cosa
        for copy in copies:
            value = _normalized(copy, field, reference_year)
            if not _is_empty(value):
                changes.append(
                    set_change(
                        "movies",
                        canonical["_id"],
                        field,
                        get_path(canonical, field),
                        value,
                        Category.DUPLICATE_MOVIE,
                        Action.MERGED,
                    )
                )
                break
    return changes


def _merge_copy(copy: Document, canonical_id: ObjectId) -> Change:
    """Elimina una copia. El registro es `merged`: `after` es la película que queda."""
    return Change(
        collection="movies",
        document_id=copy["_id"],
        kind="delete",
        set_fields={},
        record=make_record(
            category=Category.DUPLICATE_MOVIE,
            action=Action.MERGED,
            collection="movies",
            document_id=copy["_id"],
            field=None,
            before=document_to_json(copy),
            after=canonical_id,
        ),
    )


def plan(snapshot: Snapshot, now: datetime) -> list[Change]:
    """Campos completados, después reasignaciones y al final eliminación de copias."""
    fills: list[Change] = []
    copy_to_canonical: dict[ObjectId, ObjectId] = {}
    merges: list[Change] = []
    for group in group_by_imdb_id(snapshot.movies):
        if len(group) < 2:
            continue
        canonical_id = group[0]["_id"]
        fills.extend(_fills(group, now.year))
        for copy in group[1:]:
            copy_to_canonical[copy["_id"]] = canonical_id
            merges.append(_merge_copy(copy, canonical_id))

    reassigns = [
        set_change(
            "reviews",
            review["_id"],
            "movie_id",
            review["movie_id"],
            copy_to_canonical[review["movie_id"]],
            Category.DUPLICATE_MOVIE,
            Action.REASSIGNED,
        )
        for review in sorted(snapshot.reviews, key=lambda r: r["_id"])
        if review.get("movie_id") in copy_to_canonical
    ]
    return fills + reassigns + merges
