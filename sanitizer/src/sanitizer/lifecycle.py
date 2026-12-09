"""Ciclo de vida del sanitizer (spec §3, plan §4).

    si hay marca de curación: terminar sin hacer nada                  (C1, warm start)
    si no: curation_started → F1…F8 → F9 → curation_finished → marca    (C2, cold start)

Una dependencia caída se reintenta sin terminar el proceso (C5, C6). Cualquier otro
error termina con código 1 (C7). Retomar una curación cortada está fuera de alcance
(spec §9, A16): se arranca de cero con `docker compose down -v`.
"""

import logging
import time
from collections import Counter
from collections.abc import Callable
from datetime import UTC, datetime

from sanitizer.config import Config, ConfigError
from sanitizer.executor import Executor
from sanitizer.infra.llm_client import LlmClient
from sanitizer.infra.mongo import MongoStore
from sanitizer.infra.publisher import Publisher
from sanitizer.logs import setup_logging
from sanitizer.model import Action, Category, Change
from sanitizer.phases import (
    f1_invalid_users,
    f2_missing_title,
    f3_orphans,
    f4_duplicate_votes,
    f5_imputation,
    f6_duplicate_movies,
    f7_movies,
    f8_reviews,
)
from sanitizer.phases.common import Snapshot

log = logging.getLogger("sanitizer")

Plan = Callable[[Snapshot, datetime], list[Change]]
Counts = Counter[tuple[Category, Action]]

# Orden de spec §5. F5 va aparte porque llama al LLM.
BEFORE_LLM: tuple[tuple[str, Plan], ...] = (
    ("F1", f1_invalid_users.plan),
    ("F2", f2_missing_title.plan),
    ("F3", f3_orphans.plan),
    ("F4", f4_duplicate_votes.plan),
)
AFTER_LLM: tuple[tuple[str, Plan], ...] = (
    ("F6", f6_duplicate_movies.plan),
    ("F7", f7_movies.plan),
    ("F8", f8_reviews.plan),
)


def _as_dict(counts: Counts) -> dict[str, int]:
    return {f"{category}/{action}": n for (category, action), n in sorted(counts.items())}


def _log_phase_end(phase: str, counts: Counts) -> None:
    log.info(
        "fase %s terminada",
        phase,
        extra={"phase": phase, "records": sum(counts.values()), "counts": _as_dict(counts)},
    )


def _impute(
    store: MongoStore,
    executor: Executor,
    publisher: Publisher,
    llm: LlmClient,
    batch_size: int,
) -> Counts:
    """F5: elimina lo que no tiene texto (A7) y manda el resto al LLM, lote por lote."""
    selection = f5_imputation.select(store.snapshot())
    counts = executor.apply(selection.without_text)
    pending = selection.to_infer
    total = len(pending)
    for start in range(0, total, batch_size):
        batch = pending[start : start + batch_size]
        response = llm.infer(f5_imputation.request_items(batch))
        counts += executor.apply(f5_imputation.to_changes(batch, response))
        publisher.keepalive()  # una llamada larga al LLM no debe tirar la conexión AMQP
        done = start + len(batch)
        log.info(
            "F5: %d de %d reseñas resueltas",
            done,
            total,
            extra={"phase": "F5", "done": done, "pending": total - done},
        )
    return counts


def reference_moment(now: datetime | None = None) -> datetime:
    """Momento de referencia de la curación (spec §3): UTC y en milisegundos, como una
    fecha BSON. Lo que se guarda en Mongo coincide con el `after` de su registro."""
    moment = (now or datetime.now(UTC)).astimezone(UTC)
    return moment.replace(microsecond=moment.microsecond // 1000 * 1000)


def run(
    config: Config,
    *,
    now: datetime | None = None,
    sleep: Callable[[float], None] = time.sleep,
) -> None:
    """Corre una curación completa, o nada si ya hay marca.

    `now` (el momento de referencia) y `sleep` existen para los tests.
    """
    store = MongoStore(config, sleep=sleep)
    try:
        if store.has_curation_mark():
            log.info("ya hay marca de curación: warm start, no se hace nada")
            return
        moment = reference_moment(now)
        publisher = Publisher(config, sleep=sleep)
        llm = LlmClient(config, sleep=sleep)
        try:
            publisher.publish_state("curation_started")
            log.info("curación iniciada", extra={"reference_moment": moment.isoformat()})
            executor = Executor(store, publisher)

            for phase, plan in BEFORE_LLM:
                _log_phase_end(phase, executor.apply(plan(store.snapshot(), moment)))
            _log_phase_end("F5", _impute(store, executor, publisher, llm, config.llm_batch_size))
            for phase, plan in AFTER_LLM:
                _log_phase_end(phase, executor.apply(plan(store.snapshot(), moment)))

            # F9: los índices crean las colecciones que `collMod` necesita.
            store.ensure_indexes()
            store.apply_validators()
            log.info("fase F9 terminada: índices y validador aplicados", extra={"phase": "F9"})

            publisher.publish_state("curation_finished")  # bloquea hasta el confirm
            store.save_curation_mark(datetime.now(UTC))  # recién después: 02 §6
            log.info("curación terminada")
        finally:
            llm.close()
            publisher.close()
    finally:
        store.close()


def main() -> int:
    """Punto de entrada del proceso. Devuelve 0 si terminó bien y 1 ante un error (C7)."""
    setup_logging()
    try:
        config = Config.from_env()
        _ = config.mongo_database  # valida que el URI traiga la base
    except ConfigError as exc:
        log.error("configuración inválida: %s", exc)
        return 1
    try:
        run(config)
    except Exception:
        log.exception("error inesperado: el proceso termina con código 1")
        return 1
    return 0
