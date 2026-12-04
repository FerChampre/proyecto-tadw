"""Casos propios de normalización: MISSING, bool y precisión."""

from datetime import UTC, datetime, timedelta, timezone

import pytest

from sanitizer.model import MISSING
from sanitizer.rules import normalize as n


@pytest.mark.parametrize(
    "fn",
    [
        n.normalize_title,
        n.normalize_runtime,
        n.normalize_imdb_rating,
        n.normalize_imdb_votes,
        n.normalize_review_rating,
        n.normalize_review_date,
    ],
)
def test_missing_gives_none(fn) -> None:
    assert fn(MISSING) is None


def test_missing_genres_and_year() -> None:
    assert n.normalize_genres(MISSING) == []
    assert n.normalize_year(MISSING, MISSING, 2026) is None
    released = datetime(1950, 5, 1, tzinfo=UTC)
    assert n.normalize_year(MISSING, released, 2026) == 1950


def test_year_released_out_of_range_is_none() -> None:
    assert n.normalize_year(None, datetime(2030, 1, 1, tzinfo=UTC), 2026) is None


def test_year_released_uses_utc() -> None:
    tz = timezone(timedelta(hours=-3))
    assert n.normalize_year(None, datetime(2000, 1, 1, 1, tzinfo=tz), 2026) == 2000


def test_bool_never_a_number() -> None:
    assert n.normalize_review_rating(True) is None
    assert n.normalize_imdb_votes(True) is None
    assert n.normalize_review_date(True) is None
    assert n.normalize_year(True, None, 2026) is None


def test_imdb_rating_non_finite() -> None:
    assert n.normalize_imdb_rating(float("nan")) is None
    assert n.normalize_imdb_rating(float("inf")) is None
    assert n.normalize_imdb_rating("nan") is None


def test_imdb_rating_int_is_float() -> None:
    result = n.normalize_imdb_rating(7)
    assert result == 7.0 and type(result) is float


def test_review_date_naive_is_utc_and_truncated_to_ms() -> None:
    result = n.normalize_review_date(datetime(2024, 1, 2, 3, 4, 5, 123456))
    assert result == datetime(2024, 1, 2, 3, 4, 5, 123000, tzinfo=UTC)
    assert result.tzinfo is UTC or result.utcoffset() == timedelta(0)


def test_review_date_aware_converted_to_utc() -> None:
    tz = timezone(timedelta(hours=3))
    result = n.normalize_review_date(datetime(2024, 3, 10, 3, 1, 43, tzinfo=tz))
    assert result == datetime(2024, 3, 10, 0, 1, 43, tzinfo=UTC)
    assert result.utcoffset() == timedelta(0)


def test_review_date_epoch_before_1970() -> None:
    assert n.normalize_review_date(-86400000) == datetime(1969, 12, 31, tzinfo=UTC)


def test_int64_de_pymongo_cuenta_como_entero() -> None:
    # pymongo devuelve los enteros BSON de 64 bits como `Int64`, subclase de `int`.
    from bson.int64 import Int64

    assert n.normalize_year(Int64(1994), None, 2026) == 1994
    assert n.normalize_year(Int64(-2004), None, 2026) == 2004
    assert n.normalize_runtime(Int64(-104)) == 104
    assert n.normalize_imdb_rating(Int64(7)) == 7.0
    assert n.normalize_imdb_rating(Int64(70)) == 7.0
    assert n.normalize_imdb_votes(Int64(1208)) == 1208
    assert n.normalize_review_rating(Int64(4)) == 4
    assert n.normalize_review_date(Int64(1707057516000)) == datetime(
        2024, 2, 4, 14, 38, 36, tzinfo=UTC
    )
    # Los resultados son `int` comunes, no `Int64`.
    assert type(n.normalize_year(Int64(1994), None, 2026)) is int
    assert type(n.normalize_imdb_votes(Int64(1208))) is int
