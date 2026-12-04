"""Piezas comunes de las fases: el snapshot y cómo se arma un `Change` (plan §3)."""

from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from typing import Any

from bson import ObjectId

from sanitizer.model import MISSING, Action, Category, Change
from sanitizer.record_id import make_record
from sanitizer.serialization import document_to_json

Document = Mapping[str, Any]


@dataclass(frozen=True)
class Snapshot:
    """Las dos colecciones tal como están en Mongo al empezar una fase."""

    movies: Sequence[Document]
    reviews: Sequence[Document]


def get_path(doc: Document, path: str) -> Any:
    """Valor de un campo con ruta de puntos (`"imdb.rating"`); `MISSING` si no existe."""
    value: Any = doc
    for part in path.split("."):
        if not isinstance(value, Mapping) or part not in value:
            return MISSING
        value = value[part]
    return value


def delete_change(collection: str, doc: Document, category: Category) -> Change:
    """Elimina un documento. El `before` es el documento completo (P4, P7, A14)."""
    return Change(
        collection=collection,
        document_id=doc["_id"],
        kind="delete",
        set_fields={},
        record=make_record(
            category=category,
            action=Action.DELETED,
            collection=collection,
            document_id=doc["_id"],
            field=None,
            before=document_to_json(doc),
            after=None,
        ),
    )


def set_change(
    collection: str,
    document_id: ObjectId,
    field: str,
    before: Any,
    after: Any,
    category: Category,
    action: Action = Action.NORMALIZED,
) -> Change:
    """Cambia un campo (`field` con ruta de puntos). `before` puede ser `MISSING`."""
    return Change(
        collection=collection,
        document_id=document_id,
        kind="set",
        set_fields={field: after},
        record=make_record(
            category=category,
            action=action,
            collection=collection,
            document_id=document_id,
            field=field,
            before=before,
            after=after,
        ),
    )
