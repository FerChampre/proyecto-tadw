"""Comparación de valores que distingue el tipo (plan §5.1)."""

import math
from datetime import UTC, datetime
from typing import Any


def _utc(value: datetime) -> datetime:
    return value.replace(tzinfo=UTC) if value.tzinfo is None else value


def _kind(value: Any) -> type:
    """Tipo a comparar. `Int64` de pymongo cuenta como `int`: el contrato no distingue
    int32 de int64 (el validador acepta los dos)."""
    if isinstance(value, int) and not isinstance(value, bool):
        return int
    return type(value)


def same_value(a: Any, b: Any) -> bool:
    """Igual en valor y en tipo: `7` != `7.0`, `True` != `1`, `None` != `MISSING`."""
    if _kind(a) is not _kind(b):
        return False
    if isinstance(a, datetime):
        return _utc(a) == _utc(b)
    if isinstance(a, float):
        return a == b or (math.isnan(a) and math.isnan(b))
    if isinstance(a, list | tuple):
        return len(a) == len(b) and all(same_value(x, y) for x, y in zip(a, b, strict=True))
    if isinstance(a, dict):
        return a.keys() == b.keys() and all(same_value(a[k], b[k]) for k in a)
    return bool(a == b)
