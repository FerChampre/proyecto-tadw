"""T16: reintentos con backoff exponencial con tope (plan §5.7)."""

import logging

import pytest

from sanitizer.retry import retry_forever


class Transient(Exception):
    pass


def _failing(times: int, value: str = "ok"):
    """Función que lanza `Transient` las primeras `times` veces y después devuelve `value`."""
    calls = {"n": 0}

    def fn() -> str:
        calls["n"] += 1
        if calls["n"] <= times:
            raise Transient("todavía no")
        return value

    return fn, calls


def _is_transient(exc: BaseException) -> bool:
    return isinstance(exc, Transient)


def test_devuelve_el_valor_sin_esperar() -> None:
    sleeps: list[float] = []

    result = retry_forever(
        lambda: 42, is_transient=_is_transient, what="x", max_backoff_s=30, sleep=sleeps.append
    )

    assert result == 42
    assert sleeps == []


def test_espera_1_2_4_hasta_el_tope() -> None:
    sleeps: list[float] = []
    fn, calls = _failing(7)

    result = retry_forever(
        fn, is_transient=_is_transient, what="x", max_backoff_s=10, sleep=sleeps.append
    )

    assert result == "ok"
    assert calls["n"] == 8
    assert sleeps == [1, 2, 4, 8, 10, 10, 10]


def test_el_tope_menor_que_la_primera_espera() -> None:
    sleeps: list[float] = []
    fn, _ = _failing(2)

    retry_forever(fn, is_transient=_is_transient, what="x", max_backoff_s=0.5, sleep=sleeps.append)

    assert sleeps == [0.5, 0.5]


def test_propaga_las_no_transitorias_sin_reintentar() -> None:
    sleeps: list[float] = []
    calls = {"n": 0}

    def fn() -> None:
        calls["n"] += 1
        raise ValueError("bug")

    with pytest.raises(ValueError, match="bug"):
        retry_forever(
            fn, is_transient=_is_transient, what="x", max_backoff_s=30, sleep=sleeps.append
        )

    assert calls["n"] == 1
    assert sleeps == []


def test_una_no_transitoria_despues_de_transitorias_se_propaga() -> None:
    sleeps: list[float] = []
    calls = {"n": 0}

    def fn() -> None:
        calls["n"] += 1
        raise Transient("x") if calls["n"] < 3 else ValueError("bug")

    with pytest.raises(ValueError):
        retry_forever(
            fn, is_transient=_is_transient, what="x", max_backoff_s=30, sleep=sleeps.append
        )

    assert sleeps == [1, 2]


def test_loguea_warning_con_what_intento_y_espera(caplog: pytest.LogCaptureFixture) -> None:
    fn, _ = _failing(2)

    with caplog.at_level(logging.WARNING):
        retry_forever(
            fn,
            is_transient=_is_transient,
            what="mongo.snapshot",
            max_backoff_s=30,
            sleep=lambda _s: None,
        )

    records = [r for r in caplog.records if r.levelno == logging.WARNING]
    assert len(records) == 2
    assert [r.what for r in records] == ["mongo.snapshot"] * 2  # type: ignore[attr-defined]
    assert [r.attempt for r in records] == [1, 2]  # type: ignore[attr-defined]
    assert [r.wait_s for r in records] == [1, 2]  # type: ignore[attr-defined]


# --- Espera fija (503 de llm-adapter) ------------------------------------------


class Unavailable(Exception):
    pass


def _is_transient_or_unavailable(exc: BaseException) -> bool:
    return isinstance(exc, Transient | Unavailable)


def _fixed_for_unavailable(exc: BaseException) -> float | None:
    return 5 if isinstance(exc, Unavailable) else None


def _raising(*errors: Exception):
    """Función que lanza `errors` en orden y después devuelve "ok"."""
    pending = list(errors)

    def fn() -> str:
        if pending:
            raise pending.pop(0)
        return "ok"

    return fn


def test_espera_fija_sin_crecer_ni_tope() -> None:
    sleeps: list[float] = []
    fn = _raising(*(Unavailable() for _ in range(6)))

    result = retry_forever(
        fn,
        is_transient=_is_transient_or_unavailable,
        what="x",
        max_backoff_s=1,  # el tope del backoff no aplica a la espera fija
        sleep=sleeps.append,
        fixed_wait_s=_fixed_for_unavailable,
    )

    assert result == "ok"
    assert sleeps == [5] * 6


def test_la_espera_fija_no_hace_avanzar_el_backoff() -> None:
    sleeps: list[float] = []
    fn = _raising(Transient(), Unavailable(), Unavailable(), Transient(), Transient())

    retry_forever(
        fn,
        is_transient=_is_transient_or_unavailable,
        what="x",
        max_backoff_s=30,
        sleep=sleeps.append,
        fixed_wait_s=_fixed_for_unavailable,
    )

    assert sleeps == [1, 5, 5, 2, 4]


def test_la_espera_fija_loguea_warning_con_la_espera(caplog: pytest.LogCaptureFixture) -> None:
    with caplog.at_level(logging.WARNING):
        retry_forever(
            _raising(Unavailable(), Unavailable()),
            is_transient=_is_transient_or_unavailable,
            what="llm-adapter",
            max_backoff_s=30,
            sleep=lambda _s: None,
            fixed_wait_s=_fixed_for_unavailable,
        )

    records = [r for r in caplog.records if r.levelno == logging.WARNING]
    assert [r.attempt for r in records] == [1, 2]  # type: ignore[attr-defined]
    assert [r.wait_s for r in records] == [5, 5]  # type: ignore[attr-defined]


def test_una_no_transitoria_se_propaga_aunque_haya_espera_fija() -> None:
    sleeps: list[float] = []

    with pytest.raises(ValueError, match="bug"):
        retry_forever(
            _raising(Unavailable(), ValueError("bug")),
            is_transient=_is_transient_or_unavailable,
            what="x",
            max_backoff_s=30,
            sleep=sleeps.append,
            fixed_wait_s=_fixed_for_unavailable,
        )

    assert sleeps == [5]
