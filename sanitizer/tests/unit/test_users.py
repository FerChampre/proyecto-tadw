import pytest

from sanitizer.rules.users import is_valid_user_id


@pytest.mark.parametrize("value", ["usr_0001", "usr_0100", "usr_1999", "usr_2000"])
def test_valid(value: str) -> None:
    assert is_valid_user_id(value)


@pytest.mark.parametrize(
    "value",
    ["usr_0000", "", "usr_2001", "usr_4000", "usr_1", "usr_00010", " usr_0001",
     "USR_0001", "usr_0001\n", None, 1, b"usr_0001"],
)  # fmt: skip
def test_invalid(value) -> None:
    assert not is_valid_user_id(value)
