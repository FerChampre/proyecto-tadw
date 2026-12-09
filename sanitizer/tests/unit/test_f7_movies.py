"""F7: normalización de `movies` (spec §5.7, casos F7.1 a F7.10)."""

import copy
from datetime import UTC, datetime
from typing import Any

import pytest
from bson import ObjectId
from bson.int64 import Int64

from sanitizer.model import Action, Category, Change
from sanitizer.phases.common import Snapshot
from sanitizer.phases.f7_movies import plan
from sanitizer.record_id import record_id
from tests.support.clock import NOW

M1 = ObjectId("573a13a4f29313caabd10521")
M2 = ObjectId("573a13a4f29313caabd10522")


def movie(**overrides: Any) -> dict[str, Any]:
    """Película ya normalizada; `overrides` reemplaza campos y `None` en `drop` los quita."""
    doc: dict[str, Any] = {
        "_id": M1,
        "title": "Heat",
        "year": 1995,
        "runtime": 170,
        "genres": ["Crime", "Drama"],
        "released": datetime(1995, 12, 15, tzinfo=UTC),
        "imdb": {"id": 113277, "rating": 8.3, "votes": 600000},
    }
    doc.update(overrides)
    return doc


def run(*movies: dict[str, Any]) -> list[Change]:
    return plan(Snapshot(movies=list(movies), reviews=[]), NOW)


def assert_set(
    change: Change,
    *,
    document_id: ObjectId = M1,
    field: str,
    category: Category,
    before: Any,
    after: Any,
) -> None:
    assert change.collection == "movies"
    assert change.kind == "set"
    assert change.document_id == document_id
    assert change.set_fields == {field: after}
    assert type(change.set_fields[field]) is type(after)
    rec = change.record
    assert rec.record_id == record_id("movies", str(document_id), field, category)
    assert rec.category is category
    assert rec.action is Action.NORMALIZED
    assert rec.collection == "movies"
    assert rec.document_id == str(document_id)
    assert rec.field == field
    assert rec.before == before
    assert rec.after == after
    assert type(rec.after) is type(after)
    assert rec.source == "rule"
    assert rec.justification is None


def test_F7_1_year_con_basura_pasa_a_entero() -> None:
    changes = run(movie(year="2010è"))
    assert len(changes) == 1
    assert_set(changes[0], field="year", category=Category.INVALID_YEAR, before="2010è", after=2010)


def test_F7_2_year_nulo_se_recupera_desde_released() -> None:
    changes = run(movie(year=None, released=datetime(2001, 6, 29, tzinfo=UTC)))
    assert len(changes) == 1
    assert_set(changes[0], field="year", category=Category.INVALID_YEAR, before=None, after=2001)


def test_F7_3_runtime_irrecuperable_sin_cambio() -> None:
    assert run(movie(runtime=None)) == []


def test_F7_4_year_irrecuperable_sin_released_pasa_a_nulo() -> None:
    doc = movie(year="unknown")
    del doc["released"]
    changes = run(doc)
    assert len(changes) == 1
    assert_set(
        changes[0], field="year", category=Category.INVALID_YEAR, before="unknown", after=None
    )


def test_F7_5_imdb_rating_entero_pasa_a_double() -> None:
    changes = run(movie(imdb={"id": 113277, "rating": 7, "votes": 600000}))
    assert len(changes) == 1
    assert_set(
        changes[0],
        field="imdb.rating",
        category=Category.INVALID_IMDB_RATING,
        before=7,
        after=7.0,
    )
    assert type(changes[0].record.before) is int


def test_F7_6_imdb_rating_double_sin_cambio() -> None:
    assert run(movie(imdb={"id": 1, "rating": 7.2, "votes": 10})) == []


def test_F7_7_pelicula_ya_normalizada_sin_registros() -> None:
    assert run(movie()) == []


def test_F7_8_title_y_year_sucios_dan_dos_registros() -> None:
    changes = run(movie(title="  The   Matrix ", year="1999 "))
    assert len(changes) == 2
    assert_set(
        changes[0],
        field="title",
        category=Category.TITLE_WHITESPACE,
        before="  The   Matrix ",
        after="The Matrix",
    )
    assert_set(changes[1], field="year", category=Category.INVALID_YEAR, before="1999 ", after=1999)


def test_F7_9_sin_genres_se_guarda_lista_vacia() -> None:
    doc = movie()
    del doc["genres"]
    changes = run(doc)
    assert len(changes) == 1
    assert_set(
        changes[0], field="genres", category=Category.MALFORMED_GENRES, before=None, after=[]
    )


def test_F7_10_sin_cast_sigue_sin_cast() -> None:
    doc = movie()
    assert "cast" not in doc
    assert run(doc) == []


def test_F7_title_irrecuperable_lanza_value_error() -> None:
    for title in ("   ", "", None, 42):
        with pytest.raises(ValueError, match="title"):
            run(movie(title=title))
    doc = movie()
    del doc["title"]
    with pytest.raises(ValueError, match="title"):
        run(doc)


def test_F7_campos_ausentes_no_se_materializan() -> None:
    doc = movie()
    for field in ("year", "runtime", "released"):
        del doc[field]
    doc["imdb"] = {"id": 1}
    assert run(doc) == []


def test_F7_runtime_y_votes_en_texto_se_normalizan() -> None:
    changes = run(movie(runtime="2h 10m", imdb={"id": 1, "rating": 8.3, "votes": "1,234"}))
    assert len(changes) == 2
    assert_set(
        changes[0],
        field="runtime",
        category=Category.INVALID_RUNTIME,
        before="2h 10m",
        after=130,
    )
    assert_set(
        changes[1],
        field="imdb.votes",
        category=Category.INVALID_IMDB_VOTES,
        before="1,234",
        after=1234,
    )


def test_F7_int64_ya_valido_sin_cambio() -> None:
    assert run(movie(runtime=Int64(170), imdb={"id": 1, "rating": 8.3, "votes": Int64(5)})) == []


def test_F7_orden_de_campos_y_de_documentos() -> None:
    sucia = movie(
        title=" Heat ",
        year="1995",
        runtime="170 min",
        genres="Crime|Drama",
        imdb={"id": 1, "rating": "8.3", "votes": "5"},
    )
    otra = movie(_id=M2, year="1999")
    changes = run(otra, sucia)
    assert [(c.document_id, c.record.field) for c in changes] == [
        (M1, "title"),
        (M1, "year"),
        (M1, "runtime"),
        (M1, "genres"),
        (M1, "imdb.rating"),
        (M1, "imdb.votes"),
        (M2, "year"),
    ]
    assert [c.record.category for c in changes[:6]] == [
        Category.TITLE_WHITESPACE,
        Category.INVALID_YEAR,
        Category.INVALID_RUNTIME,
        Category.MALFORMED_GENRES,
        Category.INVALID_IMDB_RATING,
        Category.INVALID_IMDB_VOTES,
    ]


def apply(doc: dict[str, Any], changes: list[Change]) -> dict[str, Any]:
    """Aplica a mano los `set` de una película (rutas con punto)."""
    result = copy.deepcopy(doc)
    for change in changes:
        if change.document_id != doc["_id"]:
            continue
        for path, value in change.set_fields.items():
            target = result
            *parents, leaf = path.split(".")
            for part in parents:
                target = target.setdefault(part, {})
            target[leaf] = value
    return result


def test_F7_idempotencia() -> None:
    sucia = movie(
        title="  The   Matrix ",
        year="unknown",
        runtime="2h",
        genres="Crime, Drama / Foo",
        imdb={"id": 1, "rating": 7, "votes": "1,000"},
    )
    del sucia["released"]
    sin_genres = movie(_id=M2, year=None)
    del sin_genres["genres"]
    movies = [sucia, sin_genres]
    changes = run(*movies)
    assert changes
    curadas = [apply(m, changes) for m in movies]
    assert run(*curadas) == []
