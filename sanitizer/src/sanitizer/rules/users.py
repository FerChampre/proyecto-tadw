"""Usuarios válidos (06 §3, regla 1)."""

import re
from typing import Any

_USER_ID = re.compile(r"usr_([0-9]{4})")


def is_valid_user_id(value: Any) -> bool:
    """`usr_0001` a `usr_2000`."""
    if type(value) is not str:
        return False
    match = _USER_ID.fullmatch(value)
    return match is not None and 1 <= int(match.group(1)) <= 2000
