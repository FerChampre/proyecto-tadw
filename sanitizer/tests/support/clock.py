"""Momento de referencia fijo para los tests (spec §3).

En producción es el instante en que arranca la curación. Los tests le pasan esta fecha
para que los resultados esperados no dependan del día en que corren.
"""

from datetime import UTC, datetime

NOW = datetime(2026, 12, 4, tzinfo=UTC)
