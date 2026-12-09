"""T21: el verificador de postcondiciones detecta lo que tiene que detectar (spec §8).

- Con el mini-dataset crudo, cada postcondición que el crudo rompe informa una violación.
- Con el resultado esperado (`expected.json`) cargado, el verificador no informa nada.
- `check_audit` acepta los registros esperados y rechaza que falte, sobre o no cuadre uno.
"""

import copy
import json
import re
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

import httpx
import pytest
from bson import ObjectId
from pymongo.database import Database

from tests.support.fake_llm import FakeLLM
from tests.support.fixtures import (
    REFERENCE_NOW,
    REFERENCE_YEAR,
    MiniDataset,
    apply_llm_plan,
    insert_raw,
    load_mini,
)
from tests.support.postconditions import (
    check_all,
    check_audit,
    check_database,
    check_state,
)

pytestmark = pytest.mark.integration

REPO_ROOT = Path(__file__).resolve().parents[3]
FINISHED = ["curation_started", "curation_finished"]
# Las del 1 al 14 que el crudo rompe, más la 19 (tiene una fecha futura). La 13 no:
# el dataset real no trae `rating_source` (ver `test_postcondicion_13`).
BROKEN_BY_RAW = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 14, 19]


def _schemas() -> dict[str, dict[str, Any]]:
    """Validadores de 06 §3.1 (los dos bloques ```json del documento)."""
    text = (REPO_ROOT / "docs/contratos/06-reglas-de-curacion.md").read_text()
    movies, reviews = (json.loads(block) for block in re.findall(r"```json\n(.*?)```", text, re.S))
    return {"movies": movies, "reviews": reviews}


def _violations(db: Database[Any], number: int) -> list[str]:
    problems = check_database(db, REFERENCE_YEAR, REFERENCE_NOW)
    return [v for v in problems if v.startswith(f"{number}:")]


def _record_dicts(mini: MiniDataset) -> list[dict[str, Any]]:
    """Registros esperados como objetos `record` (01 §3.4) con `source` y `justification`."""
    records = []
    for category, action, collection, document_id, field in mini.expected_records:
        imputed = action == "imputed"
        records.append(
            {
                "category": category,
                "action": action,
                "collection": collection,
                "document_id": document_id,
                "field": field,
                "source": "llm" if imputed else "rule",
                "justification": mini.llm_plan[document_id]["justification"] if imputed else None,
            }
        )
    return records


@pytest.fixture(scope="module")
def mini() -> MiniDataset:
    return load_mini()


@pytest.fixture
def curated_db(mongo_db: Database[Any], mini: MiniDataset) -> Database[Any]:
    """Resultado esperado, con validador, índices y marca como los deja la curación.

    El validador se aplica **antes** de insertar: así Mongo también comprueba que los
    documentos esperados cumplen el esquema de 06 §3.1.
    """
    schemas = _schemas()
    for name in ("movies", "reviews"):
        mongo_db.create_collection(
            name,
            validator={"$jsonSchema": schemas[name]["$jsonSchema"]},
            validationLevel="strict",
            validationAction="error",
        )
    mongo_db["movies"].create_index([("imdb.id", 1)], unique=True)
    mongo_db["reviews"].create_index([("user_id", 1), ("movie_id", 1)], unique=True)
    mongo_db["reviews"].create_index([("movie_id", 1), ("user_id", 1)])  # el de la cátedra
    mongo_db["movies"].insert_many(mini.expected_movies)
    mongo_db["reviews"].insert_many(mini.expected_reviews)
    mongo_db["curation"].insert_one({"_id": "current", "finished_at": datetime.now(UTC)})
    return mongo_db


# --- Crudo: cada postcondición rota se detecta ---------------------------------


@pytest.mark.parametrize("number", BROKEN_BY_RAW)
def test_el_crudo_rompe_la_postcondicion(mongo_db: Database[Any], number: int) -> None:
    insert_raw(mongo_db)

    assert _violations(mongo_db, number), f"la postcondición {number} no informó nada"


def test_postcondicion_13(mongo_db: Database[Any]) -> None:
    insert_raw(mongo_db)
    # El crudo solo trae `rating_source: "llm"` (F5.8), que es válido.
    assert _violations(mongo_db, 13) == []

    reviews = load_mini().reviews
    for source, user in (("user", "usr_0001"), (None, "usr_0002")):
        extra = copy.deepcopy(reviews[0])
        extra.update(_id=ObjectId(), user_id=user, rating_source=source)
        mongo_db["reviews"].insert_one(extra)

    assert len(_violations(mongo_db, 13)) == 2


def test_el_crudo_no_tiene_la_marca_ni_los_estados(mongo_db: Database[Any]) -> None:
    insert_raw(mongo_db)

    assert check_state(mongo_db, [])  # sin marca y sin estados


# --- Esperado: no informa nada --------------------------------------------------


def test_el_esperado_cumple_las_postcondiciones_1_a_15(curated_db: Database[Any]) -> None:
    assert check_database(curated_db, REFERENCE_YEAR, REFERENCE_NOW) == []
    assert check_state(curated_db, FINISHED) == []


def test_el_esperado_tiene_la_cantidad_prevista(
    curated_db: Database[Any], mini: MiniDataset
) -> None:
    # Un salvavidas: si algún día `expected.json` se pierde documentos, esto avisa.
    assert curated_db["movies"].count_documents({}) == len(mini.expected_movies) > 0
    assert curated_db["reviews"].count_documents({}) == len(mini.expected_reviews) > 0


@pytest.mark.parametrize(
    "states",
    [
        [],
        ["curation_started"],
        ["curation_finished", "curation_started"],
        ["curation_started", "curation_finished", "curation_started"],
    ],
)
def test_check_state_rechaza_estados_incompletos(
    curated_db: Database[Any], states: list[str]
) -> None:
    assert any(v.startswith("15:") for v in check_state(curated_db, states))


def test_check_state_acepta_una_curacion_reiniciada(curated_db: Database[Any]) -> None:
    states = ["curation_started", "curation_started", "curation_finished"]
    assert check_state(curated_db, states) == []


def test_check_state_sin_marca(curated_db: Database[Any]) -> None:
    curated_db["curation"].delete_many({})

    assert any(v.startswith("15:") for v in check_state(curated_db, FINISHED))


# --- Auditoría -------------------------------------------------------------------


def test_check_audit_acepta_los_registros_esperados(
    curated_db: Database[Any], mini: MiniDataset
) -> None:
    assert check_audit(mini.movies, mini.reviews, curated_db, _record_dicts(mini)) == []


def test_check_all_acepta_el_esperado(curated_db: Database[Any], mini: MiniDataset) -> None:
    problems = check_all(
        mini.movies,
        mini.reviews,
        curated_db,
        _record_dicts(mini),
        FINISHED,
        REFERENCE_YEAR,
        REFERENCE_NOW,
    )
    assert problems == []


def test_check_audit_informa_si_falta_un_registro(
    curated_db: Database[Any], mini: MiniDataset
) -> None:
    records = _record_dicts(mini)
    removed = records.pop(0)

    problems = check_audit(mini.movies, mini.reviews, curated_db, records)

    assert any(v.startswith("16:") and removed["document_id"] in v for v in problems)


def test_check_audit_informa_si_falta_el_registro_de_un_documento_eliminado(
    curated_db: Database[Any], mini: MiniDataset
) -> None:
    records = [r for r in _record_dicts(mini) if r["field"] is not None]

    problems = check_audit(mini.movies, mini.reviews, curated_db, records)

    assert any("eliminado" in v for v in problems)


def test_check_audit_informa_un_registro_de_mas(
    curated_db: Database[Any], mini: MiniDataset
) -> None:
    extra = {
        "category": "title_whitespace",
        "action": "normalized",
        "collection": "movies",
        "document_id": str(mini.expected_movies[0]["_id"]),  # M01, que no cambia
        "field": "title",
        "source": "rule",
        "justification": None,
    }

    problems = check_audit(mini.movies, mini.reviews, curated_db, [*_record_dicts(mini), extra])

    assert any(v.startswith("16:") and "sin cambio correspondiente" in v for v in problems)


def test_check_audit_informa_un_registro_repetido(
    curated_db: Database[Any], mini: MiniDataset
) -> None:
    records = _record_dicts(mini)

    problems = check_audit(mini.movies, mini.reviews, curated_db, [*records, records[0]])

    assert any(v.startswith("16:") and "2 registros" in v for v in problems)


def test_check_audit_informa_un_cambio_sin_registro(
    curated_db: Database[Any], mini: MiniDataset
) -> None:
    movie = mini.expected_movies[0]  # M01: sin cambios entre crudo y esperado
    curated_db["movies"].update_one({"_id": movie["_id"]}, {"$set": {"title": "Otro título"}})

    problems = check_audit(mini.movies, mini.reviews, curated_db, _record_dicts(mini))

    assert any(v.startswith("16:") and "'title'" in v for v in problems)


def test_check_audit_distingue_el_tipo_aunque_el_valor_sea_igual(
    curated_db: Database[Any], mini: MiniDataset
) -> None:
    # M01 tiene `imdb.rating: 8.0`; pasarlo a entero 8 es un cambio de tipo sin registro.
    movie = mini.expected_movies[0]
    curated_db["movies"].update_one(
        {"_id": movie["_id"]}, {"$set": {"imdb.rating": 8}}, bypass_document_validation=True
    )

    problems = check_audit(mini.movies, mini.reviews, curated_db, _record_dicts(mini))

    assert any("'imdb.rating'" in v for v in problems)


def test_check_audit_informa_un_campo_que_aparece_sin_merge(
    curated_db: Database[Any], mini: MiniDataset
) -> None:
    # M08 no tiene `year` ni en el crudo ni en el esperado: no se materializa (A9).
    movie_id = next(m["_id"] for m in mini.expected_movies if "year" not in m)
    curated_db["movies"].update_one({"_id": movie_id}, {"$set": {"year": None}})
    records = _record_dicts(mini)
    records.append(
        {
            "category": "invalid_year",
            "action": "normalized",
            "collection": "movies",
            "document_id": str(movie_id),
            "field": "year",
            "source": "rule",
            "justification": None,
        }
    )

    problems = check_audit(mini.movies, mini.reviews, curated_db, records)

    assert any(v.startswith("16:") and "ganó el campo 'year'" in v for v in problems)


def test_check_audit_17_pide_justificacion_en_las_imputadas(
    curated_db: Database[Any], mini: MiniDataset
) -> None:
    records = _record_dicts(mini)
    for record in records:
        if record["action"] == "imputed":
            record["justification"] = " "
            break

    problems = check_audit(mini.movies, mini.reviews, curated_db, records)

    assert [v for v in problems if v.startswith("17:")]
    assert not [v for v in problems if v.startswith("16:")]


def test_check_audit_17_pide_source_llm(curated_db: Database[Any], mini: MiniDataset) -> None:
    records = _record_dicts(mini)
    for record in records:
        if record["action"] == "imputed":
            record["source"] = "rule"
            break

    assert [
        v
        for v in check_audit(mini.movies, mini.reviews, curated_db, records)
        if v.startswith("17:")
    ]


def test_check_audit_una_reseña_que_ya_venia_imputada_no_pide_registro(
    curated_db: Database[Any], mini: MiniDataset
) -> None:
    # F5.8: la reseña con `rating_source: "llm"` ya estaba así en el crudo.
    already = [r for r in mini.reviews if r.get("rating_source") == "llm"]
    assert already
    assert check_audit(mini.movies, mini.reviews, curated_db, _record_dicts(mini)) == []


# --- Plan del LLM ------------------------------------------------------------------


def test_el_plan_del_llm_se_aplica_al_falso(fake_llm: FakeLLM, mini: MiniDataset) -> None:
    apply_llm_plan(fake_llm, mini.llm_plan)
    ids = list(mini.llm_plan)

    body = {"items": [{"id": i, "text": "texto"} for i in ids]}
    response = httpx.post(f"{fake_llm.url}/v1/rating-inference", json=body)

    answered = {item["id"]: item for item in response.json()["items"]}
    assert len(answered) == len(ids) - 1  # una sola reseña está omitida
    kinds = {entry["type"] for entry in mini.llm_plan.values()}
    assert kinds == {"rating", "invalid_output", "omitted", "item"}
    for review_id, entry in mini.llm_plan.items():
        if entry["type"] == "rating":
            assert answered[review_id]["rating"] == entry["rating"]
            assert answered[review_id]["justification"] == entry["justification"]
        elif entry["type"] == "invalid_output":
            assert answered[review_id]["error"] == "invalid_output"
        elif entry["type"] == "omitted":
            assert review_id not in answered
        else:
            assert {k: answered[review_id].get(k) for k in entry["fields"]} == entry["fields"]
