"""Fechas futuras (06 §3 regla 7, spec A15).

Es una regla solo del sanitizer: no forma parte de 06 §2, que se comparte con
`catalog-api`. Por eso vive acá y no en `normalize.py`.
"""

from datetime import datetime


def clamp_future(value: datetime | None, now: datetime) -> datetime | None:
    """Una fecha posterior a `now` pasa a ser `now`; las demás, y `None`, no cambian."""
    if value is not None and value > now:
        return now
    return value
