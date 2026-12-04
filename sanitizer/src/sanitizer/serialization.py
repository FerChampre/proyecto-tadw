"""Serialización de `before` y `after` a JSON (plan §5.5)."""

import json
import math
from collections.abc import Mapping
from datetime import UTC, datetime
from typing import Any

from bson import ObjectId

from sanitizer.model import MISSING


def _iso(value: datetime) -> str:
    """ISO-8601 UTC con `Z`; milisegundos solo si no son cero."""
    if value.tzinfo is None:
        value = value.replace(tzinfo=UTC)
    value = value.astimezone(UTC)
    text = value.strftime("%Y-%m-%dT%H:%M:%S")
    millis = value.microsecond // 1000
    return f"{text}.{millis:03d}Z" if millis else f"{text}Z"


def to_json_value(value: Any) -> Any:
    """Convierte un valor de Mongo a algo que `json` pueda emitir."""
    if value is MISSING or value is None:
        return None
    if isinstance(value, bool | int | str):
        return value
    if isinstance(value, float):
        if math.isnan(value):
            return "NaN"
        if math.isinf(value):
            return "Infinity" if value > 0 else "-Infinity"
        return value
    if isinstance(value, ObjectId):
        return str(value)
    if isinstance(value, datetime):
        return _iso(value)
    if isinstance(value, Mapping):
        return {k: to_json_value(v) for k, v in value.items()}
    if isinstance(value, list | tuple):
        return [to_json_value(v) for v in value]
    raise TypeError(f"Tipo no serializable: {type(value).__name__}")


def document_to_json(doc: Mapping[str, Any]) -> dict[str, Any]:
    """Documento completo a JSON, con `_id` renombrado a `id` (01 §4)."""
    result = to_json_value(doc)
    return {("id" if k == "_id" else k): v for k, v in result.items()}


def dumps(value: Any) -> str:
    """JSON como texto; `7.0` sale como `7.0`."""
    return json.dumps(to_json_value(value), ensure_ascii=False, allow_nan=False)
