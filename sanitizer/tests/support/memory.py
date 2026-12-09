"""Aplica una lista de `Change` a un snapshot en memoria, como lo haría Mongo.

Sirve para probar la idempotencia de las fases (P5) sin Docker: planificar de nuevo
sobre el resultado tiene que dar una lista vacía.
"""

import copy
from collections.abc import Iterable, Sequence
from typing import Any

from sanitizer.model import Change
from sanitizer.phases.common import Document, Snapshot


def _set_path(doc: dict[str, Any], path: str, value: Any) -> None:
    """`$set` con ruta de puntos: crea los subdocumentos que falten."""
    *parents, last = path.split(".")
    target = doc
    for part in parents:
        target = target.setdefault(part, {})
    target[last] = value


def _apply(docs: Sequence[Document], collection: str, changes: Iterable[Change]) -> list[dict]:
    by_id = {doc["_id"]: copy.deepcopy(dict(doc)) for doc in docs}
    for change in changes:
        if change.collection != collection or change.document_id not in by_id:
            continue
        if change.kind == "delete":
            del by_id[change.document_id]
        else:
            for path, value in change.set_fields.items():
                _set_path(by_id[change.document_id], path, value)
    return sorted(by_id.values(), key=lambda d: d["_id"])


def apply_changes(snapshot: Snapshot, changes: Sequence[Change]) -> Snapshot:
    """Snapshot nuevo con los cambios aplicados en orden; el original no se modifica."""
    return Snapshot(
        movies=_apply(snapshot.movies, "movies", changes),
        reviews=_apply(snapshot.reviews, "reviews", changes),
    )
