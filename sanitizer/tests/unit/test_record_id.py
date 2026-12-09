import pytest
from bson import ObjectId

from sanitizer.model import Action, Category
from sanitizer.record_id import NAMESPACE, make_record, record_id

# Vectores de plan §5.4: no pueden cambiar nunca.
VECTORS = [
    ("reviews", "6af3753e68313c9a2da138a5", "rating", "missing_rating",
     "66a36015-6826-5f3b-8de6-4e4e488afb84"),
    ("movies", "573a13a4f29313caabd10527", None, "duplicate_movie",
     "9c4505c3-87b7-56db-aa6a-3673474e59b7"),
]  # fmt: skip


@pytest.mark.parametrize(("coll", "doc", "field", "cat", "expected"), VECTORS)
def test_vectors(coll, doc, field, cat, expected) -> None:
    assert record_id(coll, doc, field, cat) == expected
    assert record_id(coll, doc, field, Category(cat)) == expected


def test_namespace() -> None:
    import uuid

    assert NAMESPACE == uuid.uuid5(uuid.NAMESPACE_URL, "urn:dcic-flix26:sanitizer:audit-record")


def test_deterministic_and_field_none_equals_empty() -> None:
    a = record_id("movies", "a" * 24, None, "duplicate_movie")
    assert a == record_id("movies", "a" * 24, None, "duplicate_movie")
    assert a == record_id("movies", "a" * 24, "", "duplicate_movie")
    assert a != record_id("movies", "a" * 24, "year", "duplicate_movie")


def _make(**kw):
    args = dict(
        category=Category.MISSING_RATING, action=Action.IMPUTED, collection="reviews",
        document_id=ObjectId("6af3753e68313c9a2da138a5"), field="rating",
        before=None, after=4,
    )  # fmt: skip
    return make_record(**{**args, **kw})


def test_make_record_computes_id_and_serializes() -> None:
    oid = ObjectId("573a13a4f29313caabd10527")
    rec = make_record(
        category=Category.DUPLICATE_MOVIE, action=Action.MERGED, collection="movies",
        document_id=oid, field=None, before={"_id": oid},
        after=ObjectId("6af3753e68313c9a2da138a5"),
    )  # fmt: skip
    assert rec.record_id == VECTORS[1][4]
    assert rec.document_id == "573a13a4f29313caabd10527"
    assert rec.before == {"_id": "573a13a4f29313caabd10527"}
    assert rec.after == "6af3753e68313c9a2da138a5"
    assert rec.source == "rule" and rec.justification is None
    assert rec.occurred_at is None


def test_make_record_llm_with_justification_and_input() -> None:
    rec = _make(source="llm", justification="El texto es positivo.", llm_input="Great film.")
    assert rec.record_id == VECTORS[0][4]  # llm_input no cambia la identidad
    assert rec.source == "llm"
    assert rec.to_dict()["llm_input"] == "Great film."


@pytest.mark.parametrize("justification", [None, "", 5])
def test_llm_requires_justification(justification) -> None:
    with pytest.raises(ValueError):
        _make(source="llm", justification=justification, llm_input="Great film.")


@pytest.mark.parametrize("llm_input", [None, "", 5])
def test_llm_requires_llm_input(llm_input) -> None:
    with pytest.raises(ValueError, match="llm_input"):
        _make(source="llm", justification="El texto es positivo.", llm_input=llm_input)


@pytest.mark.parametrize("extra", [{"justification": "algo"}, {"llm_input": "Great film."}])
def test_rule_forbids_justification_and_llm_input(extra) -> None:
    with pytest.raises(ValueError):
        _make(source="rule", **extra)


def test_invalid_source() -> None:
    with pytest.raises(ValueError):
        _make(source="human")
