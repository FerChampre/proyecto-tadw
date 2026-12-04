"""Reglas determinísticas de normalización (06 §2). Aceptan `MISSING`."""

import math
import re
from datetime import UTC, datetime, timedelta
from typing import Any

GENRES: tuple[str, ...] = (
    "Action", "Adventure", "Animation", "Biography", "Comedy", "Crime",
    "Documentary", "Drama", "Family", "Fantasy", "Film-Noir", "History",
    "Horror", "Music", "Musical", "Mystery", "News", "Romance", "Sci-Fi",
    "Short", "Sport", "Talk-Show", "Thriller", "War", "Western",
)  # fmt: skip

_MIN_YEAR = 1870
_EPOCH = datetime(1970, 1, 1, tzinfo=UTC)
_FOUR_DIGITS = re.compile(r"(?<![0-9])([0-9]{4})(?![0-9])")
_HOURS_MINUTES = re.compile(r"([0-9]+)\s*h(?:\s*([0-9]+)\s*m)?")
_MINUTES = re.compile(r"([0-9]+)\s*(?:min|m)?")
_DECIMAL = re.compile(r"[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)")
_DIGITS = re.compile(r"[0-9]+")
_GENRE_SEPARATORS = re.compile(r"[,|/]")
_ISO_DATE = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}")
_DAY_FIRST = re.compile(r"([0-9]{2})/([0-9]{2})/([0-9]{4})")


def _is_int(value: Any) -> bool:
    """Entero de verdad: un `bool` no cuenta, `Int64` de pymongo sí."""
    return isinstance(value, int) and not isinstance(value, bool)


def _is_number(value: Any) -> bool:
    return _is_int(value) or isinstance(value, float)


def normalize_title(value: Any) -> str | None:
    """Recorta y colapsa espacios; vacío o no string da `None` (§2.1)."""
    if not isinstance(value, str):
        return None
    return " ".join(value.split()) or None


def normalize_year(value: Any, released: Any, reference_year: int) -> int | None:
    """Año válido en `1870..reference_year`, con `released` como respaldo (§2.2)."""

    def valid(year: int) -> bool:
        return _MIN_YEAR <= year <= reference_year

    if _is_int(value):
        value = int(value)
        if valid(value):
            return value
        if value < 0 and valid(-value):
            return -value
    elif isinstance(value, str):
        match = _FOUR_DIGITS.search(value)
        if match and valid(int(match.group(1))):
            return int(match.group(1))
    if isinstance(released, datetime):
        if released.tzinfo is None:
            released = released.replace(tzinfo=UTC)
        year = released.astimezone(UTC).year
        if valid(year):
            return year
    return None


def normalize_runtime(value: Any) -> int | None:
    """Minutos enteros `> 0` (§2.3)."""
    if _is_int(value):
        return abs(int(value)) or None
    if not isinstance(value, str):
        return None
    text = value.strip().lower()
    if match := _HOURS_MINUTES.fullmatch(text):
        minutes = int(match.group(1)) * 60 + int(match.group(2) or 0)
    elif match := _MINUTES.fullmatch(text):
        minutes = int(match.group(1))
    else:
        return None
    return minutes or None


def normalize_genres(value: Any) -> list[str]:
    """Géneros del catálogo cerrado, sin duplicados y en orden (§2.4)."""
    if isinstance(value, str):
        items = [value]
    elif isinstance(value, list):
        items = [v for v in value if isinstance(v, str)]
    else:
        return []
    result: list[str] = []
    for item in items:
        for token in _GENRE_SEPARATORS.split(item):
            token = token.strip()
            if token in GENRES and token not in result:
                result.append(token)
    return result


def normalize_imdb_rating(value: Any) -> float | None:
    """Rating `0.0..10.0` con un decimal; escala por 10 los enteros de 11 a 100 (§2.5)."""
    if _is_number(value):
        number = float(value)
    elif isinstance(value, str) and _DECIMAL.fullmatch(text := value.strip()):
        number = float(text)
    else:
        return None
    if not math.isfinite(number):
        return None
    if 0.0 <= number <= 10.0:
        return round(number, 1)
    if 10.0 < number <= 100.0 and number == math.floor(number):
        return round(number / 10, 1)
    return None


def normalize_imdb_votes(value: Any) -> int | None:
    """Votos enteros `>= 0`; acepta strings con comas de miles (§2.6)."""
    if _is_int(value):
        return int(value) if value >= 0 else None
    if isinstance(value, str):
        text = value.strip().replace(",", "")
        if _DIGITS.fullmatch(text):
            return int(text)
    return None


def normalize_review_rating(value: Any) -> int | None:
    """Entero `1..5`, o string `"1".."5"` (§2.8)."""
    if _is_int(value):
        return int(value) if 1 <= value <= 5 else None
    if isinstance(value, str) and re.fullmatch(r"[1-5]", value.strip()):
        return int(value.strip())
    return None


def _truncate_ms(value: datetime) -> datetime:
    """Precisión de una fecha BSON: milisegundos."""
    return value.replace(microsecond=value.microsecond // 1000 * 1000)


def _parse_date_string(text: str) -> datetime | None:
    try:
        if match := _DAY_FIRST.fullmatch(text):
            day, month, year = (int(g) for g in match.groups())
            return datetime(year, month, day, tzinfo=UTC)
        if _ISO_DATE.fullmatch(text):
            return datetime.fromisoformat(text).replace(tzinfo=UTC)
        return datetime.fromisoformat(text)
    except ValueError:
        return None


def normalize_review_date(value: Any) -> datetime | None:
    """Fecha UTC con zona y precisión de milisegundos (§2.9)."""
    result: datetime | None
    if isinstance(value, datetime):
        result = value
    elif _is_int(value):
        try:
            result = _EPOCH + timedelta(milliseconds=int(value))
        except OverflowError:
            return None
    elif isinstance(value, str):
        result = _parse_date_string(value.strip())
    else:
        return None
    if result is None:
        return None
    if result.tzinfo is None:
        result = result.replace(tzinfo=UTC)
    return _truncate_ms(result.astimezone(UTC))
