"""Executor (T19, plan §5.2, P2) con publicador y Mongo falsos."""

from collections.abc import Sequence

from bson import ObjectId

from sanitizer.executor import Executor, runs
from sanitizer.model import Action, AuditRecord, Category, Change
from sanitizer.phases.common import delete_change, set_change


class Journal:
    """Registra en un solo lugar lo que hacen el publicador y Mongo, en orden."""

    def __init__(self) -> None:
        self.events: list[tuple[str, str]] = []

    def publish_record(self, record: AuditRecord) -> AuditRecord:
        self.events.append(("publish", record.document_id))
        return record

    def apply(self, collection: str, changes: Sequence[Change]) -> None:
        assert all(c.collection == collection for c in changes)
        self.events.append(("apply", ",".join(c.record.document_id for c in changes)))


def change(collection: str, n: int) -> Change:
    oid = ObjectId(f"{n:024x}")
    return set_change(collection, oid, "x", 1, 2, Category.INVALID_YEAR)


def hexid(n: int) -> str:
    return f"{n:024x}"


def test_publica_todo_el_tramo_antes_de_escribirlo() -> None:
    journal = Journal()
    Executor(journal, journal).apply([change("movies", 1), change("movies", 2)])
    assert journal.events == [
        ("publish", hexid(1)),
        ("publish", hexid(2)),
        ("apply", f"{hexid(1)},{hexid(2)}"),
    ]


def test_los_tramos_respetan_el_orden_de_la_lista() -> None:
    changes = [change("movies", 1), change("reviews", 2), change("reviews", 3), change("movies", 4)]
    assert [[c.collection for c in run] for run in runs(changes)] == [
        ["movies"],
        ["reviews", "reviews"],
        ["movies"],
    ]
    journal = Journal()
    Executor(journal, journal).apply(changes)
    applies = [e for e in journal.events if e[0] == "apply"]
    assert applies == [
        ("apply", hexid(1)),
        ("apply", f"{hexid(2)},{hexid(3)}"),
        ("apply", hexid(4)),
    ]


def test_un_tramo_no_supera_el_maximo() -> None:
    changes = [change("reviews", n) for n in range(1, 1202)]
    assert [len(run) for run in runs(changes)] == [500, 500, 201]
    assert [len(run) for run in runs(changes, max_run=2)][:2] == [2, 2]


def test_lista_vacia_no_hace_nada() -> None:
    journal = Journal()
    assert Executor(journal, journal).apply([]) == {}
    assert journal.events == []


def test_devuelve_los_conteos_por_categoria_y_accion() -> None:
    journal = Journal()
    deleted = delete_change("reviews", {"_id": ObjectId(hexid(9))}, Category.ORPHAN_REVIEW)
    counts = Executor(journal, journal).apply([change("movies", 1), change("movies", 2), deleted])
    assert counts == {
        (Category.INVALID_YEAR, Action.NORMALIZED): 2,
        (Category.ORPHAN_REVIEW, Action.DELETED): 1,
    }
