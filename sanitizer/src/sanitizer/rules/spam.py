"""Comentarios basura (06 §3, regla 4)."""

from typing import Any

SPAM_VALUES: frozenset[str] = frozenset(
    {
        "",
        "...",
        "???",
        "1234",
        "none",
        "ok",
        "no comment",
        "idk",
        "asdf",
        "nice",
        "good",
        "movie",
        "asdfghjkl",
        "n/a",
        "test",
    }
)


def is_spam_comment(value: Any) -> bool:
    """`True` si el comentario, recortado y en minúsculas, está en la lista cerrada."""
    return isinstance(value, str) and value.strip().lower() in SPAM_VALUES
