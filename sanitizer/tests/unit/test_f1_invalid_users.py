"""F1: reseñas de usuarios inválidos (spec §5.1, casos F1.1 a F1.4)."""

from datetime import UTC, datetime
from typing import Any

from bson import ObjectId

from sanitizer.model import Action, Category, Change
from sanitizer.phases.common import Snapshot
from sanitizer.phases.f1_invalid_users import plan
from sanitizer.record_id import record_id
from tests.support.clock import NOW

M1 = ObjectId("573a13a4f29313caabd10521")
R1 = ObjectId("573a13a4f29313caabd20001")
R2 = ObjectId("573a13a4f29313caabd20002")
R3 = ObjectId("573a13a4f29313caabd20003")


def review(_id: ObjectId, user_id: Any) -> dict[str, Any]:
    return {
        "_id": _id,
        "user_id": user_id,
        "user_email": "x@example.com",
        "movie_id": M1,
        "rating": 4,
        "comment": "Muy buena",
        "date": datetime(2024, 1, 1, tzinfo=UTC),
    }


def expected_before(doc: dict[str, Any]) -> dict[str, Any]:
    """Documento completo en JSON: `_id` pasa a `id` y la fecha a ISO."""
    return {
        "id": str(doc["_id"]),
        "user_id": doc["user_id"],
        "user_email": "x@example.com",
        "movie_id": str(M1),
        "rating": 4,
        "comment": "Muy buena",
        "date": "2024-01-01T00:00:00Z",
    }


def assert_deleted(change: Change, doc: dict[str, Any]) -> None:
    assert change.collection == "reviews"
    assert change.kind == "delete"
    assert change.document_id == doc["_id"]
    assert change.set_fields == {}
    rec = change.record
    assert rec.record_id == record_id("reviews", str(doc["_id"]), None, "anonymous_review")
    assert rec.category is Category.ANONYMOUS_REVIEW
    assert rec.action is Action.DELETED
    assert rec.collection == "reviews"
    assert rec.document_id == str(doc["_id"])
    assert rec.field is None
    assert rec.before == expected_before(doc)
    assert rec.after is None
    assert rec.source == "rule"
    assert rec.justification is None


def test_F1_1_usr_0000_se_elimina() -> None:
    doc = review(R1, "usr_0000")
    changes = plan(Snapshot(movies=[], reviews=[doc]), NOW)
    assert len(changes) == 1
    assert_deleted(changes[0], doc)


def test_F1_2_user_id_vacio_se_elimina() -> None:
    doc = review(R1, "")
    changes = plan(Snapshot(movies=[], reviews=[doc]), NOW)
    assert len(changes) == 1
    assert_deleted(changes[0], doc)


def test_F1_3_usr_4000_se_elimina() -> None:
    doc = review(R1, "usr_4000")
    changes = plan(Snapshot(movies=[], reviews=[doc]), NOW)
    assert len(changes) == 1
    assert_deleted(changes[0], doc)


def test_F1_4_usr_0001_sin_cambios() -> None:
    changes = plan(Snapshot(movies=[], reviews=[review(R1, "usr_0001")]), NOW)
    assert changes == []


def test_F1_user_id_ausente_o_nulo_se_elimina() -> None:
    sin_campo = review(R1, "usr_0001")
    del sin_campo["user_id"]
    nulo = review(R2, None)
    changes = plan(Snapshot(movies=[], reviews=[sin_campo, nulo]), NOW)
    assert [c.document_id for c in changes] == [R1, R2]
    assert all(c.kind == "delete" for c in changes)


def test_F1_sale_ordenado_por_id_y_solo_las_invalidas() -> None:
    docs = [review(R3, "usr_0000"), review(R2, "usr_0002"), review(R1, "")]
    changes = plan(Snapshot(movies=[], reviews=docs), NOW)
    assert [c.document_id for c in changes] == [R1, R3]


def test_F1_idempotencia() -> None:
    docs = [review(R1, "usr_0000"), review(R2, "usr_0002"), review(R3, "usr_4000")]
    changes = plan(Snapshot(movies=[], reviews=docs), NOW)
    deleted = {c.document_id for c in changes}
    restantes = [d for d in docs if d["_id"] not in deleted]
    assert [d["_id"] for d in restantes] == [R2]
    assert plan(Snapshot(movies=[], reviews=restantes), NOW) == []
