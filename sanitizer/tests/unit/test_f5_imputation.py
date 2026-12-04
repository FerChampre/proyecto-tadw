"""F5: imputación con el LLM, parte pura (spec §5.5, A4, A7, A2).

F5.7 (503 del adaptador) se prueba en el cliente (T18) y en integración (T23).
"""

from datetime import UTC, datetime

from bson import ObjectId

from sanitizer.model import Action, Category
from sanitizer.phases.common import Snapshot
from sanitizer.phases.f5_imputation import request_items, select, to_changes
from sanitizer.record_id import record_id
from tests.support.memory import apply_changes

M1 = ObjectId("573a13a4f29313caabd10001")
R1 = ObjectId("6af3753e68313c9a2da20001")
R2 = ObjectId("6af3753e68313c9a2da20002")
R3 = ObjectId("6af3753e68313c9a2da20003")
JUST = "Elogia el guion y las actuaciones."


def review(_id: ObjectId, rating: object, **fields: object) -> dict:
    base = {
        "_id": _id,
        "movie_id": M1,
        "user_id": "usr_0042",
        "user_name": "Ana",
        "user_email": "ana@example.com",
        "rating": rating,
        "comment": "A thoroughly engaging and well-crafted movie.",
        "date": datetime(2024, 1, 10, tzinfo=UTC),
    }
    return base | fields


def ok(_id: ObjectId, rating: int) -> dict:
    return {"id": str(_id), "rating": rating, "justification": JUST, "error": None}


def test_F5_1_rating_nulo_se_imputa() -> None:
    r = review(R1, None)
    (change,) = to_changes([r], [ok(R1, 4)])
    assert change.kind == "set" and change.collection == "reviews" and change.document_id == R1
    assert change.set_fields == {"rating": 4, "rating_source": "llm"}
    record = change.record
    assert record.category is Category.MISSING_RATING and record.action is Action.IMPUTED
    assert record.field == "rating" and record.before is None and record.after == 4
    assert record.source == "llm" and record.justification == JUST
    assert record.record_id == record_id("reviews", str(R1), "rating", "missing_rating")


def test_F5_1_rating_ausente_es_missing_rating() -> None:
    r = review(R1, None)
    del r["rating"]
    (change,) = to_changes([r], [ok(R1, 2)])
    assert change.record.category is Category.MISSING_RATING and change.record.before is None


def test_F5_2_rating_fuera_de_rango_se_imputa_en_un_solo_paso() -> None:
    r = review(R1, 999)
    (change,) = to_changes([r], [ok(R1, 2)])
    assert change.set_fields == {"rating": 2, "rating_source": "llm"}
    record = change.record
    assert record.category is Category.RATING_OUT_OF_RANGE and record.action is Action.IMPUTED
    assert record.before == 999 and record.after == 2
    assert record.record_id == record_id("reviews", str(R1), "rating", "rating_out_of_range")


def test_F5_2_string_invalido_es_fuera_de_rango() -> None:
    (change,) = to_changes([review(R1, "7")], [ok(R1, 3)])
    assert change.record.category is Category.RATING_OUT_OF_RANGE and change.record.before == "7"


def test_F5_3_invalid_output_elimina_la_resena() -> None:
    r = review(R1, None)
    item = {"id": str(R1), "rating": None, "justification": None, "error": "invalid_output"}
    (change,) = to_changes([r], [item])
    assert change.kind == "delete" and change.document_id == R1
    record = change.record
    assert record.category is Category.MISSING_RATING and record.action is Action.DELETED
    assert record.field is None and record.after is None
    assert record.before["id"] == str(R1) and record.before["user_email"] == "ana@example.com"
    assert record.source == "rule" and record.justification is None
    assert record.record_id == record_id("reviews", str(R1), None, "missing_rating")


def test_F5_4_resena_ausente_en_la_respuesta_se_elimina() -> None:
    r1, r2 = review(R1, None), review(R2, 0)
    changes = to_changes([r1, r2], [ok(R1, 5)])
    assert [(c.document_id, c.kind) for c in changes] == [(R1, "set"), (R2, "delete")]
    assert changes[1].record.category is Category.RATING_OUT_OF_RANGE


def test_F5_5_nota_fuera_de_rango_o_sin_justificacion_se_elimina() -> None:
    reviews = [review(R1, None), review(R2, None), review(R3, None)]
    response = [
        {"id": str(R1), "rating": 7, "justification": JUST, "error": None},
        {"id": str(R2), "rating": 3, "error": None},  # sin justificación
        {"id": str(R3), "rating": True, "justification": JUST, "error": None},  # bool
    ]
    assert [c.kind for c in to_changes(reviews, response)] == ["delete"] * 3


def test_F5_5_justificacion_en_blanco_o_error_con_nota_se_elimina() -> None:
    reviews = [review(R1, None), review(R2, None)]
    response = [
        {"id": str(R1), "rating": 3, "justification": "   ", "error": None},
        {"id": str(R2), "rating": 3, "justification": JUST, "error": "invalid_output"},
    ]
    assert [c.kind for c in to_changes(reviews, response)] == ["delete", "delete"]


def test_F5_6_sin_texto_util_se_elimina_sin_llamar_al_llm() -> None:
    r = review(R1, 6, comment="...")
    selection = select(Snapshot(movies=[], reviews=[r]))
    assert selection.to_infer == []
    (change,) = selection.without_text
    assert change.kind == "delete" and change.document_id == R1
    assert change.record.category is Category.RATING_OUT_OF_RANGE
    assert change.record.action is Action.DELETED and change.record.source == "rule"


def test_F5_6_comentario_nulo_o_ausente_tampoco_es_texto_util() -> None:
    r1 = review(R1, None, comment=None)
    r2 = review(R2, None)
    del r2["comment"]
    selection = select(Snapshot(movies=[], reviews=[r1, r2]))
    assert selection.to_infer == []
    assert [c.document_id for c in selection.without_text] == [R1, R2]
    assert all(c.record.category is Category.MISSING_RATING for c in selection.without_text)


def test_F5_9_rating_string_valido_no_va_al_llm() -> None:
    selection = select(Snapshot(movies=[], reviews=[review(R1, "4"), review(R2, " 5 ")]))
    assert selection.to_infer == [] and selection.without_text == []


def test_select_ordena_por_id_y_separa() -> None:
    reviews = [review(R3, None), review(R2, 4), review(R1, -1), review(ObjectId(), 3.5)]
    selection = select(Snapshot(movies=[], reviews=reviews))
    assert [r["_id"] for r in selection.to_infer][:2] == [R1, R3]
    assert len(selection.to_infer) == 3  # el 3.5 también: no es un entero 1..5


def test_request_items_formato_05() -> None:
    r = review(R1, None)
    assert request_items([r]) == [(str(R1), "A thoroughly engaging and well-crafted movie.")]


def test_id_no_pedido_o_repetido_se_ignora() -> None:
    r = review(R1, None)
    response = [ok(R2, 1), ok(R1, 4), ok(R1, 1)]
    (change,) = to_changes([r], response)
    assert change.set_fields["rating"] == 4


def test_idempotencia() -> None:
    reviews = [review(R1, None), review(R2, 999), review(R3, 0, comment="ok")]
    snapshot = Snapshot(movies=[], reviews=reviews)
    selection = select(snapshot)
    changes = selection.without_text + to_changes(
        selection.to_infer, [ok(R1, 4), {"id": str(R2), "error": "invalid_output"}]
    )
    after = apply_changes(snapshot, changes)
    assert [(r["_id"], r["rating"], r.get("rating_source")) for r in after.reviews] == [
        (R1, 4, "llm")
    ]
    assert select(after) == select(Snapshot(movies=[], reviews=[]))
