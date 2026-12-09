import pytest

from sanitizer.rules.spam import SPAM_VALUES, is_spam_comment


def test_closed_list_size() -> None:
    assert len(SPAM_VALUES) == 15


@pytest.mark.parametrize(
    "value",
    ["", "   ", "...", "???", "1234", "None", "none", "OK", "  OK ", "no comment",
     "idk", "asdf", "nice", "good", "movie", "asdfghjkl", "N/A", "n/a", "test"],
)  # fmt: skip
def test_spam(value: str) -> None:
    assert is_spam_comment(value)


@pytest.mark.parametrize(
    "value", ["Great movie, loved the ending", "okay I guess", "nice acting", None, 5]
)
def test_not_spam(value) -> None:
    assert not is_spam_comment(value)
