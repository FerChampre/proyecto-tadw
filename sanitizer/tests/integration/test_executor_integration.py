"""Executor contra Mongo y RabbitMQ reales (T19, P2)."""

from typing import Any

import pytest
from bson import ObjectId
from pymongo.database import Database

from sanitizer.config import Config
from sanitizer.executor import Executor
from sanitizer.infra.mongo import MongoStore
from sanitizer.infra.publisher import Publisher
from sanitizer.model import Category
from sanitizer.phases.common import delete_change, set_change
from tests.support.rabbit_reader import read_queue

pytestmark = pytest.mark.integration

QUEUE = "auditor.curation-changes"
M1 = ObjectId("573a13a4f29313caabd10001")
M2 = ObjectId("573a13a4f29313caabd10002")


@pytest.fixture
def parts(mongo_uri: str, clean_broker: str) -> Any:
    config = Config.from_env({"MONGO_URI": mongo_uri, "RABBITMQ_URI": clean_broker})
    store, publisher = MongoStore(config), Publisher(config)
    yield store, publisher
    publisher.close()
    store.close()


def test_aplica_y_publica(parts: Any, mongo_db: Database[Any], clean_broker: str) -> None:
    store, publisher = parts
    mongo_db.movies.insert_many([{"_id": M1, "year": "1994"}, {"_id": M2, "year": 1990}])
    changes = [
        set_change("movies", M1, "year", "1994", 1994, Category.INVALID_YEAR),
        delete_change("movies", {"_id": M2, "year": 1990}, Category.MISSING_TITLE),
    ]
    Executor(store, publisher).apply(changes)
    assert list(mongo_db.movies.find()) == [{"_id": M1, "year": 1994}]
    records = [m["record"] for m in read_queue(clean_broker, QUEUE, expected=2)]
    assert [(r["document_id"], r["action"]) for r in records] == [
        (str(M1), "normalized"),
        (str(M2), "deleted"),
    ]
    assert all(r["occurred_at"] for r in records)
