"""Acceso a Mongo (plan §5.1, §5.9): snapshot, escritura, marca, índices y validador."""

import json
import time
from collections.abc import Callable, Sequence
from datetime import datetime
from importlib import resources
from typing import Any

from pymongo import DeleteOne, MongoClient, UpdateOne
from pymongo.errors import ConnectionFailure

from sanitizer.config import Config
from sanitizer.model import Change
from sanitizer.phases.common import Snapshot
from sanitizer.retry import retry_forever

CURATION_COLLECTION = "curation"
CURATION_MARK_ID = "current"  # 02 §5
VALIDATED_COLLECTIONS = ("movies", "reviews")


def load_validator_schemas() -> dict[str, dict[str, Any]]:
    """Esquemas `$jsonSchema` de 06 §3.1, empaquetados en `schemas/`."""
    schemas = resources.files("sanitizer").joinpath("schemas")
    return {
        name: json.loads(schemas.joinpath(f"{name}.json").read_text(encoding="utf-8"))
        for name in VALIDATED_COLLECTIONS
    }


def _is_transient(exc: BaseException) -> bool:
    # `AutoReconnect` y `ServerSelectionTimeoutError` son subclases de `ConnectionFailure`.
    return isinstance(exc, ConnectionFailure)


class MongoStore:
    def __init__(self, config: Config, *, sleep: Callable[[float], None] = time.sleep) -> None:
        self._max_backoff_s = config.retry_max_backoff_s
        self._sleep = sleep
        self._client: MongoClient[dict[str, Any]] = MongoClient(
            config.mongo_uri,
            tz_aware=True,
            serverSelectionTimeoutMS=int(config.mongo_timeout_s * 1000),
        )
        self._db = self._client[config.mongo_database]

    def _retry[T](self, what: str, fn: Callable[[], T]) -> T:
        return retry_forever(
            fn,
            is_transient=_is_transient,
            what=what,
            max_backoff_s=self._max_backoff_s,
            sleep=self._sleep,
        )

    def snapshot(self) -> Snapshot:
        """`movies` y `reviews` completas, cada una ordenada por `_id`."""

        def read(collection: str) -> list[dict[str, Any]]:
            return list(self._db[collection].find().sort("_id", 1))

        return Snapshot(
            movies=self._retry("mongo.snapshot.movies", lambda: read("movies")),
            reviews=self._retry("mongo.snapshot.reviews", lambda: read("reviews")),
        )

    def apply(self, collection: str, changes: Sequence[Change]) -> None:
        """Aplica los cambios en orden con un solo `bulk_write`. Reintentarlo es seguro."""
        if not changes:
            return
        operations = [
            UpdateOne({"_id": c.document_id}, {"$set": dict(c.set_fields)})
            if c.kind == "set"
            else DeleteOne({"_id": c.document_id})
            for c in changes
        ]
        self._retry(
            f"mongo.apply.{collection}",
            lambda: self._db[collection].bulk_write(operations, ordered=True),
        )

    def has_curation_mark(self) -> bool:
        return self._retry(
            "mongo.has_curation_mark",
            lambda: self._db[CURATION_COLLECTION].find_one({"_id": CURATION_MARK_ID}) is not None,
        )

    def save_curation_mark(self, finished_at: datetime) -> None:
        self._retry(
            "mongo.save_curation_mark",
            lambda: self._db[CURATION_COLLECTION].update_one(
                {"_id": CURATION_MARK_ID}, {"$set": {"finished_at": finished_at}}, upsert=True
            ),
        )

    def ensure_indexes(self) -> None:
        """Índices únicos de F9. Crear uno que ya existe con la misma definición no falla."""

        def create() -> None:
            self._db["reviews"].create_index(
                [("user_id", 1), ("movie_id", 1)], unique=True, name="uniq_user_movie"
            )
            self._db["movies"].create_index("imdb.id", unique=True, name="uniq_imdb_id")

        self._retry("mongo.ensure_indexes", create)

    def apply_validators(self) -> None:
        """`collMod` con el `$jsonSchema` de 06 §3.1 en `movies` y `reviews`."""
        schemas = load_validator_schemas()

        def apply() -> None:
            for collection, schema in schemas.items():
                self._db.command(
                    "collMod",
                    collection,
                    validator=schema,
                    validationLevel="strict",
                    validationAction="error",
                )

        self._retry("mongo.apply_validators", apply)

    def close(self) -> None:
        self._client.close()
