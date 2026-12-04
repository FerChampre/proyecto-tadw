"""Grupos de películas por `imdb.id` y película canónica (06 §3 regla 3, spec A1).

Lo usan F2, F4 y F6. La canónica de un grupo es la de menor `_id`: como nunca se
borra, la elección no cambia aunque la curación se corte a mitad (P5).
"""

from collections import defaultdict
from collections.abc import Iterable
from typing import Any

from bson import ObjectId

from sanitizer.model import MISSING
from sanitizer.phases.common import Document, get_path


def group_by_imdb_id(movies: Iterable[Document]) -> list[list[Document]]:
    """Grupos de películas con el mismo `imdb.id`, cada uno ordenado por `_id`.

    Una película sin `imdb.id` forma su propio grupo: no se puede saber si está duplicada.
    Los grupos salen ordenados por el `_id` de su canónica, para que el orden sea estable.
    """
    by_key: dict[Any, list[Document]] = defaultdict(list)
    for movie in movies:
        imdb_id = get_path(movie, "imdb.id")
        key = ("_id", movie["_id"]) if imdb_id is MISSING or imdb_id is None else imdb_id
        by_key[key].append(movie)
    groups = [sorted(group, key=lambda m: m["_id"]) for group in by_key.values()]
    return sorted(groups, key=lambda g: g[0]["_id"])


def canonical_map(movies: Iterable[Document]) -> dict[ObjectId, ObjectId]:
    """`_id` de cada película → `_id` de la canónica de su grupo (ella misma si no hay copias)."""
    result: dict[ObjectId, ObjectId] = {}
    for group in group_by_imdb_id(movies):
        canonical = group[0]["_id"]
        for movie in group:
            result[movie["_id"]] = canonical
    return result
