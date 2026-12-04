"""T16: `MongoStore` contra un Mongo real."""

from collections.abc import Generator
from datetime import UTC, datetime
from typing import Any

import pytest
from bson import ObjectId
from pymongo.database import Database

from sanitizer.config import Config
from sanitizer.infra.mongo import MongoStore
from sanitizer.model import MISSING, Action, AuditRecord, Category, Change
from sanitizer.phases.common import delete_change, set_change

pytestmark = pytest.mark.integration


def _config(mongo_uri: str) -> Config:
    return Config(
        mongo_uri=mongo_uri,
        mongo_timeout_s=5,
        rabbitmq_uri="amqp://unused",
        rabbitmq_timeout_s=5,
        llm_adapter_url="http://unused",
        llm_adapter_timeout_s=5,
        retry_max_backoff_s=1,
        llm_batch_size=20,
    )


@pytest.fixture
def store(mongo_uri: str, mongo_db: Database[Any]) -> Generator[MongoStore]:
    # `mongo_db` vacía la base antes de cada test.
    s = MongoStore(_config(mongo_uri))
    yield s
    s.close()


def _oid(n: int) -> ObjectId:
    return ObjectId(f"{n:024x}")


# --- snapshot ----------------------------------------------------------------


def test_snapshot_vacio(store: MongoStore) -> None:
    snapshot = store.snapshot()

    assert list(snapshot.movies) == []
    assert list(snapshot.reviews) == []


def test_snapshot_ordenado_por_id(store: MongoStore, mongo_db: Database[Any]) -> None:
    mongo_db["movies"].insert_many([{"_id": _oid(n)} for n in (3, 1, 2)])
    mongo_db["reviews"].insert_many([{"_id": _oid(n)} for n in (9, 7, 8)])

    snapshot = store.snapshot()

    assert [m["_id"] for m in snapshot.movies] == [_oid(1), _oid(2), _oid(3)]
    assert [r["_id"] for r in snapshot.reviews] == [_oid(7), _oid(8), _oid(9)]


def test_snapshot_devuelve_fechas_con_zona(store: MongoStore, mongo_db: Database[Any]) -> None:
    date = datetime(2024, 3, 10, 0, 1, 43, tzinfo=UTC)
    mongo_db["reviews"].insert_one({"_id": _oid(1), "date": date})
    mongo_db["movies"].insert_one({"_id": _oid(1), "released": date})

    snapshot = store.snapshot()

    assert snapshot.reviews[0]["date"] == date
    assert snapshot.reviews[0]["date"].tzinfo is not None
    assert snapshot.movies[0]["released"].tzinfo is not None


def test_snapshot_distingue_ausente_de_null(store: MongoStore, mongo_db: Database[Any]) -> None:
    mongo_db["reviews"].insert_many(
        [{"_id": _oid(1), "comment": None}, {"_id": _oid(2)}],
    )

    first, second = store.snapshot().reviews

    assert "comment" in first and first["comment"] is None
    assert first.get("comment", MISSING) is None
    assert "comment" not in second
    assert second.get("comment", MISSING) is MISSING


# --- apply -------------------------------------------------------------------


def _record(collection: str) -> AuditRecord:
    return AuditRecord(
        record_id="r",
        category=Category.TITLE_WHITESPACE,
        action=Action.NORMALIZED,
        collection=collection,
        document_id="x",
        field=None,
        before=None,
        after=None,
        source="rule",
        justification=None,
    )


def _set(collection: str, doc_id: ObjectId, fields: dict[str, Any]) -> Change:
    return Change(collection, doc_id, "set", fields, _record(collection))


def _delete(collection: str, doc_id: ObjectId) -> Change:
    return Change(collection, doc_id, "delete", {}, _record(collection))


def test_apply_set_sobre_una_ruta_con_punto(store: MongoStore, mongo_db: Database[Any]) -> None:
    mongo_db["movies"].insert_one({"_id": _oid(1), "imdb": {"id": 5, "rating": 7, "votes": 10}})

    store.apply("movies", [_set("movies", _oid(1), {"imdb.rating": 7.0})])

    doc = mongo_db["movies"].find_one({"_id": _oid(1)})
    assert doc == {"_id": _oid(1), "imdb": {"id": 5, "rating": 7.0, "votes": 10}}
    assert type(doc["imdb"]["rating"]) is float  # 7 pasó a double (A10)


def test_apply_set_agrega_un_campo_ausente(store: MongoStore, mongo_db: Database[Any]) -> None:
    mongo_db["reviews"].insert_one({"_id": _oid(1), "rating": None})

    store.apply("reviews", [_set("reviews", _oid(1), {"rating": 4, "rating_source": "llm"})])

    assert mongo_db["reviews"].find_one({"_id": _oid(1)}) == {
        "_id": _oid(1),
        "rating": 4,
        "rating_source": "llm",
    }


def test_apply_elimina_y_es_idempotente(store: MongoStore, mongo_db: Database[Any]) -> None:
    mongo_db["reviews"].insert_many([{"_id": _oid(n), "rating": 1} for n in (1, 2, 3)])
    changes = [
        _delete("reviews", _oid(1)),
        _set("reviews", _oid(2), {"rating": 5}),
        _delete("reviews", _oid(3)),
    ]

    store.apply("reviews", changes)
    after_first = list(mongo_db["reviews"].find())
    store.apply("reviews", changes)  # reintentar es seguro

    assert after_first == [{"_id": _oid(2), "rating": 5}]
    assert list(mongo_db["reviews"].find()) == after_first


def test_apply_respeta_el_orden(store: MongoStore, mongo_db: Database[Any]) -> None:
    mongo_db["movies"].insert_one({"_id": _oid(1), "title": "a"})

    store.apply(
        "movies",
        [_set("movies", _oid(1), {"title": "b"}), _set("movies", _oid(1), {"title": "c"})],
    )

    assert mongo_db["movies"].find_one({"_id": _oid(1)})["title"] == "c"


def test_apply_con_lista_vacia_no_hace_nada(store: MongoStore, mongo_db: Database[Any]) -> None:
    store.apply("movies", [])

    assert mongo_db.list_collection_names() == []


def test_apply_con_changes_de_las_fases(store: MongoStore, mongo_db: Database[Any]) -> None:
    """Los `Change` que arman las fases (`set_change`, `delete_change`) se aplican igual."""
    mongo_db["reviews"].insert_many(
        [{"_id": _oid(1), "rating": 999}, {"_id": _oid(2), "rating": 1}]
    )
    doc = mongo_db["reviews"].find_one({"_id": _oid(2)})

    store.apply(
        "reviews",
        [
            set_change("reviews", _oid(1), "rating", 999, 3, Category.RATING_OUT_OF_RANGE),
            delete_change("reviews", doc, Category.ORPHAN_REVIEW),
        ],
    )

    assert list(mongo_db["reviews"].find()) == [{"_id": _oid(1), "rating": 3}]


# --- marca -------------------------------------------------------------------


def test_marca_ida_y_vuelta(store: MongoStore, mongo_db: Database[Any]) -> None:
    assert store.has_curation_mark() is False

    finished_at = datetime(2026, 12, 1, 14, 3, 22, tzinfo=UTC)
    store.save_curation_mark(finished_at)

    assert store.has_curation_mark() is True
    assert mongo_db["curation"].find_one({"_id": "current"}) == {
        "_id": "current",
        "finished_at": finished_at,
    }


def test_guardar_la_marca_dos_veces_la_reemplaza(
    store: MongoStore, mongo_db: Database[Any]
) -> None:
    store.save_curation_mark(datetime(2026, 1, 1, tzinfo=UTC))
    store.save_curation_mark(datetime(2026, 2, 2, tzinfo=UTC))

    assert mongo_db["curation"].count_documents({}) == 1
    assert mongo_db["curation"].find_one({"_id": "current"})["finished_at"] == datetime(
        2026, 2, 2, tzinfo=UTC
    )


# --- reintentos --------------------------------------------------------------


def test_reintenta_si_mongo_no_responde() -> None:
    """Con un Mongo inalcanzable, la operación espera y reintenta (C5) en vez de fallar."""

    class Stop(Exception):
        pass

    sleeps: list[float] = []

    def sleep(seconds: float) -> None:
        sleeps.append(seconds)
        if len(sleeps) == 2:
            raise Stop

    config = Config(
        mongo_uri="mongodb://127.0.0.1:1/db",
        mongo_timeout_s=0.1,
        rabbitmq_uri="amqp://unused",
        rabbitmq_timeout_s=1,
        llm_adapter_url="http://unused",
        llm_adapter_timeout_s=1,
        retry_max_backoff_s=30,
        llm_batch_size=20,
    )
    store = MongoStore(config, sleep=sleep)
    try:
        with pytest.raises(Stop):
            store.has_curation_mark()
    finally:
        store.close()

    assert sleeps == [1, 2]
