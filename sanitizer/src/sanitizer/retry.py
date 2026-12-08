"""Reintentos con backoff exponencial con tope (plan §5.7, 03 §6)."""

import logging
import time
from collections.abc import Callable

log = logging.getLogger(__name__)


def retry_forever[T](
    fn: Callable[[], T],
    *,
    is_transient: Callable[[BaseException], bool],
    what: str,
    max_backoff_s: float,
    sleep: Callable[[float], None] = time.sleep,
    fixed_wait_s: Callable[[BaseException], float | None] | None = None,
) -> T:
    """Llama a `fn` hasta que no falle de forma transitoria.

    Espera 1, 2, 4… segundos (tope `max_backoff_s`) entre intentos, sin límite de intentos.
    Si `fixed_wait_s` devuelve una espera para la excepción, se usa esa y el backoff no
    avanza. Una excepción no transitoria se propaga.
    """
    attempt = 0
    wait_s = 1.0
    while True:
        try:
            return fn()
        except Exception as exc:
            if not is_transient(exc):
                raise
            attempt += 1
            wait = fixed_wait_s(exc) if fixed_wait_s is not None else None
            if wait is None:
                wait = min(wait_s, max_backoff_s)
                wait_s *= 2
            log.warning(
                "falla transitoria en %s; reintento en %s s",
                what,
                wait,
                extra={"what": what, "attempt": attempt, "wait_s": wait, "error": repr(exc)},
            )
            sleep(wait)
