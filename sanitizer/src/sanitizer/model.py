"""Modelo interno: centinela de campo ausente, enums de 01 §3.4.1 y registros."""

from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass
from datetime import UTC, datetime
from enum import StrEnum
from typing import Any, Literal

from bson import ObjectId


class _Missing:
    """Tipo del centinela `MISSING` (campo ausente, distinto de `None`)."""

    _instance: _Missing | None = None

    def __new__(cls) -> _Missing:
        if cls._instance is None:
            cls._instance = super().__new__(cls)
        return cls._instance

    def __repr__(self) -> str:
        return "MISSING"

    def __reduce__(self) -> str:
        # Copias y pickle devuelven siempre el mismo objeto.
        return "MISSING"


MISSING = _Missing()


class Category(StrEnum):
    """Taxonomía cerrada de anomalías (01 §3.4.1)."""

    DUPLICATE_MOVIE = "duplicate_movie"
    MISSING_TITLE = "missing_title"
    INVALID_YEAR = "invalid_year"
    INVALID_RUNTIME = "invalid_runtime"
    MALFORMED_GENRES = "malformed_genres"
    INVALID_IMDB_RATING = "invalid_imdb_rating"
    INVALID_IMDB_VOTES = "invalid_imdb_votes"
    TITLE_WHITESPACE = "title_whitespace"
    SPAM_COMMENT = "spam_comment"
    INVALID_DATE = "invalid_date"
    ORPHAN_REVIEW = "orphan_review"
    DUPLICATE_VOTE = "duplicate_vote"
    ANONYMOUS_REVIEW = "anonymous_review"
    RATING_WRONG_TYPE = "rating_wrong_type"
    RATING_OUT_OF_RANGE = "rating_out_of_range"
    MISSING_RATING = "missing_rating"


class Action(StrEnum):
    """Qué se hizo con el dato (01 §3.4)."""

    NORMALIZED = "normalized"
    DELETED = "deleted"
    MERGED = "merged"
    REASSIGNED = "reassigned"
    IMPUTED = "imputed"


def _iso_utc(value: datetime) -> str:
    """ISO-8601 UTC con `Z`; una fecha sin zona se toma como UTC."""
    if value.tzinfo is None:
        value = value.replace(tzinfo=UTC)
    return value.astimezone(UTC).strftime("%Y-%m-%dT%H:%M:%S.%f")[:-3] + "Z"


@dataclass(frozen=True)
class AuditRecord:
    """Registro de auditoría (01 §3.4). `before` y `after` ya van serializados."""

    record_id: str
    category: Category
    action: Action
    collection: str
    document_id: str
    field: str | None
    before: Any
    after: Any
    source: str
    justification: str | None
    # Texto que evaluó el LLM (el `comment` de la reseña); solo si `source = "llm"`.
    llm_input: str | None = None
    occurred_at: datetime | None = None

    def to_dict(self) -> dict[str, Any]:
        """Vista `AuditRecord` de 01 §4."""
        return {
            "record_id": self.record_id,
            "category": str(self.category),
            "action": str(self.action),
            "collection": self.collection,
            "document_id": self.document_id,
            "field": self.field,
            "before": self.before,
            "after": self.after,
            "source": self.source,
            "justification": self.justification,
            "llm_input": self.llm_input,
            "occurred_at": (None if self.occurred_at is None else _iso_utc(self.occurred_at)),
        }


@dataclass(frozen=True)
class Change:
    """Un cambio planificado: lo que se escribe y su registro de auditoría."""

    collection: str
    document_id: ObjectId
    kind: Literal["set", "delete"]
    set_fields: Mapping[str, Any]
    record: AuditRecord
