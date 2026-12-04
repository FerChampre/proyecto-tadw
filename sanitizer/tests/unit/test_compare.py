from datetime import UTC, datetime, timedelta, timezone

from bson import ObjectId

from sanitizer.model import MISSING
from sanitizer.rules.compare import same_value


def test_int_and_float_differ() -> None:
    assert not same_value(7, 7.0)
    assert same_value(7.0, 7.0)
    assert same_value(7, 7)


def test_bool_and_int_differ() -> None:
    assert not same_value(True, 1)
    assert not same_value(False, 0)
    assert same_value(True, True)


def test_none_and_missing_differ() -> None:
    assert not same_value(None, MISSING)
    assert same_value(MISSING, MISSING)
    assert same_value(None, None)


def test_lists_elementwise() -> None:
    assert same_value(["a", 1], ["a", 1])
    assert not same_value(["a", 1], ["a", 1.0])
    assert not same_value(["a"], ["a", "b"])
    assert not same_value([], None)


def test_dicts_recursive() -> None:
    assert same_value({"a": [1]}, {"a": [1]})
    assert not same_value({"a": 1}, {"a": 1.0})
    assert not same_value({"a": 1}, {"b": 1})


def test_same_instant_different_zone() -> None:
    a = datetime(2024, 3, 10, 0, 1, 43, tzinfo=UTC)
    b = datetime(2024, 3, 10, 3, 1, 43, tzinfo=timezone(timedelta(hours=3)))
    assert same_value(a, b)
    assert not same_value(a, a + timedelta(milliseconds=1))


def test_objectid_and_strings() -> None:
    oid = ObjectId()
    assert same_value(oid, ObjectId(str(oid)))
    assert not same_value(oid, str(oid))
    assert not same_value("a", "b")


def test_nan_equals_nan() -> None:
    assert same_value(float("nan"), float("nan"))


def test_int64_e_int_son_el_mismo_tipo() -> None:
    # int32 e int64 son enteros para el contrato: el validador acepta los dos.
    from bson.int64 import Int64

    assert same_value(Int64(5), 5)
    assert same_value([Int64(5)], [5])
    assert not same_value(Int64(5), 5.0)
    assert not same_value(Int64(1), True)
