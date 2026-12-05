"""F5: imputación de ratings con el LLM (spec §5.5, 06 §3 reglas 5 y 8). Parte pura.

El ciclo de vida usa `select` para saber qué reseñas mandar, `request_items` para armar
cada lote y `to_changes` para traducir la respuesta. `llm-adapter` no decide nada sobre
los datos: si no pudo resolver una reseña, es esta fase la que decide eliminarla (A7).
"""

import logging
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from typing import Any

from sanitizer.model import MISSING, Action, Category, Change
from sanitizer.phases.common import Document, Snapshot, delete_change, get_path
from sanitizer.record_id import make_record
from sanitizer.rules.normalize import normalize_review_rating
from sanitizer.rules.spam import is_spam_comment

log = logging.getLogger(__name__)


@dataclass(frozen=True)
class Selection:
    """Reseñas que necesitan nota: las que van al LLM y las que se eliminan sin llamarlo."""

    to_infer: list[Document]
    without_text: list[Change]


def _category(rating: Any) -> Category:
    if rating is None or rating is MISSING:
        return Category.MISSING_RATING
    return Category.RATING_OUT_OF_RANGE


def _has_useful_text(review: Document) -> bool:
    comment = get_path(review, "comment")
    return isinstance(comment, str) and not is_spam_comment(comment)


def select(snapshot: Snapshot) -> Selection:
    """Reseñas cuyo `rating` no es un entero 1..5 ni un string válido (06 §2.8), por `_id`.

    Un rating en texto válido (`"4"`) no necesita el LLM: lo convierte F8.
    """
    to_infer: list[Document] = []
    without_text: list[Change] = []
    for review in sorted(snapshot.reviews, key=lambda r: r["_id"]):
        rating = get_path(review, "rating")
        if normalize_review_rating(rating) is not None:
            continue
        if _has_useful_text(review):
            to_infer.append(review)
        else:
            without_text.append(delete_change("reviews", review, _category(rating)))
    return Selection(to_infer=to_infer, without_text=without_text)


def request_items(batch: Sequence[Document]) -> list[tuple[str, str]]:
    """Pares `(id, texto)` para `POST /v1/rating-inference` (05 §5)."""
    return [(str(review["_id"]), review["comment"]) for review in batch]


def _valid_item(item: Mapping[str, Any]) -> bool:
    """Nota imputable: entero 1..5 (no `bool`), justificación no vacía y sin error."""
    rating = item.get("rating")
    justification = item.get("justification")
    return (
        item.get("error") is None
        and isinstance(rating, int)
        and not isinstance(rating, bool)
        and 1 <= rating <= 5
        and isinstance(justification, str)
        and bool(justification.strip())
    )


def _imputation(review: Document, item: Mapping[str, Any]) -> Change:
    rating = get_path(review, "rating")
    return Change(
        collection="reviews",
        document_id=review["_id"],
        kind="set",
        set_fields={"rating": item["rating"], "rating_source": "llm"},
        # Un solo registro: cubre también `rating_source` (A2).
        record=make_record(
            category=_category(rating),
            action=Action.IMPUTED,
            collection="reviews",
            document_id=review["_id"],
            field="rating",
            before=rating,
            after=item["rating"],
            source="llm",
            justification=item["justification"],
        ),
    )


def to_changes(batch: Sequence[Document], response: Sequence[Mapping[str, Any]]) -> list[Change]:
    """Un cambio por reseña del lote, en el orden del lote.

    Se imputa si la respuesta trae una nota válida; si no (error, ítem ausente, nota fuera
    de rango o sin justificación), se elimina la reseña: hay un solo intento (A7).
    """
    by_id: dict[str, Mapping[str, Any]] = {}
    requested = {str(review["_id"]) for review in batch}
    for item in response:
        item_id = item.get("id")
        if item_id not in requested:
            log.warning("llm-adapter devolvió un id que no se pidió", extra={"id": item_id})
        elif item_id in by_id:
            log.warning("llm-adapter devolvió un id repetido", extra={"id": item_id})
        else:
            by_id[item_id] = item

    changes: list[Change] = []
    for review in batch:
        item = by_id.get(str(review["_id"]))
        if item is not None and _valid_item(item):
            changes.append(_imputation(review, item))
        else:
            changes.append(delete_change("reviews", review, _category(get_path(review, "rating"))))
    return changes
