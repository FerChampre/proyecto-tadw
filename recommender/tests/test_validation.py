"""Unit tests for defensive validation and dataset assembly."""

from __future__ import annotations

from app.data.validation import assemble_dataset, parse_movie_line, parse_rating_line


def test_parse_movie_canonical_and_raw_extended_json() -> None:
    canonical = parse_movie_line(
        {
            "id": "573a13a4f29313caabd10527",
            "title": "  A   Fish  Tale ",
            "year": 2000,
            "genres": ["Animation", "Comedy"],
            "directors": ["Stefan Fjeldmark"],
            "cast": ["Alan Rickman"],
            "writers": ["John Olsen"],
            "countries": ["Denmark"],
            "languages": ["English"],
            "plot": "Three children turn into fish.",
            "imdb": {"rating": 5.8, "votes": 3760},
            "type": "movie",
        }
    )
    assert canonical is not None
    assert canonical.id == "573a13a4f29313caabd10527"
    assert canonical.title == "A Fish Tale"
    assert canonical.imdb_rating == 5.8
    assert canonical.imdb_votes == 3760

    raw = parse_movie_line(
        {
            "_id": {"$oid": "573A13A4F29313CAABD10528"},
            "title": "Dirty Movie",
            "year": "2010è",
            "genres": "Action | Drama , Drama",
            "imdb": {"rating": "70.0", "votes": "1,234"},
        }
    )
    assert raw is not None
    assert raw.id == "573a13a4f29313caabd10528"
    assert raw.year == 2010
    assert raw.genres == ("Action", "Drama")
    assert raw.imdb_rating == 7.0
    assert raw.imdb_votes == 1234


def test_parse_movie_discards_missing_identity_or_title() -> None:
    assert parse_movie_line({"id": "invalid", "title": "Ok"}) is None
    assert parse_movie_line({"id": "573a13a4f29313caabd10527", "title": "   "}) is None
    assert parse_movie_line("not-a-dict") is None


def test_parse_rating_rejects_corrupt_and_anonymous() -> None:
    assert parse_rating_line({"user_id": "usr_0000", "movie_id": "573a13a4f29313caabd10527", "rating": 4}) is None
    assert parse_rating_line({"user_id": "usr_2001", "movie_id": "573a13a4f29313caabd10527", "rating": 4}) is None
    assert parse_rating_line({"user_id": "usr_9999", "movie_id": "573a13a4f29313caabd10527", "rating": 4}) is None
    assert parse_rating_line({"user_id": "", "movie_id": "573a13a4f29313caabd10527", "rating": 4}) is None
    assert parse_rating_line({"user_id": "usr_0001", "movie_id": "573a13a4f29313caabd10527", "rating": None}) is None
    assert parse_rating_line({"user_id": "usr_0001", "movie_id": "573a13a4f29313caabd10527", "rating": 999}) is None
    assert parse_rating_line({"user_id": "usr_0001", "movie_id": "573a13a4f29313caabd10527", "rating": True}) is None

    valid_upper = parse_rating_line(
        {
            "user_id": "usr_2000",
            "movie_id": "573a13a4f29313caabd10527",
            "rating": 5,
        }
    )
    assert valid_upper is not None
    assert valid_upper.user_id == "usr_2000"

    valid = parse_rating_line(
        {
            "user_id": "usr_0042",
            "movie_id": {"$oid": "573a13a4f29313caabd10527"},
            "rating": "4",
            "date": {"$date": "2025-01-10T12:00:00Z"},
        }
    )
    assert valid is not None
    assert valid.rating == 4
    assert valid.timestamp is not None


def test_assemble_dataset_drops_orphans_and_deduplicates_by_latest_date() -> None:
    m1 = "573a13a4f29313caabd10527"
    m_missing = "573a13a4f29313caabd99999"
    bundle = assemble_dataset(
        [
            {"id": m1, "title": "Movie One", "genres": ["Drama"]},
            {"id": m1, "title": "Movie One Dup", "genres": ["Drama"]},
            {"id": "bad", "title": "Broken"},
        ],
        [
            {"user_id": "usr_0001", "movie_id": m1, "rating": 2, "date": "2024-01-01T00:00:00Z"},
            {"user_id": "usr_0001", "movie_id": m1, "rating": 5, "date": "2025-01-01T00:00:00Z"},
            {"user_id": "usr_0001", "movie_id": m1, "rating": 1, "date": "2023-01-01T00:00:00Z"},
            {"user_id": "usr_0001", "movie_id": m_missing, "rating": 4, "date": "2025-01-01T00:00:00Z"},
        ],
    )
    assert len(bundle.movies) == 1
    assert len(bundle.ratings) == 1
    assert bundle.ratings[0].rating == 5
    assert bundle.stats.ratings_orphans == 1
    assert bundle.stats.ratings_deduplicated == 2
