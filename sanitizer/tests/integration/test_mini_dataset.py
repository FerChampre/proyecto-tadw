"""C2 sobre el mini-dataset (T22): el sanitizer real contra el resultado esperado.

`tests/fixtures/mini/expected.json` se derivó leyendo la spec, sin mirar el código de
las fases: si este test falla, una de las dos lecturas de la spec está mal.
"""

from typing import Any

import pytest
from pymongo.database import Database

from sanitizer.config import Config
from sanitizer.lifecycle import run
from sanitizer.rules.compare import same_value
from tests.support.fake_llm import FakeLLM
from tests.support.fixtures import REFERENCE_NOW, REFERENCE_YEAR, apply_llm_plan, insert_raw
from tests.support.postconditions import check_audit, check_database, check_state
from tests.support.rabbit_reader import read_queue, read_stream

pytestmark = pytest.mark.integration

QUEUE = "auditor.curation-changes"


def by_id(docs: list[dict[str, Any]]) -> dict[Any, dict[str, Any]]:
    return {doc["_id"]: doc for doc in docs}


def no_sleep(_: float) -> None:
    pass


def test_C2_mini_dataset(
    mongo_db: Database[Any], mongo_uri: str, clean_broker: str, fake_llm: FakeLLM
) -> None:
    mini = insert_raw(mongo_db)
    apply_llm_plan(fake_llm, mini.llm_plan)
    config = Config.from_env(
        {"MONGO_URI": mongo_uri, "RABBITMQ_URI": clean_broker, "LLM_ADAPTER_URL": fake_llm.url}
    )

    run(config, now=REFERENCE_NOW, sleep=no_sleep)

    records = [m["record"] for m in read_queue(clean_broker, QUEUE)]
    actual = sorted(
        (r["category"], r["action"], r["collection"], r["document_id"], r["field"]) for r in records
    )
    expected = sorted(mini.expected_records, key=lambda r: tuple(str(x) for x in r))
    assert sorted(actual, key=lambda r: tuple(str(x) for x in r)) == expected

    movies, reviews = list(mongo_db.movies.find()), list(mongo_db.reviews.find())
    # `same_value` compara también el tipo: `8` no es `8.0` (A10).
    assert same_value(by_id(movies), by_id(mini.expected_movies))
    assert same_value(by_id(reviews), by_id(mini.expected_reviews))

    states = [m["state"] for m in read_stream(clean_broker, expected=2)]
    violations = (
        check_database(mongo_db, REFERENCE_YEAR, REFERENCE_NOW)
        + check_state(mongo_db, states)
        + check_audit(mini.movies, mini.reviews, mongo_db, records)
    )
    assert violations == []

    # P4: cada documento eliminado tiene un único registro.
    deleted = [r["document_id"] for r in records if r["field"] is None]
    assert len(deleted) == len(set(deleted))
