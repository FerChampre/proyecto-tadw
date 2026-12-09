"""Fechas futuras al momento de referencia (06 §3 regla 7, spec A15)."""

from datetime import UTC, datetime, timedelta

from sanitizer.rules.dates import clamp_future
from tests.support.clock import NOW


def test_una_fecha_futura_pasa_al_momento_de_referencia() -> None:
    assert clamp_future(datetime(2027, 4, 11, tzinfo=UTC), NOW) == NOW


def test_una_fecha_igual_o_anterior_no_cambia() -> None:
    assert clamp_future(NOW, NOW) == NOW
    past = datetime(2024, 3, 10, 0, 1, 43, tzinfo=UTC)
    assert clamp_future(past, NOW) == past


def test_un_milisegundo_despues_ya_es_futura() -> None:
    assert clamp_future(NOW + timedelta(milliseconds=1), NOW) == NOW


def test_una_fecha_irrecuperable_sigue_siendo_none() -> None:
    assert clamp_future(None, NOW) is None


def test_el_momento_de_referencia_va_en_utc_y_milisegundos() -> None:
    from datetime import timezone

    from sanitizer.lifecycle import reference_moment

    local = datetime(2026, 12, 4, 7, 30, 15, 123456, tzinfo=timezone(timedelta(hours=-3)))
    assert reference_moment(local) == datetime(2026, 12, 4, 10, 30, 15, 123000, tzinfo=UTC)
    assert reference_moment().tzinfo is not None
