import json
from datetime import UTC, datetime, timedelta, timezone

import pytest
from bson import ObjectId

from sanitizer.model import MISSING
from sanitizer.serialization import document_to_json, dumps, to_json_value


def test_objectid_hex() -> None:
    assert to_json_value(ObjectId("573a13a4f29313caabd10527")) == "573a13a4f29313caabd10527"


def test_datetime_formats() -> None:
    assert to_json_value(datetime(2024, 3, 10, 0, 1, 43, tzinfo=UTC)) == "2024-03-10T00:01:43Z"
    ms = datetime(2024, 3, 10, 0, 1, 43, 120000, tzinfo=UTC)
    assert to_json_value(ms) == "2024-03-10T00:01:43.120Z"
    assert to_json_value(datetime(2024, 3, 10, 0, 1, 43)) == "2024-03-10T00:01:43Z"
    tz = timezone(timedelta(hours=3))
    assert to_json_value(datetime(2024, 3, 10, 3, 1, 43, tzinfo=tz)) == "2024-03-10T00:01:43Z"


def test_missing_and_none() -> None:
    assert to_json_value(MISSING) is None
    assert to_json_value(None) is None


def test_floats() -> None:
    assert to_json_value(7.0) == 7.0 and type(to_json_value(7.0)) is float
    assert to_json_value(float("nan")) == "NaN"
    assert to_json_value(float("inf")) == "Infinity"
    assert to_json_value(float("-inf")) == "-Infinity"
    assert dumps(7.0) == "7.0"
    assert dumps({"r": float("nan")}) == '{"r": "NaN"}'


def test_passthrough_and_containers() -> None:
    assert to_json_value(True) is True
    assert to_json_value(3) == 3
    assert to_json_value((1, "a")) == [1, "a"]
    assert to_json_value({"a": [ObjectId("573a13a4f29313caabd10527"), MISSING]}) == {
        "a": ["573a13a4f29313caabd10527", None]
    }


def test_unknown_type_raises() -> None:
    with pytest.raises(TypeError):
        to_json_value(object())
    with pytest.raises(TypeError):
        to_json_value({1, 2})
    with pytest.raises(TypeError):
        to_json_value(b"x")


def test_document_to_json() -> None:
    oid = ObjectId("6af3753e68313c9a2da138a5")
    doc = {
        "_id": oid,
        "movie_id": ObjectId("573a13a4f29313caabd10527"),
        "user_email": "a@b.com",
        "rating": 4,
        "date": datetime(2024, 3, 10, tzinfo=UTC),
        "nested": {"_id": 1},
    }
    out = document_to_json(doc)
    assert out["id"] == "6af3753e68313c9a2da138a5"
    assert "_id" not in out
    assert out["user_email"] == "a@b.com"
    assert out["movie_id"] == "573a13a4f29313caabd10527"
    assert out["date"] == "2024-03-10T00:00:00Z"
    assert out["nested"] == {"_id": 1}
    json.loads(dumps(doc))


def test_dumps_keeps_unicode() -> None:
    assert dumps("ñandú") == '"ñandú"'
