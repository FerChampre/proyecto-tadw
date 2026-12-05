"""F6: películas duplicadas (spec §5.6, A1, A2). F6.7 (corte) se prueba en integración (T23)."""

from datetime import UTC, datetime

from bson import ObjectId

from sanitizer.model import Action, Category
from sanitizer.phases.common import Snapshot
from sanitizer.phases.f6_duplicate_movies import plan
from sanitizer.record_id import record_id
from tests.support.clock import NOW
from tests.support.memory import apply_changes

M1 = ObjectId("573a13a4f29313caabd10001")
M2 = ObjectId("573a13a4f29313caabd10002")
M3 = ObjectId("573a13a4f29313caabd10003")
M4 = ObjectId("573a13a4f29313caabd10004")
R1 = ObjectId("6af3753e68313c9a2da30001")
R2 = ObjectId("6af3753e68313c9a2da30002")
R3 = ObjectId("6af3753e68313c9a2da30003")


def movie(_id: ObjectId, imdb_id: int = 113277, **fields: object) -> dict:
    base = {
        "_id": _id,
        "title": "Heat",
        "year": 1995,
        "runtime": 170,
        "genres": ["Action", "Crime"],
        "plot": "A group of professional bank robbers...",
        "fullplot": "Long plot.",
        "type": "movie",
        "imdb": {"id": imdb_id, "rating": 8.2, "votes": 3760},
    }
    return base | fields


def review(_id: ObjectId, movie_id: ObjectId) -> dict:
    return {"_id": _id, "movie_id": movie_id, "user_id": "usr_0042", "rating": 4}


def run(movies: list[dict], reviews: list[dict] | None = None) -> list:
    return plan(Snapshot(movies=movies, reviews=reviews or []), NOW)


def test_F6_1_reasigna_y_fusiona() -> None:
    changes = run([movie(M1), movie(M2)], [review(R1, M2)])
    assert [(c.collection, c.kind, c.document_id) for c in changes] == [
        ("reviews", "set", R1),
        ("movies", "delete", M2),
    ]
    reassign, merge = changes
    assert reassign.set_fields == {"movie_id": M1}
    assert reassign.record.category is Category.DUPLICATE_MOVIE
    assert reassign.record.action is Action.REASSIGNED and reassign.record.field == "movie_id"
    assert reassign.record.before == str(M2) and reassign.record.after == str(M1)
    assert reassign.record.record_id == record_id("reviews", str(R1), "movie_id", "duplicate_movie")
    record = merge.record
    assert record.category is Category.DUPLICATE_MOVIE and record.action is Action.MERGED
    assert record.field is None and record.after == str(M1)
    assert record.before["id"] == str(M2) and record.before["title"] == "Heat"
    assert record.record_id == record_id("movies", str(M2), None, "duplicate_movie")


def test_F6_2_completa_un_campo_ausente_desde_la_copia() -> None:
    canonical = movie(M1)
    del canonical["fullplot"]
    (fill, _merge) = run([canonical, movie(M2, fullplot="From the copy.")])
    assert fill.collection == "movies" and fill.document_id == M1 and fill.kind == "set"
    assert fill.set_fields == {"fullplot": "From the copy."}
    record = fill.record
    assert record.category is Category.DUPLICATE_MOVIE and record.action is Action.MERGED
    assert record.field == "fullplot" and record.before is None
    assert record.after == "From the copy." and record.source == "rule"
    assert record.record_id == record_id("movies", str(M1), "fullplot", "duplicate_movie")


def test_F6_3_el_valor_completado_es_el_normalizado_de_la_copia() -> None:
    (fill, _merge) = run([movie(M1, runtime=None), movie(M2, runtime="1h 30m")])
    assert fill.set_fields == {"runtime": 90}
    assert fill.record.field == "runtime" and fill.record.before is None
    assert fill.record.after == 90


def test_F6_4_en_conflicto_gana_la_canonica() -> None:
    copy = movie(M2, imdb={"id": 113277, "rating": 8.1, "votes": 3758})
    changes = run([movie(M1), copy])
    assert [c.kind for c in changes] == ["delete"]


def test_F6_5_mayusculas_distintas_gana_la_canonica() -> None:
    changes = run([movie(M1, title="communion"), movie(M2, title="Communion")])
    assert [c.kind for c in changes] == ["delete"]


def test_F6_6_grupo_sin_resenas_solo_tiene_merged() -> None:
    changes = run([movie(M1), movie(M2), movie(M3)])
    assert [(c.document_id, c.record.action) for c in changes] == [
        (M2, Action.MERGED),
        (M3, Action.MERGED),
    ]


def test_el_titulo_vacio_de_la_canonica_se_completa_desde_la_copia() -> None:
    # Caso F2.2 de la spec: F2 no la elimina porque una copia tiene título.
    fill = run([movie(M1, title="   "), movie(M2, title=" Heat ")])[0]
    assert fill.set_fields == {"title": "Heat"} and fill.record.before == "   "


def test_el_anio_se_completa_con_el_normalizado_de_la_copia() -> None:
    copy = movie(M2, year=None, released=datetime(2001, 6, 29, tzinfo=UTC))
    fill = run([movie(M1, year="unknown"), copy])[0]
    assert fill.set_fields == {"year": 2001} and fill.record.before == "unknown"


def test_genres_vacio_y_campo_del_subdocumento_imdb() -> None:
    canonical = movie(M1, genres="Foo|Bar", imdb={"id": 113277, "rating": None, "votes": 3760})
    copy = movie(M2, genres=["Drama"], imdb={"id": 113277, "rating": 70, "votes": 1})
    fills = [c for c in run([canonical, copy]) if c.kind == "set"]
    assert [c.set_fields for c in fills] == [{"genres": ["Drama"]}, {"imdb.rating": 7.0}]


def test_se_toma_la_primera_copia_no_vacia_en_orden_de_id() -> None:
    canonical = movie(M1, plot=None)
    changes = run([movie(M3, plot="Third."), canonical, movie(M2, plot=None)])
    assert changes[0].set_fields == {"plot": "Third."}


def test_orden_global_campos_reasignaciones_eliminaciones() -> None:
    movies = [movie(M1, fullplot=None), movie(M2), movie(M3, imdb_id=1), movie(M4, imdb_id=1)]
    reviews = [review(R3, M4), review(R1, M2), review(R2, M1)]
    changes = run(movies, reviews)
    assert [(c.collection, c.kind, c.document_id) for c in changes] == [
        ("movies", "set", M1),
        ("reviews", "set", R1),
        ("reviews", "set", R3),
        ("movies", "delete", M2),
        ("movies", "delete", M4),
    ]
    assert changes[2].set_fields == {"movie_id": M3}


def test_pelicula_sin_copias_no_genera_cambios() -> None:
    assert run([movie(M1), movie(M2, imdb_id=1)], [review(R1, M2)]) == []


def test_idempotencia() -> None:
    movies = [movie(M1, runtime=None), movie(M2, runtime=90), movie(M3, imdb_id=1)]
    snapshot = Snapshot(movies=movies, reviews=[review(R1, M2), review(R2, M3)])
    after = apply_changes(snapshot, plan(snapshot, NOW))
    assert [m["_id"] for m in after.movies] == [M1, M3]
    assert after.movies[0]["runtime"] == 90
    assert [r["movie_id"] for r in after.reviews] == [M1, M3]
    assert plan(after, NOW) == []
