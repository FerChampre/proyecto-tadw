"""Identidad determinista de los registros de auditoría (plan §5.4)."""

import uuid
from typing import Any

from bson import ObjectId

from sanitizer.model import Action, AuditRecord, Category
from sanitizer.serialization import to_json_value

# = uuid5(NAMESPACE_URL, "urn:dcic-flix26:sanitizer:audit-record")
NAMESPACE = uuid.UUID("db12375a-2a19-5b22-a7f8-0c00761227b8")


def record_id(
    collection: str, document_id: str, field: str | None, category: Category | str
) -> str:
    """UUIDv5 de `(collection, document_id, field, category)`."""
    cat = category.value if isinstance(category, Category) else category
    return str(uuid.uuid5(NAMESPACE, f"{collection}|{document_id}|{field or ''}|{cat}"))


def make_record(
    *,
    category: Category,
    action: Action,
    collection: str,
    document_id: ObjectId,
    field: str | None,
    before: Any,
    after: Any,
    source: str = "rule",
    justification: str | None = None,
    llm_input: str | None = None,
) -> AuditRecord:
    """Arma el registro validando P7.

    La justificación y el texto que evaluó el LLM (`llm_input`) van si y solo si
    `source="llm"`.
    """
    if source not in ("rule", "llm"):
        raise ValueError(f"source inválido: {source!r}")
    if source == "llm" and not (isinstance(justification, str) and justification):
        raise ValueError("source='llm' exige una justificación no vacía")
    if source == "llm" and not (isinstance(llm_input, str) and llm_input):
        raise ValueError("source='llm' exige el texto que evaluó el LLM (llm_input)")
    if source == "rule" and (justification is not None or llm_input is not None):
        raise ValueError("source='rule' no admite justificación ni llm_input")
    doc_hex = str(document_id)
    return AuditRecord(
        record_id=record_id(collection, doc_hex, field, category),
        category=category,
        action=action,
        collection=collection,
        document_id=doc_hex,
        field=field,
        before=to_json_value(before),
        after=to_json_value(after),
        source=source,
        justification=justification,
        llm_input=llm_input,
    )
