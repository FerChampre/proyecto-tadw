"""Carga del mini-dataset (`tests/fixtures/mini/`) y su inserción cruda en Mongo.

Los archivos están en Extended JSON, como el dataset real. Se decodifican con
`bson.json_util`: los enteros (`7`) y los decimales (`7.0`) se distinguen y las fechas
quedan con zona UTC.
"""

import json
from dataclasses import dataclass
from datetime import UTC
from pathlib import Path
from typing import Any

from bson import json_util
from pymongo.database import Database

from tests.support.clock import NOW
from tests.support.fake_llm import FakeLLM

MINI_DIR = Path(__file__).resolve().parents[1] / "fixtures" / "mini"
# Momento de referencia con el que se derivó `expected.json` (spec §3) y su año.
REFERENCE_NOW = NOW
REFERENCE_YEAR = REFERENCE_NOW.year

_OPTIONS = json_util.JSONOptions(json_mode=json_util.JSONMode.RELAXED, tz_aware=True, tzinfo=UTC)

# (category, action, collection, document_id, field); `field` es None si se eliminó el documento
ExpectedRecord = tuple[str, str, str, str, str | None]


@dataclass(frozen=True)
class MiniDataset:
    """Mini-dataset crudo y resultado esperado, ya decodificados."""

    movies: list[dict[str, Any]]
    reviews: list[dict[str, Any]]
    llm_plan: dict[str, dict[str, Any]]  # id hex de la reseña -> respuesta del falso
    expected_movies: list[dict[str, Any]]  # tras F1-F9
    expected_reviews: list[dict[str, Any]]
    expected_records: list[ExpectedRecord]


def _read_lines(name: str) -> list[dict[str, Any]]:
    """Un documento Extended JSON por línea."""
    lines = (MINI_DIR / name).read_text().splitlines()
    return [json_util.loads(line, json_options=_OPTIONS) for line in lines if line.strip()]


def load_mini() -> MiniDataset:
    """Lee `movies.json`, `reviews.json`, `llm.json` y `expected.json`."""
    expected = json_util.loads((MINI_DIR / "expected.json").read_text(), json_options=_OPTIONS)
    return MiniDataset(
        movies=_read_lines("movies.json"),
        reviews=_read_lines("reviews.json"),
        llm_plan=json.loads((MINI_DIR / "llm.json").read_text()),
        expected_movies=expected["movies"],
        expected_reviews=expected["reviews"],
        expected_records=[
            (category, action, collection, document_id, field)
            for category, action, collection, document_id, field in expected["records"]
        ],
    )


def insert_raw(db: Database[Any], mini: MiniDataset | None = None) -> MiniDataset:
    """Inserta el mini-dataset crudo (tal como viene) en `movies` y `reviews`."""
    mini = mini or load_mini()
    db["movies"].insert_many(mini.movies)
    db["reviews"].insert_many(mini.reviews)
    return mini


def apply_llm_plan(fake: FakeLLM, plan: dict[str, dict[str, Any]]) -> None:
    """Programa el `FakeLLM` con lo que responde `llm.json`, reseña por reseña.

    Formato de cada entrada (la clave es el `id` hex de la reseña):
    - `{"type": "rating", "rating": 4, "justification": "..."}`: nota válida.
    - `{"type": "invalid_output"}`: `error: "invalid_output"`.
    - `{"type": "omitted"}`: la reseña no aparece en la respuesta.
    - `{"type": "item", "fields": {...}}`: ítem arbitrario (por ejemplo, `rating: 7`).
    """
    for review_id, entry in plan.items():
        match entry["type"]:
            case "rating":
                fake.set_rating(review_id, entry["rating"], entry["justification"])
            case "invalid_output":
                fake.set_invalid_output(review_id)
            case "omitted":
                fake.set_omitted(review_id)
            case "item":
                fake.set_item(review_id, **entry["fields"])
            case other:
                raise ValueError(f"tipo de respuesta desconocido en llm.json: {other!r}")
