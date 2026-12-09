import copy
from datetime import UTC, datetime

from bson import ObjectId

from sanitizer.model import MISSING, Action, AuditRecord, Category, Change

CONTRACT_CATEGORIES = {
    "duplicate_movie", "missing_title", "invalid_year", "invalid_runtime",
    "malformed_genres", "invalid_imdb_rating", "invalid_imdb_votes",
    "title_whitespace", "spam_comment", "invalid_date", "orphan_review",
    "duplicate_vote", "anonymous_review", "rating_wrong_type",
    "rating_out_of_range", "missing_rating",
}  # fmt: skip


def test_category_matches_contract() -> None:
    assert {c.value for c in Category} == CONTRACT_CATEGORIES
    assert len(Category) == 16


def test_action_values() -> None:
    assert {a.value for a in Action} == {
        "normalized", "deleted", "merged", "reassigned", "imputed",
    }  # fmt: skip


def test_missing_sentinel() -> None:
    assert repr(MISSING) == "MISSING"
    assert MISSING is not None
    assert copy.deepcopy(MISSING) is MISSING


def _record(**kw) -> AuditRecord:
    base = dict(
        record_id="r", category=Category.INVALID_YEAR, action=Action.NORMALIZED,
        collection="movies", document_id="a" * 24, field="year",
        before="2008", after=2008, source="rule", justification=None,
    )  # fmt: skip
    return AuditRecord(**{**base, **kw})


def test_audit_record_to_dict() -> None:
    d = _record().to_dict()
    assert set(d) == {
        "record_id", "category", "action", "collection", "document_id",
        "field", "before", "after", "source", "justification", "llm_input", "occurred_at",
    }  # fmt: skip
    assert d["llm_input"] is None
    assert d["category"] == "invalid_year" and type(d["category"]) is str
    assert d["action"] == "normalized" and type(d["action"]) is str
    assert d["occurred_at"] is None


def test_audit_record_occurred_at_iso() -> None:
    at = datetime(2026, 12, 4, 10, 0, 0, 250000, tzinfo=UTC)
    assert _record(occurred_at=at).to_dict()["occurred_at"] == "2026-12-04T10:00:00.250Z"


def test_change_is_frozen() -> None:
    change = Change("movies", ObjectId(), "delete", {}, _record())
    try:
        change.kind = "set"  # type: ignore[misc]
    except AttributeError:
        return
    raise AssertionError("Change debería ser inmutable")
