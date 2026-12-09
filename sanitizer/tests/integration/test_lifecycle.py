"""Ciclo de vida completo contra Mongo y RabbitMQ reales (T22, spec §3).

La comparación contra el mini-dataset completo (C2) está en `test_mini_dataset.py`.
"""

from datetime import UTC, datetime
from typing import Any

import pytest
from bson import ObjectId
from pymongo.database import Database

from sanitizer.config import Config
from sanitizer.infra.llm_client import LlmAdapterError
from sanitizer.lifecycle import main, run
from tests.support.clock import NOW
from tests.support.fake_llm import FakeLLM
from tests.support.rabbit_reader import read_queue, read_stream

pytestmark = pytest.mark.integration

QUEUE = "auditor.curation-changes"
M1 = ObjectId("573a00000000000000000001")
M2 = ObjectId("573a00000000000000000002")
R1 = ObjectId("6af300000000000000000001")
R2 = ObjectId("6af300000000000000000002")
R3 = ObjectId("6af300000000000000000003")


def movie(_id: ObjectId, **fields: Any) -> dict[str, Any]:
    return {
        "_id": _id,
        "title": "Heat",
        "year": 1995,
        "genres": ["Action"],
        "plot": "Robbers and cops.",
        "poster": None,
        "type": "movie",
        "imdb": {"id": 113277, "rating": 8.2, "votes": 3760},
    } | fields


def review(_id: ObjectId, **fields: Any) -> dict[str, Any]:
    return {
        "_id": _id,
        "movie_id": M1,
        "user_id": "usr_0042",
        "user_name": "Ana",
        "user_email": "ana@example.com",
        "rating": 4,
        "comment": "A tense and memorable heist movie.",
        "date": datetime(2024, 1, 10, tzinfo=UTC),
    } | fields


@pytest.fixture
def config(mongo_uri: str, clean_broker: str, fake_llm: FakeLLM) -> Config:
    return Config.from_env(
        {"MONGO_URI": mongo_uri, "RABBITMQ_URI": clean_broker, "LLM_ADAPTER_URL": fake_llm.url}
    )


def no_sleep(_: float) -> None:
    pass


def test_C1_con_marca_no_hace_nada(
    config: Config, mongo_db: Database[Any], clean_broker: str, fake_llm: FakeLLM
) -> None:
    mongo_db.curation.insert_one({"_id": "current", "finished_at": datetime.now(UTC)})
    mongo_db.reviews.insert_one(review(R1, user_id="usr_0000", rating=None))
    run(config)
    assert read_stream(clean_broker, timeout_s=0.5) == []
    assert read_queue(clean_broker, QUEUE, timeout_s=0.5) == []
    assert mongo_db.reviews.count_documents({}) == 1
    assert fake_llm.call_count == 0


def test_C2_cold_start_chico(
    config: Config, mongo_db: Database[Any], clean_broker: str, fake_llm: FakeLLM
) -> None:
    mongo_db.movies.insert_many(
        [movie(M1, year="1995", imdb={"id": 113277, "rating": 8, "votes": "3,760"}), movie(M2)]
    )
    mongo_db.reviews.insert_many(
        [
            review(R1, user_id="usr_0000", user_email=""),  # F1
            review(R2, movie_id=M2, rating=None),  # F5 y después F6 la reasigna
            review(R3, user_id="usr_0043", date="06/04/2024", comment="ok"),  # F8
        ]
    )
    fake_llm.set_rating(str(R2), 5)

    run(config, now=NOW)

    states = [m["state"] for m in read_stream(clean_broker, expected=2)]
    assert states == ["curation_started", "curation_finished"]
    assert mongo_db.curation.find_one({"_id": "current"}) is not None
    assert [m["_id"] for m in mongo_db.movies.find()] == [M1]
    assert mongo_db.movies.find_one({"_id": M1}, {"_id": 0, "year": 1, "imdb": 1}) == {
        "year": 1995,
        "imdb": {"id": 113277, "rating": 8.0, "votes": 3760},
    }
    reviews = {r["_id"]: r for r in mongo_db.reviews.find()}
    assert set(reviews) == {R2, R3}
    assert (reviews[R2]["rating"], reviews[R2]["rating_source"], reviews[R2]["movie_id"]) == (
        5,
        "llm",
        M1,
    )
    assert reviews[R3]["comment"] is None
    assert reviews[R3]["date"] == datetime(2024, 4, 6, tzinfo=UTC)

    records = [m["record"] for m in read_queue(clean_broker, QUEUE, expected=9)]
    assert sorted((r["category"], r["action"], r["document_id"], r["field"]) for r in records) == [
        ("anonymous_review", "deleted", str(R1), None),
        ("duplicate_movie", "merged", str(M2), None),
        ("duplicate_movie", "reassigned", str(R2), "movie_id"),
        ("invalid_date", "normalized", str(R3), "date"),
        ("invalid_imdb_rating", "normalized", str(M1), "imdb.rating"),
        ("invalid_imdb_votes", "normalized", str(M1), "imdb.votes"),
        ("invalid_year", "normalized", str(M1), "year"),
        ("missing_rating", "imputed", str(R2), "rating"),
        ("spam_comment", "normalized", str(R3), "comment"),
    ]
    options = {c["name"]: c["options"] for c in mongo_db.list_collections()}
    assert options["reviews"]["validationLevel"] == "strict"
    assert "uniq_user_movie" in mongo_db.reviews.index_information()


def test_C2_segunda_corrida_es_un_warm_start(
    config: Config, mongo_db: Database[Any], clean_broker: str
) -> None:
    mongo_db.movies.insert_one(movie(M1))
    run(config, now=NOW)
    assert len(read_stream(clean_broker, expected=2)) == 2
    run(config, now=NOW)
    assert len(read_stream(clean_broker, timeout_s=0.5)) == 2


def test_C7_un_400_del_adaptador_corta_sin_marca(
    config: Config, mongo_db: Database[Any], clean_broker: str, fake_llm: FakeLLM
) -> None:
    mongo_db.movies.insert_one(movie(M1))
    mongo_db.reviews.insert_one(review(R1, rating=None))
    fake_llm.respond_status(400)
    with pytest.raises(LlmAdapterError):
        run(config, now=NOW, sleep=no_sleep)
    assert [m["state"] for m in read_stream(clean_broker, timeout_s=0.5)] == ["curation_started"]
    assert mongo_db.curation.find_one() is None


def test_C7_main_devuelve_1(
    monkeypatch: pytest.MonkeyPatch,
    mongo_uri: str,
    clean_broker: str,
    mongo_db: Database[Any],
    fake_llm: FakeLLM,
) -> None:
    monkeypatch.setenv("MONGO_URI", mongo_uri)
    monkeypatch.setenv("RABBITMQ_URI", clean_broker)
    monkeypatch.setenv("LLM_ADAPTER_URL", fake_llm.url)
    mongo_db.movies.insert_one(movie(M1))
    mongo_db.reviews.insert_one(review(R1, rating=None))
    fake_llm.respond_status(400)
    assert main() == 1
    monkeypatch.delenv("LLM_ADAPTER_URL")
