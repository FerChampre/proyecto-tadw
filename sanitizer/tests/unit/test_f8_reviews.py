"""F8: normalización de `reviews` y comentarios basura (spec §5.8, casos F8.1 a F8.7)."""

import copy
from datetime import UTC, datetime
from typing import Any

from bson import ObjectId
from bson.int64 import Int64

from sanitizer.model import Action, Category, Change
from sanitizer.phases.common import Snapshot
from sanitizer.phases.f8_reviews import plan
from sanitizer.record_id import record_id
from tests.support.clock import NOW

M1 = ObjectId("573a13a4f29313caabd10521")
R1 = ObjectId("573a13a4f29313caabd20001")
R2 = ObjectId("573a13a4f29313caabd20002")


def review(**overrides: Any) -> dict[str, Any]:
    """Reseña ya normalizada; `overrides` reemplaza campos."""
    doc: dict[str, Any] = {
        "_id": R1,
        "user_id": "usr_0001",
        "user_email": "x@example.com",
        "movie_id": M1,
        "rating": 4,
        "comment": "Muy buena película",
        "date": datetime(2024, 1, 1, tzinfo=UTC),
    }
    doc.update(overrides)
    return doc


def run(*reviews: dict[str, Any]) -> list[Change]:
    return plan(Snapshot(movies=[], reviews=list(reviews)), NOW)


def assert_set(
    change: Change,
    *,
    document_id: ObjectId = R1,
    field: str,
    category: Category,
    before: Any,
    after: Any,
    after_json: Any = None,
) -> None:
    """`after` es el valor guardado; `after_json` el del registro si difiere (fechas)."""
    assert change.collection == "reviews"
    assert change.kind == "set"
    assert change.document_id == document_id
    assert change.set_fields == {field: after}
    assert type(change.set_fields[field]) is type(after)
    rec = change.record
    assert rec.record_id == record_id("reviews", str(document_id), field, category)
    assert rec.category is category
    assert rec.action is Action.NORMALIZED
    assert rec.collection == "reviews"
    assert rec.document_id == str(document_id)
    assert rec.field == field
    assert rec.before == before
    assert rec.after == (after if after_json is None else after_json)
    assert rec.source == "rule"
    assert rec.justification is None


def test_F8_1_rating_string_pasa_a_entero() -> None:
    changes = run(review(rating="4"))
    assert len(changes) == 1
    assert_set(changes[0], field="rating", category=Category.RATING_WRONG_TYPE, before="4", after=4)


def test_F8_2_date_en_milisegundos_pasa_a_fecha() -> None:
    changes = run(review(date=Int64(1707057516000)))
    assert len(changes) == 1
    assert_set(
        changes[0],
        field="date",
        category=Category.INVALID_DATE,
        before=1707057516000,
        after=datetime(2024, 2, 4, 14, 38, 36, tzinfo=UTC),
        after_json="2024-02-04T14:38:36Z",
    )


def test_F8_3_date_dia_mes_anio_pasa_a_fecha() -> None:
    changes = run(review(date="06/04/2024"))
    assert len(changes) == 1
    assert_set(
        changes[0],
        field="date",
        category=Category.INVALID_DATE,
        before="06/04/2024",
        after=datetime(2024, 4, 6, tzinfo=UTC),
        after_json="2024-04-06T00:00:00Z",
    )


def test_F8_4_date_ilegible_pasa_a_nulo() -> None:
    changes = run(review(date="yesterday"))
    assert len(changes) == 1
    assert_set(
        changes[0], field="date", category=Category.INVALID_DATE, before="yesterday", after=None
    )


def test_F8_5_date_futura_pasa_al_momento_de_referencia() -> None:
    changes = run(review(date=datetime(2027, 4, 11, tzinfo=UTC)))
    assert len(changes) == 1
    assert_set(
        changes[0],
        field="date",
        category=Category.INVALID_DATE,
        before="2027-04-11T00:00:00Z",
        after=NOW,
        after_json="2026-12-04T00:00:00Z",
    )


def test_F8_8_date_futura_en_texto_un_solo_registro() -> None:
    changes = run(review(date="2027-01-05"))
    assert len(changes) == 1
    assert_set(
        changes[0],
        field="date",
        category=Category.INVALID_DATE,
        before="2027-01-05",
        after=NOW,
        after_json="2026-12-04T00:00:00Z",
    )


def test_F8_9_date_igual_al_momento_de_referencia_no_cambia() -> None:
    assert run(review(date=NOW)) == []


def test_F8_6_comentario_basura_pasa_a_nulo_y_conserva_rating() -> None:
    changes = run(review(comment="N/A", rating=3))
    assert len(changes) == 1
    assert_set(
        changes[0], field="comment", category=Category.SPAM_COMMENT, before="N/A", after=None
    )
    assert "rating" not in changes[0].set_fields


def test_F8_7_comentario_basura_con_espacios_y_mayusculas() -> None:
    changes = run(review(comment="  OK "))
    assert len(changes) == 1
    assert_set(
        changes[0], field="comment", category=Category.SPAM_COMMENT, before="  OK ", after=None
    )


def test_F8_resena_ya_normalizada_sin_cambios() -> None:
    assert run(review()) == []


def test_F8_rating_que_no_es_string_valido_no_se_toca() -> None:
    for rating in (None, 0, 7, "7", "abc", 4.0, True):
        assert run(review(rating=rating)) == []


def test_F8_campos_ausentes_no_se_materializan() -> None:
    doc = review()
    for field in ("rating", "date", "comment"):
        del doc[field]
    assert run(doc) == []


def test_F8_nulos_se_quedan_nulos() -> None:
    assert run(review(comment=None, date=None, rating=None)) == []


def test_F8_comentario_none_no_es_spam_pero_texto_normal_se_conserva() -> None:
    assert run(review(comment="Una película okay")) == []


def test_F8_nunca_toca_rating_source() -> None:
    changes = run(review(rating="4", date="06/04/2024", comment="n/a", rating_source="llm"))
    assert len(changes) == 3
    for change in changes:
        assert "rating_source" not in change.set_fields
        assert change.record.field != "rating_source"


def test_F8_orden_de_campos_y_de_documentos() -> None:
    sucia = review(rating="5", date="06/04/2024", comment="test")
    otra = review(_id=R2, comment="idk")
    changes = run(otra, sucia)
    assert [(c.document_id, c.record.field) for c in changes] == [
        (R1, "rating"),
        (R1, "date"),
        (R1, "comment"),
        (R2, "comment"),
    ]
    assert [c.record.category for c in changes[:3]] == [
        Category.RATING_WRONG_TYPE,
        Category.INVALID_DATE,
        Category.SPAM_COMMENT,
    ]


def test_F8_idempotencia() -> None:
    reviews = [
        review(rating="4", date=Int64(1707057516000), comment="  OK "),
        review(_id=R2, date="yesterday", comment="N/A"),
    ]
    changes = run(*reviews)
    assert changes
    curadas = []
    for doc in reviews:
        nueva = copy.deepcopy(doc)
        for change in changes:
            if change.document_id == doc["_id"]:
                nueva.update(change.set_fields)
        curadas.append(nueva)
    assert run(*curadas) == []
