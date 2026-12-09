"""Tests de los logs JSON (T02)."""

import json
import logging
from datetime import datetime

import pytest

from sanitizer.logs import setup_logging


def _lines(capsys: pytest.CaptureFixture[str]) -> list[dict]:
    out = capsys.readouterr().out
    return [json.loads(line) for line in out.splitlines()]


def test_line_has_base_fields_and_extras(capsys: pytest.CaptureFixture[str]) -> None:
    setup_logging()
    logging.getLogger("x").info("hola ñ", extra={"phase": "F1", "counts": {"a": 1}})
    (rec,) = _lines(capsys)
    assert rec["level"] == "info"
    assert rec["service"] == "sanitizer"
    assert rec["msg"] == "hola ñ"
    assert rec["phase"] == "F1"
    assert rec["counts"] == {"a": 1}
    assert rec["ts"].endswith("Z")
    datetime.fromisoformat(rec["ts"])


def test_levels_use_contract_names(capsys: pytest.CaptureFixture[str]) -> None:
    setup_logging("DEBUG")
    log = logging.getLogger("x")
    log.debug("d")
    log.warning("w")
    log.error("e")
    log.critical("c")
    assert [r["level"] for r in _lines(capsys)] == ["debug", "warn", "error", "error"]


def test_exception_goes_in_exc(capsys: pytest.CaptureFixture[str]) -> None:
    setup_logging()
    try:
        raise ValueError("boom")
    except ValueError:
        logging.getLogger("x").exception("fallo")
    (rec,) = _lines(capsys)
    assert "ValueError: boom" in rec["exc"]


def test_non_serializable_extra_uses_str(capsys: pytest.CaptureFixture[str]) -> None:
    setup_logging()
    logging.getLogger("x").info("m", extra={"obj": {1, 2}})
    (rec,) = _lines(capsys)
    assert rec["obj"] == "{1, 2}"


def test_calling_twice_does_not_duplicate(capsys: pytest.CaptureFixture[str]) -> None:
    setup_logging()
    setup_logging()
    logging.getLogger("x").info("una vez")
    assert len(_lines(capsys)) == 1


def test_las_librerias_ruidosas_quedan_en_warning() -> None:
    import logging

    from sanitizer.logs import setup_logging

    setup_logging()
    for name in ("pika", "httpx", "httpcore"):
        assert logging.getLogger(name).getEffectiveLevel() == logging.WARNING
