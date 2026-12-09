"""T20: los esquemas del validador son copia de los bloques JSON de 06 §3.1."""

import json
import re
from pathlib import Path

from sanitizer.infra.mongo import load_validator_schemas

CONTRACT = Path(__file__).resolve().parents[3] / "docs" / "contratos" / "06-reglas-de-curacion.md"


def _contract_blocks() -> list[dict]:
    """Los bloques ```json de la sección 3.1, en orden (`movies`, `reviews`)."""
    text = CONTRACT.read_text(encoding="utf-8")
    section = text.split("### 3.1 Validador", 1)[1].split("\n## ", 1)[0]
    return [json.loads(block) for block in re.findall(r"```json\n(.*?)```", section, re.DOTALL)]


def test_el_contrato_tiene_dos_bloques() -> None:
    assert len(_contract_blocks()) == 2


def test_los_esquemas_son_iguales_a_los_del_contrato() -> None:
    movies, reviews = _contract_blocks()

    assert load_validator_schemas() == {"movies": movies, "reviews": reviews}


def test_cada_esquema_es_un_json_schema() -> None:
    for schema in load_validator_schemas().values():
        assert list(schema) == ["$jsonSchema"]
