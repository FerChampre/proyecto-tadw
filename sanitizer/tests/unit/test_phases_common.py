"""Piezas comunes de las fases y película canónica (T09, parte compartida)."""

from bson import ObjectId

from sanitizer.model import MISSING, Action, Category
from sanitizer.phases.canonical import canonical_map, group_by_imdb_id
from sanitizer.phases.common import delete_change, get_path, set_change
from sanitizer.record_id import record_id

M1 = ObjectId("573a13a4f29313caabd10521")
M2 = ObjectId("573a13a4f29313caabd10522")
M3 = ObjectId("573a13a4f29313caabd10523")
M4 = ObjectId("573a13a4f29313caabd10524")


def test_get_path() -> None:
    doc = {"imdb": {"rating": 7, "votes": None}}
    assert get_path(doc, "imdb.rating") == 7
    assert get_path(doc, "imdb.votes") is None
    assert get_path(doc, "imdb.id") is MISSING
    assert get_path(doc, "title") is MISSING
    assert get_path({"imdb": "x"}, "imdb.rating") is MISSING


def test_la_canonica_es_la_de_menor_id() -> None:
    movies = [
        {"_id": M3, "imdb": {"id": 1}},
        {"_id": M1, "imdb": {"id": 1}},
        {"_id": M2, "imdb": {"id": 2}},
    ]
    assert canonical_map(movies) == {M1: M1, M3: M1, M2: M2}
    groups = group_by_imdb_id(movies)
    assert [[m["_id"] for m in g] for g in groups] == [[M1, M3], [M2]]


def test_sin_imdb_id_cada_pelicula_es_su_propio_grupo() -> None:
    movies = [{"_id": M1}, {"_id": M2, "imdb": {}}, {"_id": M3, "imdb": {"id": None}}]
    assert canonical_map(movies) == {M1: M1, M2: M2, M3: M3}


def test_delete_change_lleva_el_documento_completo() -> None:
    doc = {"_id": M4, "user_id": "usr_0000", "user_email": "", "rating": 3}
    change = delete_change("reviews", doc, Category.ANONYMOUS_REVIEW)
    assert change.kind == "delete" and change.document_id == M4 and change.set_fields == {}
    record = change.record
    assert record.action is Action.DELETED and record.field is None and record.after is None
    assert record.before == {"id": str(M4), "user_id": "usr_0000", "user_email": "", "rating": 3}
    assert record.record_id == record_id("reviews", str(M4), None, "anonymous_review")


def test_set_change_con_campo_ausente() -> None:
    change = set_change("movies", M1, "genres", MISSING, [], Category.MALFORMED_GENRES)
    assert change.set_fields == {"genres": []}
    assert change.record.before is None and change.record.after == []
    assert change.record.action is Action.NORMALIZED and change.record.source == "rule"
