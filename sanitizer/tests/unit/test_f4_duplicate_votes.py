"""F4: votos duplicados (spec §5.4, A5). Un test por caso de la spec."""

from datetime import UTC, datetime

from bson import ObjectId

from sanitizer.model import Action, Category
from sanitizer.phases.common import Snapshot
from sanitizer.phases.f4_duplicate_votes import plan
from sanitizer.record_id import record_id
from tests.support.clock import NOW
from tests.support.memory import apply_changes

M1 = ObjectId("573a13a4f29313caabd10001")
M2 = ObjectId("573a13a4f29313caabd10002")
M3 = ObjectId("573a13a4f29313caabd10003")
RA = ObjectId("6af3753e68313c9a2da10001")
RB = ObjectId("6af3753e68313c9a2da10002")
RC = ObjectId("6af3753e68313c9a2da10003")
RD = ObjectId("6af3753e68313c9a2da10004")

MOVIES = [
    {"_id": M1, "title": "Heat", "imdb": {"id": 113277}},
    {"_id": M2, "title": "Heat", "imdb": {"id": 113277}},  # copia de M1
    {"_id": M3, "title": "Ran", "imdb": {"id": 89881}},
]


def review(_id: ObjectId, movie: ObjectId = M1, **fields: object) -> dict:
    base = {
        "_id": _id,
        "movie_id": movie,
        "user_id": "usr_0042",
        "user_name": "Ana",
        "user_email": "ana@example.com",
        "rating": 4,
        "comment": "A solid and well acted movie.",
        "date": datetime(2024, 1, 10, tzinfo=UTC),
    }
    return base | fields


def deleted_ids(reviews: list[dict]) -> list[ObjectId]:
    changes = plan(Snapshot(movies=MOVIES, reviews=reviews), NOW)
    assert all(c.kind == "delete" and c.collection == "reviews" for c in changes)
    return [c.document_id for c in changes]


def test_F4_1_gana_la_fecha_mas_reciente() -> None:
    a = review(RA, date=datetime(2024, 1, 10, tzinfo=UTC))
    b = review(RB, date=datetime(2024, 3, 2, tzinfo=UTC))
    assert deleted_ids([a, b]) == [RA]


def test_F4_2_una_fecha_irrecuperable_pierde() -> None:
    a = review(RA, date="yesterday")
    b = review(RB, date=datetime(2023, 5, 1, tzinfo=UTC))
    assert deleted_ids([a, b]) == [RA]


def test_F4_2_la_fecha_se_compara_normalizada() -> None:
    # "06/04/2024" es el 6 de abril: más reciente que el 1 de marzo.
    a = review(RA, date="06/04/2024")
    b = review(RB, date=datetime(2024, 3, 1, tzinfo=UTC))
    assert deleted_ids([a, b]) == [RB]


def test_F4_3_misma_fecha_gana_rating_valido() -> None:
    a = review(RA, rating=None)
    b = review(RB, rating=4)
    assert deleted_ids([b, a]) == [RA]


def test_F4_3_un_rating_string_valido_cuenta_como_valido() -> None:
    a = review(RA, rating="4")
    b = review(RB, rating=999)
    assert deleted_ids([a, b]) == [RB]


def test_F4_4_misma_fecha_y_rating_gana_comentario_util() -> None:
    a = review(RA, comment="ok")
    b = review(RB, comment="Great pacing and a memorable score.")
    assert deleted_ids([a, b]) == [RA]


def test_F4_5_todo_igual_gana_el_mayor_id() -> None:
    a = review(RA)
    b = review(RB)
    assert deleted_ids([b, a]) == [RA]


def test_F4_6_copia_y_canonica_son_el_mismo_grupo() -> None:
    a = review(RA, movie=M1, date=datetime(2024, 1, 10, tzinfo=UTC))
    b = review(RB, movie=M2, date=datetime(2024, 3, 2, tzinfo=UTC))
    assert deleted_ids([a, b]) == [RA]


def test_F4_7_grupo_de_tres() -> None:
    a = review(RA, date=datetime(2024, 1, 1, tzinfo=UTC))
    b = review(RB, date=datetime(2024, 6, 1, tzinfo=UTC))
    c = review(RC, movie=M2, date=datetime(2024, 3, 1, tzinfo=UTC))
    assert deleted_ids([a, b, c]) == [RA, RC]


def test_F4_8_fechas_futuras_empatan_en_el_momento_de_referencia() -> None:
    # Sin el ajuste, A (marzo de 2027) ganaría por fecha. Ajustadas, las dos valen NOW
    # y decide el criterio 2: B tiene rating válido y A necesitaría el LLM.
    a = review(RA, date=datetime(2027, 3, 1, tzinfo=UTC), rating=None)
    b = review(RB, date=datetime(2027, 1, 1, tzinfo=UTC), rating=4)
    assert deleted_ids([a, b]) == [RA]


def test_distinto_usuario_o_pelicula_no_es_duplicado() -> None:
    a = review(RA)
    b = review(RB, user_id="usr_0043")
    c = review(RC, movie=M3)
    assert deleted_ids([a, b, c]) == []


def test_resena_de_pelicula_inexistente_no_es_asunto_de_f4() -> None:
    # Las huérfanas las elimina F3, antes que F4.
    ghost = ObjectId("573a13a4f29313caabd19999")
    assert deleted_ids([review(RA, movie=ghost), review(RB, movie=ghost)]) == []


def test_registro_de_la_eliminacion() -> None:
    a = review(RA, date=datetime(2024, 1, 10, tzinfo=UTC))
    b = review(RB, date=datetime(2024, 3, 2, tzinfo=UTC))
    (change,) = plan(Snapshot(movies=MOVIES, reviews=[a, b]), NOW)
    record = change.record
    assert record.category is Category.DUPLICATE_VOTE and record.action is Action.DELETED
    assert record.collection == "reviews" and record.document_id == str(RA)
    assert record.field is None and record.after is None
    assert record.before["id"] == str(RA) and record.before["user_email"] == "ana@example.com"
    assert record.source == "rule" and record.justification is None
    assert record.record_id == record_id("reviews", str(RA), None, "duplicate_vote")


def test_idempotencia() -> None:
    reviews = [
        review(RA, date=datetime(2024, 1, 1, tzinfo=UTC)),
        review(RB, movie=M2, date=datetime(2024, 6, 1, tzinfo=UTC)),
        review(RC, user_id="usr_0007"),
        review(RD, user_id="usr_0007", rating=None),
    ]
    snapshot = Snapshot(movies=MOVIES, reviews=reviews)
    after = apply_changes(snapshot, plan(snapshot, NOW))
    assert [r["_id"] for r in after.reviews] == [RB, RC]
    assert plan(after, NOW) == []
