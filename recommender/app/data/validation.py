"""Defensive parsing and validation for canonical export NDJSON and raw dataset files."""

from __future__ import annotations

import logging
import re
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Iterable

logger = logging.getLogger(__name__)

OBJECT_ID_RE = re.compile(r"^[0-9a-f]{24}$")
USER_ID_RE = re.compile(r"^usr_\d{4}$")
YEAR_DIGITS_RE = re.compile(r"(?<!\d)(18[7-9]\d|19\d\d|20[0-3]\d)(?!\d)")
GENRE_SPLIT_RE = re.compile(r"[,|/]+")


@dataclass(frozen=True)
class MovieRecord:
    """Validated movie metadata used for content & baseline models."""

    id: str
    title: str
    year: int | None
    genres: tuple[str, ...]
    directors: tuple[str, ...]
    cast: tuple[str, ...]
    writers: tuple[str, ...]
    countries: tuple[str, ...]
    languages: tuple[str, ...]
    plot: str
    imdb_rating: float | None
    imdb_votes: int | None
    media_type: str


@dataclass(frozen=True)
class RatingRecord:
    """Validated explicit rating interaction."""

    user_id: str
    movie_id: str
    rating: int
    timestamp: float | None


@dataclass
class DatasetStats:
    """Counters for observability during ingestion."""

    movies_seen: int = 0
    movies_accepted: int = 0
    movies_discarded: int = 0
    ratings_seen: int = 0
    ratings_accepted: int = 0
    ratings_discarded: int = 0
    ratings_orphans: int = 0
    ratings_deduplicated: int = 0


@dataclass
class DatasetBundle:
    """Clean, deduplicated movies and ratings ready for training."""

    movies: list[MovieRecord]
    ratings: list[RatingRecord]
    stats: DatasetStats = field(default_factory=DatasetStats)


def extract_object_id(value: Any) -> str | None:
    """Extract a 24-hex lowercase string from either a string or Mongo Extended JSON."""
    if isinstance(value, dict) and "$oid" in value:
        value = value["$oid"]
    if not isinstance(value, str):
        return None
    normalized = value.strip().lower()
    if OBJECT_ID_RE.match(normalized):
        return normalized
    return None


def parse_timestamp(value: Any) -> float | None:
    """Parse ISO-8601 date, Mongo {$date: ...}, or epoch ms/s into UTC epoch seconds."""
    if value is None or isinstance(value, bool):
        return None
    if isinstance(value, dict) and "$date" in value:
        value = value["$date"]
    if isinstance(value, (int, float)):
        num = float(value)
        if num > 1e11:  # epoch milliseconds
            num /= 1000.0
        if 0.0 <= num <= 4.1e9:
            return num
        return None
    if isinstance(value, datetime):
        dt = value if value.tzinfo else value.replace(tzinfo=timezone.utc)
        return dt.timestamp()
    if not isinstance(value, str):
        return None
    text = value.strip()
    if not text:
        return None
    if text.endswith("Z"):
        text = text[:-1] + "+00:00"
    try:
        dt = datetime.fromisoformat(text)
    except ValueError:
        return None
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    return dt.timestamp()


def _parse_year(value: Any) -> int | None:
    if value is None or isinstance(value, bool):
        return None
    current_max = datetime.now(timezone.utc).year + 2
    if isinstance(value, int):
        return value if 1870 <= value <= current_max else None
    if isinstance(value, float):
        iv = int(value)
        return iv if 1870 <= iv <= current_max else None
    if isinstance(value, str):
        match = YEAR_DIGITS_RE.search(value)
        if match:
            iv = int(match.group(1))
            return iv if 1870 <= iv <= current_max else None
    return None


def _parse_str_list(value: Any, split_delimiters: bool = False) -> tuple[str, ...]:
    if value is None:
        return ()
    items: list[str] = []
    if isinstance(value, str):
        raw_items = GENRE_SPLIT_RE.split(value) if split_delimiters else [value]
    elif isinstance(value, list):
        raw_items = []
        for elem in value:
            if isinstance(elem, str):
                if split_delimiters:
                    raw_items.extend(GENRE_SPLIT_RE.split(elem))
                else:
                    raw_items.append(elem)
    else:
        return ()

    seen: set[str] = set()
    for item in raw_items:
        cleaned = " ".join(item.split()).strip()
        if cleaned and cleaned not in seen:
            seen.add(cleaned)
            items.append(cleaned)
    return tuple(items)


def _parse_imdb_rating(value: Any) -> float | None:
    if value is None or isinstance(value, bool):
        return None
    try:
        num = float(str(value).strip()) if isinstance(value, str) else float(value)
    except (ValueError, TypeError):
        return None
    if 0.0 <= num <= 10.0:
        return round(num, 1)
    if 10.0 < num <= 100.0 and num != 14.5 and (num % 1.0 == 0.0):
        scaled = round(num / 10.0, 1)
        if 0.0 <= scaled <= 10.0:
            return scaled
    return None


def _parse_imdb_votes(value: Any) -> int | None:
    if value is None or isinstance(value, bool):
        return None
    if isinstance(value, int):
        return value if value >= 0 else None
    if isinstance(value, float):
        iv = int(value)
        return iv if iv >= 0 else None
    if isinstance(value, str):
        cleaned = value.replace(",", "").strip()
        if not cleaned:
            return None
        try:
            iv = int(cleaned)
        except ValueError:
            return None
        return iv if iv >= 0 else None
    return None


def _parse_rating_value(value: Any) -> int | None:
    if value is None or isinstance(value, bool):
        return None
    if isinstance(value, int):
        return value if 1 <= value <= 5 else None
    if isinstance(value, float):
        if value.is_integer():
            iv = int(value)
            return iv if 1 <= iv <= 5 else None
        return None
    if isinstance(value, str):
        cleaned = value.strip()
        if not cleaned:
            return None
        try:
            iv = int(cleaned)
        except ValueError:
            return None
        return iv if 1 <= iv <= 5 else None
    return None


def parse_movie_line(raw: Any) -> MovieRecord | None:
    """Validate and normalize a movie JSON object; returns None if unusable."""
    if not isinstance(raw, dict):
        return None

    movie_id = extract_object_id(raw.get("id") if "id" in raw else raw.get("_id"))
    if movie_id is None:
        return None

    raw_title = raw.get("title")
    if not isinstance(raw_title, str):
        return None
    title = " ".join(raw_title.split()).strip()
    if not title:
        return None

    imdb = raw.get("imdb") if isinstance(raw.get("imdb"), dict) else {}
    plot_raw = raw.get("plot")
    plot = " ".join(plot_raw.split()).strip() if isinstance(plot_raw, str) else ""

    media_type_raw = raw.get("type")
    media_type = (
        media_type_raw.strip().lower()
        if isinstance(media_type_raw, str) and media_type_raw.strip()
        else "movie"
    )

    return MovieRecord(
        id=movie_id,
        title=title,
        year=_parse_year(raw.get("year")),
        genres=_parse_str_list(raw.get("genres"), split_delimiters=True),
        directors=_parse_str_list(raw.get("directors")),
        cast=_parse_str_list(raw.get("cast")),
        writers=_parse_str_list(raw.get("writers")),
        countries=_parse_str_list(raw.get("countries")),
        languages=_parse_str_list(raw.get("languages")),
        plot=plot,
        imdb_rating=_parse_imdb_rating(imdb.get("rating")),
        imdb_votes=_parse_imdb_votes(imdb.get("votes")),
        media_type=media_type,
    )


def is_valid_user_id(value: Any) -> bool:
    """Return True if value matches usr_0001..usr_2000 per 01-modelo-canonico.md §2.2."""
    if not isinstance(value, str) or not USER_ID_RE.match(value):
        return False
    num = int(value[4:])
    return 1 <= num <= 2000


def parse_rating_line(raw: Any) -> RatingRecord | None:
    """Validate a rating JSON object; returns None if user, movie_id, or rating is invalid."""
    if not isinstance(raw, dict):
        return None

    user_raw = raw.get("user_id")
    if not isinstance(user_raw, str):
        return None
    user_id = user_raw.strip()
    if not is_valid_user_id(user_id):
        return None

    movie_id = extract_object_id(raw.get("movie_id"))
    if movie_id is None:
        return None

    rating = _parse_rating_value(raw.get("rating"))
    if rating is None:
        return None

    ts = parse_timestamp(raw.get("date"))
    return RatingRecord(user_id=user_id, movie_id=movie_id, rating=rating, timestamp=ts)


def assemble_dataset(
    movies_iter: Iterable[Any],
    ratings_iter: Iterable[Any],
) -> DatasetBundle:
    """Filter, validate, and deduplicate movies and ratings into a consistent bundle."""
    stats = DatasetStats()
    movies_by_id: dict[str, MovieRecord] = {}

    for raw in movies_iter:
        stats.movies_seen += 1
        rec = parse_movie_line(raw)
        if rec is None:
            stats.movies_discarded += 1
            continue
        if rec.id not in movies_by_id:
            movies_by_id[rec.id] = rec
            stats.movies_accepted += 1

    ratings_by_pair: dict[tuple[str, str], RatingRecord] = {}
    for raw in ratings_iter:
        stats.ratings_seen += 1
        rec = parse_rating_line(raw)
        if rec is None:
            stats.ratings_discarded += 1
            continue
        if rec.movie_id not in movies_by_id:
            stats.ratings_orphans += 1
            continue
        key = (rec.user_id, rec.movie_id)
        existing = ratings_by_pair.get(key)
        if existing is None:
            ratings_by_pair[key] = rec
            stats.ratings_accepted += 1
        else:
            stats.ratings_deduplicated += 1
            if rec.timestamp is not None and (
                existing.timestamp is None or rec.timestamp >= existing.timestamp
            ):
                ratings_by_pair[key] = rec
            elif existing.timestamp is None and rec.timestamp is None:
                ratings_by_pair[key] = rec

    logger.info(
        "Dataset assembled",
        extra={
            "movies_accepted": stats.movies_accepted,
            "movies_discarded": stats.movies_discarded,
            "ratings_accepted": stats.ratings_accepted,
            "ratings_discarded": stats.ratings_discarded,
            "ratings_orphans": stats.ratings_orphans,
            "ratings_deduplicated": stats.ratings_deduplicated,
        },
    )
    return DatasetBundle(
        movies=list(movies_by_id.values()),
        ratings=list(ratings_by_pair.values()),
        stats=stats,
    )
