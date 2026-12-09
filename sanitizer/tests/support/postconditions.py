"""Postcondiciones de la curación (spec §8), verificadas con consultas a Mongo.

Es una verificación independiente: **no importa nada de `sanitizer`**. Lo que necesita
(catálogo de géneros, comentarios basura, rango de usuarios) está redeclarado acá con la
fuente de cada dato. Cada función devuelve una lista de violaciones legibles que empiezan
con el número de la postcondición (`"8: reseña 6af3... con user_id 'usr_0000'"`). Lista
vacía = todo bien.
"""

from collections import Counter
from collections.abc import Callable, Iterable
from datetime import UTC, datetime
from typing import Any

from bson.int64 import Int64
from pymongo.database import Database
from pymongo.errors import OperationFailure

# Catálogo cerrado de géneros: 01-modelo-canonico.md §3.1.1.
GENRES = [
    "Action", "Adventure", "Animation", "Biography", "Comedy", "Crime", "Documentary",
    "Drama", "Family", "Fantasy", "Film-Noir", "History", "Horror", "Music", "Musical",
    "Mystery", "News", "Romance", "Sci-Fi", "Short", "Sport", "Talk-Show", "Thriller",
    "War", "Western",
]  # fmt: skip

# Comentarios basura, ya en minúsculas y sin espacios en los extremos: spec §5.8 (A3) y
# 06-reglas-de-curacion.md §3, regla 4.
SPAM_COMMENTS = [
    "", "...", "???", "1234", "none", "ok", "no comment", "idk", "asdf", "nice", "good",
    "movie", "asdfghjkl", "n/a", "test",
]  # fmt: skip

MIN_YEAR = 1870  # 01 §3.1
# Título sin espacios en los extremos ni dobles. `\z` y no `$`: en PCRE, `$` acepta un salto
# de línea final.
TITLE_PATTERN = r"^\S+( \S+)*\z"
# `usr_0001` a `usr_2000` (01 §2.2).
USER_ID_PATTERN = r"^usr_(000[1-9]|00[1-9][0-9]|0[1-9][0-9]{2}|1[0-9]{3}|2000)\z"

MAX_LISTED = 10  # cuántos documentos se nombran por postcondición


# --- Utilidades -----------------------------------------------------------


def _report(
    number: int, docs: list[dict[str, Any]], describe: Callable[[dict[str, Any]], str]
) -> list[str]:
    """Una línea por documento (hasta `MAX_LISTED`) y una final con cuántos más hay."""
    lines = [f"{number}: {describe(doc)}" for doc in docs[:MAX_LISTED]]
    if len(docs) > MAX_LISTED:
        lines.append(f"{number}: ... y {len(docs) - MAX_LISTED} más ({len(docs)} en total)")
    return lines


def _find(db: Database[Any], collection: str, query: dict[str, Any]) -> list[dict[str, Any]]:
    return list(db[collection].find(query))


def _has_unique_index(db: Database[Any], collection: str, key: dict[str, int]) -> bool:
    try:
        indexes = list(db[collection].list_indexes())
    except OperationFailure:  # la colección no existe
        return False
    return any(dict(index["key"]) == key and index.get("unique") is True for index in indexes)


def _movie(doc: dict[str, Any]) -> str:
    return f"película {doc['_id']}"


def _review(doc: dict[str, Any]) -> str:
    return f"reseña {doc['_id']}"


# --- Postcondiciones de `movies` (1 a 6) -----------------------------------


def _check_1(db: Database[Any]) -> list[str]:
    pipeline = [
        {"$group": {"_id": "$imdb.id", "ids": {"$push": "$_id"}, "n": {"$sum": 1}}},
        {"$match": {"n": {"$gt": 1}}},
    ]
    groups = list(db["movies"].aggregate(pipeline))
    problems = _report(
        1, groups, lambda g: f"imdb.id {g['_id']!r} repetido en {g['n']} películas {g['ids']}"
    )
    if not _has_unique_index(db, "movies", {"imdb.id": 1}):
        problems.append("1: falta el índice único movies {imdb.id: 1}")
    return problems


def _check_2(db: Database[Any]) -> list[str]:
    bad = _find(db, "movies", {"$nor": [{"title": {"$regex": TITLE_PATTERN}}]})
    return _report(2, bad, lambda d: f"{_movie(d)} con title {d.get('title')!r}")


def _check_3(db: Database[Any], reference_year: int) -> list[str]:
    valid = {"$type": ["int", "long"], "$gte": MIN_YEAR, "$lte": reference_year}
    bad = _find(
        db, "movies", {"year": {"$exists": True}, "$nor": [{"year": None}, {"year": valid}]}
    )
    return _report(3, bad, lambda d: f"{_movie(d)} con year {d['year']!r}")


def _check_4(db: Database[Any]) -> list[str]:
    valid = {"$type": ["int", "long"], "$gte": 1}
    bad = _find(
        db,
        "movies",
        {"runtime": {"$exists": True}, "$nor": [{"runtime": None}, {"runtime": valid}]},
    )
    return _report(4, bad, lambda d: f"{_movie(d)} con runtime {d['runtime']!r}")


def _check_5(db: Database[Any]) -> list[str]:
    not_array = _find(db, "movies", {"genres": {"$not": {"$type": "array"}}})
    outside = _find(db, "movies", {"genres": {"$elemMatch": {"$nin": GENRES}}})
    duplicated = list(
        db["movies"].aggregate(
            [
                {"$match": {"genres": {"$type": "array"}}},
                {"$match": {"$expr": {"$ne": [
                    {"$size": "$genres"}, {"$size": {"$setUnion": ["$genres", []]}},
                ]}}},
            ]
        )
    )  # fmt: skip
    return (
        _report(5, not_array, lambda d: f"{_movie(d)} con genres {d.get('genres', '<ausente>')!r}")
        + _report(
            5, outside, lambda d: f"{_movie(d)} con géneros fuera del catálogo {d['genres']!r}"
        )
        + _report(5, duplicated, lambda d: f"{_movie(d)} con géneros repetidos {d['genres']!r}")
    )


def _check_6(db: Database[Any]) -> list[str]:
    valid_rating = {"$type": "double", "$gte": 0, "$lte": 10}
    bad_rating = _find(
        db,
        "movies",
        {
            "imdb.rating": {"$exists": True},
            "$nor": [{"imdb.rating": None}, {"imdb.rating": valid_rating}],
        },
    )
    two_decimals = list(
        db["movies"].aggregate(
            [
                {"$match": {"imdb.rating": {"$type": "double"}}},
                {"$match": {"$expr": {"$ne": [{"$round": ["$imdb.rating", 1]}, "$imdb.rating"]}}},
            ]
        )
    )
    valid_votes = {"$type": ["int", "long"], "$gte": 0}
    bad_votes = _find(
        db,
        "movies",
        {
            "imdb.votes": {"$exists": True},
            "$nor": [{"imdb.votes": None}, {"imdb.votes": valid_votes}],
        },
    )
    return (
        _report(6, bad_rating, lambda d: f"{_movie(d)} con imdb.rating {d['imdb']['rating']!r}")
        + _report(6, two_decimals, lambda d: f"{_movie(d)} con imdb.rating de más de un decimal")
        + _report(6, bad_votes, lambda d: f"{_movie(d)} con imdb.votes {d['imdb']['votes']!r}")
    )  # fmt: skip


# --- Postcondiciones de `reviews` (7 a 13) ---------------------------------


def _check_7(db: Database[Any]) -> list[str]:
    orphans = list(
        db["reviews"].aggregate(
            [
                {"$lookup": {
                    "from": "movies", "localField": "movie_id", "foreignField": "_id", "as": "m",
                }},
                {"$match": {"m": {"$size": 0}}},
                {"$project": {"movie_id": 1}},
            ]
        )
    )  # fmt: skip
    return _report(
        7, orphans, lambda d: f"{_review(d)} con movie_id {d.get('movie_id')} inexistente"
    )


def _check_8(db: Database[Any]) -> list[str]:
    bad = _find(db, "reviews", {"$nor": [{"user_id": {"$regex": USER_ID_PATTERN}}]})
    return _report(8, bad, lambda d: f"{_review(d)} con user_id {d.get('user_id')!r}")


def _check_9(db: Database[Any]) -> list[str]:
    valid = {"$type": ["int", "long"], "$gte": 1, "$lte": 5}
    bad = _find(db, "reviews", {"$nor": [{"rating": valid}]})
    return _report(9, bad, lambda d: f"{_review(d)} con rating {d.get('rating', '<ausente>')!r}")


def _check_10(db: Database[Any]) -> list[str]:
    pipeline = [
        {"$group": {
            "_id": {"u": "$user_id", "m": "$movie_id"}, "ids": {"$push": "$_id"}, "n": {"$sum": 1},
        }},
        {"$match": {"n": {"$gt": 1}}},
    ]  # fmt: skip
    groups = list(db["reviews"].aggregate(pipeline))
    problems = _report(
        10,
        groups,
        lambda g: (
            f"{g['n']} reseñas {g['ids']} de {g['_id']['u']!r} sobre la película {g['_id']['m']}"
        ),
    )
    if not _has_unique_index(db, "reviews", {"user_id": 1, "movie_id": 1}):
        problems.append("10: falta el índice único reviews {user_id: 1, movie_id: 1}")
    return problems


def _check_11(db: Database[Any]) -> list[str]:
    bad = _find(
        db,
        "reviews",
        {"date": {"$exists": True}, "$nor": [{"date": None}, {"date": {"$type": "date"}}]},
    )
    return _report(11, bad, lambda d: f"{_review(d)} con date {d['date']!r}")


def _check_12(db: Database[Any]) -> list[str]:
    spam = list(
        db["reviews"].aggregate(
            [
                {"$match": {"comment": {"$type": "string"}}},
                {"$match": {"$expr": {"$in": [
                    {"$toLower": {"$trim": {"input": "$comment"}}}, SPAM_COMMENTS,
                ]}}},
            ]
        )
    )  # fmt: skip
    return _report(12, spam, lambda d: f"{_review(d)} con comentario basura {d['comment']!r}")


def _check_13(db: Database[Any]) -> list[str]:
    # A9: `rating_source` es "llm" o no está; nunca "user" ni null.
    bad = _find(db, "reviews", {"rating_source": {"$exists": True, "$ne": "llm"}})
    return _report(13, bad, lambda d: f"{_review(d)} con rating_source {d['rating_source']!r}")


# --- Validador (14) --------------------------------------------------------


def _check_14(db: Database[Any]) -> list[str]:
    problems = []
    for name in ("movies", "reviews"):
        infos = list(db.list_collections(filter={"name": name}))
        options = infos[0].get("options", {}) if infos else {}
        if not infos:
            problems.append(f"14: no existe la colección {name}")
        elif "$jsonSchema" not in options.get("validator", {}):
            problems.append(f"14: {name} no tiene el validador $jsonSchema")
        elif options.get("validationLevel") != "strict":
            problems.append(
                f"14: {name} con validationLevel {options.get('validationLevel')!r}, no 'strict'"
            )
    return problems


def _check_19(db: Database[Any], reference_time: datetime) -> list[str]:
    """Ninguna `date` posterior al momento de referencia de la curación (spec A15)."""
    future = _find(db, "reviews", {"date": {"$type": "date", "$gt": reference_time}})
    return _report(19, future, lambda d: f"{_review(d)} con date futura {d['date']!r}")


def check_database(
    db: Database[Any], reference_year: int, reference_time: datetime | None = None
) -> list[str]:
    """Postcondiciones 1 a 14 y, si se pasa `reference_time`, la 19."""
    return [
        *_check_1(db), *_check_2(db), *_check_3(db, reference_year), *_check_4(db),
        *_check_5(db), *_check_6(db), *_check_7(db), *_check_8(db), *_check_9(db),
        *_check_10(db), *_check_11(db), *_check_12(db), *_check_13(db), *_check_14(db),
        *(_check_19(db, reference_time) if reference_time is not None else []),
    ]  # fmt: skip


# --- Marca y estados (15) --------------------------------------------------


def check_state(db: Database[Any], states: list[str]) -> list[str]:
    """Postcondición 15. `states`: valores `state` leídos de `system.state`, en orden."""
    problems = []
    mark = db["curation"].find_one({"_id": "current"})
    if mark is None:
        problems.append("15: no existe la marca {_id: 'current'} en curation")
    elif "finished_at" not in mark:
        problems.append("15: la marca en curation no tiene finished_at")
    starts = [i for i, state in enumerate(states) if state == "curation_started"]
    if not starts:
        problems.append(f"15: system.state no tiene curation_started ({states})")
    elif "curation_finished" not in states[starts[-1] + 1 :]:
        problems.append(
            f"15: no hay curation_finished después del último curation_started ({states})"
        )
    return problems


# --- Auditoría (16 y 17) ---------------------------------------------------


def _kind(value: Any) -> str:
    """Tipo BSON aproximado; `int` e `Int64` son el mismo tipo."""
    if isinstance(value, bool):
        return "bool"
    if isinstance(value, int | Int64):
        return "int"
    if isinstance(value, float):
        return "double"
    if isinstance(value, datetime):
        return "date"
    if isinstance(value, list):
        return "array"
    if isinstance(value, dict):
        return "object"
    return type(value).__name__


def _same(a: Any, b: Any) -> bool:
    """Igualdad de valor **y** de tipo (`7` y `7.0` son distintos)."""
    kind = _kind(a)
    if kind != _kind(b):
        return False
    if kind == "array":
        return len(a) == len(b) and all(_same(x, y) for x, y in zip(a, b, strict=True))
    if kind == "object":
        return a.keys() == b.keys() and all(_same(a[k], b[k]) for k in a)
    if kind == "date":
        return _utc(a) == _utc(b)
    return bool(a == b)


def _utc(value: datetime) -> datetime:
    return value.replace(tzinfo=UTC) if value.tzinfo is None else value.astimezone(UTC)


def _flatten(doc: dict[str, Any], collection: str) -> dict[str, Any]:
    """Campos de primer nivel (sin `_id`); `imdb` se abre en `imdb.id`, `imdb.rating`..."""
    flat: dict[str, Any] = {}
    for key, value in doc.items():
        if key == "_id":
            continue
        if collection == "movies" and key == "imdb" and isinstance(value, dict):
            flat.update({f"imdb.{sub}": v for sub, v in value.items()})
        else:
            flat[key] = value
    return flat


_Key = tuple[str, str, str | None]  # (collection, document_id, field)


def _changes(
    collection: str, original: Iterable[dict[str, Any]], final: Iterable[dict[str, Any]]
) -> tuple[set[_Key], dict[_Key, Any]]:
    """Cambios esperados entre el original y el final, y los campos que aparecieron.

    Devuelve las claves `(collection, document_id, field)` que deberían tener un registro
    (`field` es `None` si se eliminó el documento) y, aparte, los campos que no estaban en el
    original y están en el final.
    """
    final_by_id = {str(d["_id"]): d for d in final}
    expected: set[_Key] = set()
    appeared: dict[_Key, Any] = {}
    for doc in original:
        doc_id = str(doc["_id"])
        if doc_id not in final_by_id:
            expected.add((collection, doc_id, None))
            continue
        before = _flatten(doc, collection)
        after = _flatten(final_by_id[doc_id], collection)
        for field in before.keys() | after.keys():
            if field in before and field in after and _same(before[field], after[field]):
                continue
            if collection == "reviews" and field == "rating_source" and after.get(field) == "llm":
                continue  # A2: el registro de la imputación de `rating` también cubre esto
            expected.add((collection, doc_id, field))
            if field not in before:
                appeared[(collection, doc_id, field)] = after[field]
    return expected, appeared


def _check_16(
    original_movies: list[dict[str, Any]],
    original_reviews: list[dict[str, Any]],
    final_movies: list[dict[str, Any]],
    final_reviews: list[dict[str, Any]],
    records: list[dict[str, Any]],
) -> list[str]:
    movie_keys, movie_new = _changes("movies", original_movies, final_movies)
    review_keys, review_new = _changes("reviews", original_reviews, final_reviews)
    expected = movie_keys | review_keys
    appeared = {**movie_new, **review_new}

    actual = Counter((r["collection"], r["document_id"], r.get("field") or None) for r in records)
    problems = []
    for key in sorted(expected | actual.keys(), key=str):
        collection, doc_id, field = key
        what = f"{collection} {doc_id}" + (
            f" campo {field!r}" if field else " (documento eliminado)"
        )
        if key in expected and actual[key] == 0:
            problems.append(f"16: falta el registro de {what}")
        elif key in expected and actual[key] > 1:
            problems.append(f"16: {actual[key]} registros de {what} (debe haber uno)")
        elif key not in expected:
            problems.append(f"16: registro de {what} sin cambio correspondiente")

    # A9: no aparecen campos que faltaban, salvo `genres`, `rating_source` (ya excluido arriba)
    # y los huecos que completa F6 desde una copia (`duplicate_movie` / `merged`).
    merged = {
        (r["collection"], r["document_id"], r.get("field") or None)
        for r in records
        if r["category"] == "duplicate_movie" and r["action"] == "merged"
    }
    for (collection, doc_id, field), value in appeared.items():
        if field == "genres" and collection == "movies":
            continue
        if (collection, doc_id, field) not in merged:
            problems.append(
                f"16: {collection} {doc_id} ganó el campo {field!r} ({value!r}) que no tenía"
            )
    return problems


def _check_17(
    original_reviews: list[dict[str, Any]],
    final_reviews: list[dict[str, Any]],
    records: list[dict[str, Any]],
) -> list[str]:
    """Cada reseña imputada en esta curación tiene un registro `imputed` del LLM con justificación.

    Una reseña que ya traía `rating_source: "llm"` del original se imputó en una corrida
    anterior (F5.8) y su registro no es de este conjunto.
    """
    originally_llm = {str(d["_id"]) for d in original_reviews if d.get("rating_source") == "llm"}
    imputed = {
        r["document_id"]
        for r in records
        if r["collection"] == "reviews"
        and r["action"] == "imputed"
        and r.get("source") == "llm"
        and isinstance(r.get("justification"), str)
        and r["justification"].strip()
    }
    return [
        f"17: reseña {d['_id']} con rating_source 'llm' sin registro imputed válido"
        for d in final_reviews
        if d.get("rating_source") == "llm" and str(d["_id"]) not in originally_llm | imputed
    ]


def check_audit(
    original_movies: list[dict[str, Any]],
    original_reviews: list[dict[str, Any]],
    db: Database[Any],
    records: list[dict[str, Any]],
) -> list[str]:
    """Postcondiciones 16 y 17.

    `records`: los objetos `record` de los mensajes `curation.change_applied` (01 §3.4), con
    al menos `category`, `action`, `collection`, `document_id`, `field`, `source` y
    `justification`.
    """
    final_movies = list(db["movies"].find())
    final_reviews = list(db["reviews"].find())
    return [
        *_check_16(original_movies, original_reviews, final_movies, final_reviews, records),
        *_check_17(original_reviews, final_reviews, records),
    ]


def check_all(
    original_movies: list[dict[str, Any]],
    original_reviews: list[dict[str, Any]],
    db: Database[Any],
    records: list[dict[str, Any]],
    states: list[str],
    reference_year: int,
    reference_time: datetime | None = None,
) -> list[str]:
    """Postcondiciones 1 a 17 y, si se pasa `reference_time`, la 19."""
    return [
        *check_database(db, reference_year, reference_time),
        *check_state(db, states),
        *check_audit(original_movies, original_reviews, db, records),
    ]
