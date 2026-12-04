"""Casos compartidos de docs/contratos/normalization-test-cases.json (06 §4)."""

import json
from datetime import UTC, datetime
from pathlib import Path

import pytest

from sanitizer.rules import normalize as n
from sanitizer.serialization import to_json_value

_PATH = Path(__file__).resolve().parents[3] / "docs" / "contratos" / "normalization-test-cases.json"
_DATA = json.loads(_PATH.read_text(encoding="utf-8"))
REFERENCE_YEAR = _DATA["reference_year"]


def _cases(suite: str) -> list:
    return [pytest.param(c, id=f"{suite}[{c['name']}]") for c in _DATA["suites"][suite]]


def _iso(value: str | None) -> datetime | None:
    if value is None:
        return None
    return datetime.fromisoformat(value.replace("Z", "+00:00")).astimezone(UTC)


def test_genres_catalog_matches_contract() -> None:
    assert list(n.GENRES) == _DATA["closed_genres"]


@pytest.mark.parametrize("case", _cases("title"))
def test_title(case: dict) -> None:
    assert n.normalize_title(case["input"]) == case["expected"]


@pytest.mark.parametrize("case", _cases("year"))
def test_year(case: dict) -> None:
    released = _iso(case["released"])
    result = n.normalize_year(case["input"], released, REFERENCE_YEAR)
    assert result == case["expected"]
    assert result is None or type(result) is int


@pytest.mark.parametrize("case", _cases("runtime"))
def test_runtime(case: dict) -> None:
    result = n.normalize_runtime(case["input"])
    assert result == case["expected"]
    assert result is None or type(result) is int


@pytest.mark.parametrize("case", _cases("genres"))
def test_genres(case: dict) -> None:
    assert n.normalize_genres(case["input"]) == case["expected"]


@pytest.mark.parametrize("case", _cases("imdb_rating"))
def test_imdb_rating(case: dict) -> None:
    result = n.normalize_imdb_rating(case["input"])
    assert result == case["expected"]
    assert result is None or type(result) is float


@pytest.mark.parametrize("case", _cases("imdb_votes"))
def test_imdb_votes(case: dict) -> None:
    result = n.normalize_imdb_votes(case["input"])
    assert result == case["expected"]
    assert result is None or type(result) is int


@pytest.mark.parametrize("case", _cases("review_rating"))
def test_review_rating(case: dict) -> None:
    result = n.normalize_review_rating(case["input"])
    assert result == case["expected"]
    assert result is None or type(result) is int


@pytest.mark.parametrize("case", _cases("review_date"))
def test_review_date(case: dict) -> None:
    result = n.normalize_review_date(case["input"])
    assert to_json_value(result) == case["expected"]
    if result is not None:
        assert result.utcoffset() is not None
