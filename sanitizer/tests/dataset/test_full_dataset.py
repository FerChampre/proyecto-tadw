"""Curación del dataset completo (T24, spec §8 y §10, plan §6.3).

Corre el sanitizer sobre los 81.330 documentos con un `llm-adapter` falso determinista
y verifica las postcondiciones 1–17 con consultas independientes del código del
sanitizer. La 18 compara los conteos por `(category, action)` con
`expected_counts.json`. Ese archivo se genera la primera vez (o con
`UPDATE_EXPECTED_COUNTS=1`), se revisa contra el anexo de la spec y se versiona.
"""

import hashlib
import json
import os
from collections import Counter
from pathlib import Path
from typing import Any

import pytest
from pymongo import MongoClient

from sanitizer.config import Config
from sanitizer.lifecycle import run
from tests.support.clock import NOW
from tests.support.fake_llm import FakeLLM
from tests.support.postconditions import check_audit, check_database, check_state
from tests.support.rabbit_reader import read_queue, read_stream

pytestmark = pytest.mark.dataset

DATABASE = "peliculas-proyectos"
QUEUE = "auditor.curation-changes"
EXPECTED = Path(__file__).with_name("expected_counts.json")


def answers_invalid(review_id: str) -> bool:
    """Una fracción fija (≈ 2 %) de reseñas a las que el LLM falso no sabe ponerles nota."""
    return int(hashlib.sha256(review_id.encode()).hexdigest(), 16) % 50 == 0


def no_sleep(_: float) -> None:
    pass


def test_dataset_completo(
    dataset_mongo_uri: str,
    dataset_client: MongoClient[dict[str, Any]],
    clean_broker: str,
    fake_llm: FakeLLM,
) -> None:
    db = dataset_client[DATABASE]
    original_movies = list(db.movies.find())
    original_reviews = list(db.reviews.find())
    for review in original_reviews:
        if answers_invalid(str(review["_id"])):
            fake_llm.set_invalid_output(str(review["_id"]))

    config = Config.from_env(
        {
            "MONGO_URI": dataset_mongo_uri,
            "RABBITMQ_URI": clean_broker,
            "LLM_ADAPTER_URL": fake_llm.url,
        }
    )
    run(config, now=NOW, sleep=no_sleep)

    records = [m["record"] for m in read_queue(clean_broker, QUEUE, timeout_s=3)]
    states = [m["state"] for m in read_stream(clean_broker, expected=2)]
    violations = (
        check_database(db, NOW.year, NOW)
        + check_state(db, states)
        + check_audit(original_movies, original_reviews, db, records)
    )
    assert violations == [], "\n".join(violations[:50])

    counts = Counter(f"{r['category']}/{r['action']}" for r in records)
    actual = dict(sorted(counts.items()))
    if os.environ.get("UPDATE_EXPECTED_COUNTS") or not EXPECTED.exists():
        EXPECTED.write_text(json.dumps(actual, indent=2, ensure_ascii=False) + "\n")
        pytest.fail(f"Se generó {EXPECTED.name}: revisarlo contra spec §10 y versionarlo.")
    assert actual == json.loads(EXPECTED.read_text())  # postcondición 18
