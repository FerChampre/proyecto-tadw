"""F2: películas sin título (spec §5.2, casos F2.1 a F2.4)."""

from typing import Any

from bson import ObjectId

from sanitizer.model import Action, Category, Change
from sanitizer.phases.common import Snapshot
from sanitizer.phases.f2_missing_title import plan
from sanitizer.record_id import record_id
from tests.support.clock import NOW

M1 = ObjectId("573a13a4f29313caabd10521")
M2 = ObjectId("573a13a4f29313caabd10522")
M3 = ObjectId("573a13a4f29313caabd10523")


def movie(_id: ObjectId, title: Any, imdb_id: int | None = 100) -> dict[str, Any]:
    doc: dict[str, Any] = {"_id": _id, "title": title, "year": 1995}
    if imdb_id is not None:
        doc["imdb"] = {"id": imdb_id, "rating": 8.3, "votes": 10}
    return doc


def expected_before(doc: dict[str, Any]) -> dict[str, Any]:
    result = {k: v for k, v in doc.items() if k != "_id"}
    result["id"] = str(doc["_id"])
    return result


def assert_deleted(change: Change, doc: dict[str, Any]) -> None:
    assert change.collection == "movies"
    assert change.kind == "delete"
    assert change.document_id == doc["_id"]
    assert change.set_fields == {}
    rec = change.record
    assert rec.record_id == record_id("movies", str(doc["_id"]), None, "missing_title")
    assert rec.category is Category.MISSING_TITLE
    assert rec.action is Action.DELETED
    assert rec.collection == "movies"
    assert rec.document_id == str(doc["_id"])
    assert rec.field is None
    assert rec.before == expected_before(doc)
    assert rec.after is None
    assert rec.source == "rule"
    assert rec.justification is None


def test_F2_1_sin_copias_con_titulo_en_blanco_se_elimina() -> None:
    doc = movie(M1, "   ", imdb_id=None)
    changes = plan(Snapshot(movies=[doc], reviews=[]), NOW)
    assert len(changes) == 1
    assert_deleted(changes[0], doc)


def test_F2_2_canonica_sin_titulo_con_copia_con_titulo_no_se_elimina() -> None:
    movies = [movie(M1, ""), movie(M2, "Heat")]
    assert plan(Snapshot(movies=movies, reviews=[]), NOW) == []


def test_F2_3_canonica_con_titulo_y_copia_nula_no_se_elimina() -> None:
    movies = [movie(M1, "Heat"), movie(M2, None)]
    assert plan(Snapshot(movies=movies, reviews=[]), NOW) == []


def test_F2_4_grupo_sin_titulo_en_ninguna_copia_se_elimina_completo() -> None:
    m1, m2 = movie(M1, None), movie(M2, " \t ")
    changes = plan(Snapshot(movies=[m2, m1], reviews=[]), NOW)
    assert len(changes) == 2
    assert_deleted(changes[0], m1)
    assert_deleted(changes[1], m2)


def test_F2_4_se_eliminan_todas_las_copias_del_grupo() -> None:
    movies = [movie(M3, ""), movie(M1, None), movie(M2, "  ")]
    changes = plan(Snapshot(movies=movies, reviews=[]), NOW)
    assert [c.document_id for c in changes] == [M1, M2, M3]
    assert all(c.kind == "delete" for c in changes)


def test_F2_titulo_ausente_cuenta_como_sin_titulo() -> None:
    doc = movie(M1, "x", imdb_id=None)
    del doc["title"]
    changes = plan(Snapshot(movies=[doc], reviews=[]), NOW)
    assert [c.document_id for c in changes] == [M1]


def test_F2_pelicula_con_titulo_sucio_no_se_elimina() -> None:
    assert plan(Snapshot(movies=[movie(M1, "  Heat ")], reviews=[]), NOW) == []


def test_F2_no_mezcla_grupos_distintos() -> None:
    movies = [movie(M1, None, imdb_id=1), movie(M2, "Heat", imdb_id=2)]
    changes = plan(Snapshot(movies=movies, reviews=[]), NOW)
    assert [c.document_id for c in changes] == [M1]


def test_F2_idempotencia() -> None:
    movies = [movie(M1, None, imdb_id=1), movie(M2, "", imdb_id=1), movie(M3, "Heat", imdb_id=2)]
    changes = plan(Snapshot(movies=movies, reviews=[]), NOW)
    deleted = {c.document_id for c in changes}
    restantes = [m for m in movies if m["_id"] not in deleted]
    assert [m["_id"] for m in restantes] == [M3]
    assert plan(Snapshot(movies=restantes, reviews=[]), NOW) == []
