"""Aplica los cambios que planifica una fase (plan §5.2).

Es el único lugar donde se publica y se escribe. Garantiza P2 (RF-SAN-11): un cambio
llega a Mongo recién cuando el broker confirmó su registro de auditoría.
"""

from collections import Counter
from collections.abc import Sequence
from typing import Protocol

from sanitizer.model import Action, AuditRecord, Category, Change

MAX_RUN = 500


class Store(Protocol):
    def apply(self, collection: str, changes: Sequence[Change]) -> None: ...


class RecordPublisher(Protocol):
    def publish_record(self, record: AuditRecord) -> AuditRecord: ...


def runs(changes: Sequence[Change], max_run: int = MAX_RUN) -> list[list[Change]]:
    """Tramos de cambios **consecutivos** de la misma colección, de hasta `max_run`."""
    result: list[list[Change]] = []
    for change in changes:
        last = result[-1] if result else None
        if last and last[-1].collection == change.collection and len(last) < max_run:
            last.append(change)
        else:
            result.append([change])
    return result


class Executor:
    def __init__(self, store: Store, publisher: RecordPublisher, *, max_run: int = MAX_RUN) -> None:
        self._store = store
        self._publisher = publisher
        self._max_run = max_run

    def apply(self, changes: Sequence[Change]) -> Counter[tuple[Category, Action]]:
        """Publica y aplica en orden. Devuelve cuántos cambios hubo por (categoría, acción)."""
        counts: Counter[tuple[Category, Action]] = Counter()
        for run in runs(changes, self._max_run):
            for change in run:
                self._publisher.publish_record(change.record)  # bloquea hasta el confirm
            self._store.apply(run[0].collection, run)
            counts.update((c.record.category, c.record.action) for c in run)
        return counts
