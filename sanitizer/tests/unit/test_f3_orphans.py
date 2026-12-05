"""F3: reseñas huérfanas (spec §5.3, casos F3.1 a F3.3)."""

from datetime import UTC, datetime
from typing import Any

from bson import ObjectId

from sanitizer.model import Action, Category, Change
from sanitizer.phases.common import Snapshot
from sanitizer.phases.f3_orphans import plan
from sanitizer.record_id import record_id
from tests.support.clock import NOW

M1 = ObjectId("573a13a4f29313caabd10521")
M2 = ObjectId("573a13a4f29313caabd10522")  # copia duplicada, existe
M_BORRADA = ObjectId("573a13a4f29313caabd10599")  # eliminada en F2
M_INEXISTENTE = ObjectId("573a13a4f29313caabd10598")
R1 = ObjectId("573a13a4f29313caabd20001")
R2 = ObjectId("573a13a4f29313caabd20002")
R3 = ObjectId("573a13a4f29313caabd20003")


def movie(_id: ObjectId, imdb_id: int) -> dict[str, Any]:
    return {"_id": _id, "title": "Heat", "imdb": {"id": imdb_id}}


def review(_id: ObjectId, movie_id: ObjectId) -> dict[str, Any]:
    return {
        "_id": _id,
        "user_id": "usr_0001",
        "user_email": "x@example.com",
        "movie_id": movie_id,
        "rating": 4,
        "comment": "Muy buena",
        "date": datetime(2024, 1, 1, tzinfo=UTC),
    }


def assert_deleted(change: Change, doc: dict[str, Any]) -> None:
    assert change.collection == "reviews"
    assert change.kind == "delete"
    assert change.document_id == doc["_id"]
    assert change.set_fields == {}
    rec = change.record
    assert rec.record_id == record_id("reviews", str(doc["_id"]), None, "orphan_review")
    assert rec.category is Category.ORPHAN_REVIEW
    assert rec.action is Action.DELETED
    assert rec.collection == "reviews"
    assert rec.document_id == str(doc["_id"])
    assert rec.field is None
    assert rec.before == {
        "id": str(doc["_id"]),
        "user_id": "usr_0001",
        "user_email": "x@example.com",
        "movie_id": str(doc["movie_id"]),
        "rating": 4,
        "comment": "Muy buena",
        "date": "2024-01-01T00:00:00Z",
    }
    assert rec.after is None
    assert rec.source == "rule"
    assert rec.justification is None


def test_F3_1_movie_id_inexistente_se_elimina() -> None:
    doc = review(R1, M_INEXISTENTE)
    changes = plan(Snapshot(movies=[movie(M1, 1)], reviews=[doc]), NOW)
    assert len(changes) == 1
    assert_deleted(changes[0], doc)


def test_F3_2_movie_id_de_copia_duplicada_no_es_huerfana() -> None:
    movies = [movie(M1, 1), movie(M2, 1)]
    assert plan(Snapshot(movies=movies, reviews=[review(R1, M2)]), NOW) == []


def test_F3_3_movie_id_de_pelicula_eliminada_en_F2_se_elimina() -> None:
    # El snapshot ya no tiene la película borrada en F2.
    doc = review(R1, M_BORRADA)
    changes = plan(Snapshot(movies=[movie(M1, 1)], reviews=[doc]), NOW)
    assert len(changes) == 1
    assert_deleted(changes[0], doc)


def test_F3_resena_sin_movie_id_es_huerfana() -> None:
    doc = review(R1, M1)
    del doc["movie_id"]
    changes = plan(Snapshot(movies=[movie(M1, 1)], reviews=[doc]), NOW)
    assert [c.document_id for c in changes] == [R1]


def test_F3_sale_ordenado_por_id() -> None:
    reviews = [review(R3, M_INEXISTENTE), review(R2, M1), review(R1, M_BORRADA)]
    changes = plan(Snapshot(movies=[movie(M1, 1)], reviews=reviews), NOW)
    assert [c.document_id for c in changes] == [R1, R3]


def test_F3_idempotencia() -> None:
    reviews = [review(R1, M_INEXISTENTE), review(R2, M1), review(R3, M_BORRADA)]
    snapshot = Snapshot(movies=[movie(M1, 1)], reviews=reviews)
    deleted = {c.document_id for c in plan(snapshot, NOW)}
    restantes = [r for r in reviews if r["_id"] not in deleted]
    assert [r["_id"] for r in restantes] == [R2]
    assert plan(Snapshot(movies=snapshot.movies, reviews=restantes), NOW) == []
