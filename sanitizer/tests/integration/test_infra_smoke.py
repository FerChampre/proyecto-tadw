"""T15: humo de la infraestructura de tests (Mongo, RabbitMQ y llm-adapter falso)."""

import time
from typing import Any

import httpx
import pytest
from pymongo.database import Database

from tests.support.fake_llm import DEFAULT_JUSTIFICATION, FakeLLM, default_rating
from tests.support.rabbit_reader import publish_json, read_queue, read_stream

pytestmark = pytest.mark.integration


# --- Mongo -----------------------------------------------------------------


def test_mongo_arranca_vacio_y_acepta_escrituras(mongo_db: Database[Any]) -> None:
    assert mongo_db.list_collection_names() == []
    mongo_db["movies"].insert_one({"title": "dejado por este test"})
    assert mongo_db["movies"].count_documents({}) == 1


def test_mongo_vuelve_a_empezar_vacio(mongo_db: Database[Any]) -> None:
    # Si el test anterior corrió antes, dejó datos; la base tiene que estar limpia igual.
    assert mongo_db.list_collection_names() == []


# --- RabbitMQ --------------------------------------------------------------


def test_curation_change_applied_llega_a_la_cola_del_auditor(clean_broker: str) -> None:
    publish_json(clean_broker, "curation", "curation.change_applied", {"record": {"n": 1}})
    publish_json(clean_broker, "curation", "curation.change_applied", {"record": {"n": 2}})

    assert read_queue(clean_broker, "auditor.curation-changes", expected=2) == [
        {"record": {"n": 1}},
        {"record": {"n": 2}},
    ]
    # Los mensajes quedaron confirmados: la cola ya está vacía.
    assert read_queue(clean_broker, "auditor.curation-changes", timeout_s=0.3) == []


def test_el_stream_se_lee_desde_first_en_orden(clean_broker: str) -> None:
    states = ["curation_started", "curation_finished", "indexed"]
    for state in states:
        publish_json(clean_broker, "", "system.state", {"state": state})

    expected = [{"state": s} for s in states]
    assert read_stream(clean_broker, expected=3) == expected
    # Leer no borra: una segunda lectura desde `first` ve lo mismo.
    assert read_stream(clean_broker, expected=3) == expected


def test_el_stream_arranca_vacio_en_cada_test(clean_broker: str) -> None:
    # El test anterior dejó tres mensajes; la limpieza por test tiene que haberlos borrado.
    assert read_stream(clean_broker, timeout_s=0.5) == []


def test_la_limpieza_vacia_las_colas_de_trabajo(clean_broker: str) -> None:
    publish_json(clean_broker, "curation", "curation.change_applied", {"record": {"n": 99}})
    # Sin leer: el test siguiente tiene que encontrar la cola vacía.


def test_las_colas_de_trabajo_arrancan_vacias(clean_broker: str) -> None:
    assert read_queue(clean_broker, "auditor.curation-changes", timeout_s=0.3) == []


# --- llm-adapter falso -----------------------------------------------------


def _post(fake: FakeLLM, ids: list[str], **kwargs: Any) -> httpx.Response:
    items = [{"id": i, "text": f"texto de {i}"} for i in ids]
    return httpx.post(f"{fake.url}/v1/rating-inference", json={"items": items}, **kwargs)


def _by_id(response: httpx.Response) -> dict[str, dict[str, Any]]:
    return {item["id"]: item for item in response.json()["items"]}


def test_fake_llm_por_defecto_da_una_nota_determinista(fake_llm: FakeLLM) -> None:
    response = _post(fake_llm, ["a", "b"])

    assert response.status_code == 200
    items = _by_id(response)
    for review_id in ("a", "b"):
        assert items[review_id] == {
            "id": review_id,
            "rating": default_rating(review_id),
            "justification": DEFAULT_JUSTIFICATION,
            "error": None,
        }
        assert 1 <= items[review_id]["rating"] <= 5


def test_fake_llm_nota_invalid_output_y_omitida_por_resena(fake_llm: FakeLLM) -> None:
    fake_llm.set_rating("r1", 2, "porque sí")
    fake_llm.set_invalid_output("r2")
    fake_llm.set_omitted("r3")

    items = _by_id(_post(fake_llm, ["r1", "r2", "r3", "r4"]))

    assert items["r1"] == {"id": "r1", "rating": 2, "justification": "porque sí", "error": None}
    assert items["r2"] == {
        "id": "r2",
        "rating": None,
        "justification": None,
        "error": "invalid_output",
    }
    assert "r3" not in items
    assert items["r4"]["rating"] == default_rating("r4")


def test_fake_llm_item_arbitrario(fake_llm: FakeLLM) -> None:
    fake_llm.set_item("r1", rating=7, justification="fuera de rango", error=None)
    fake_llm.set_item("r2", rating=3, error=None)  # sin `justification`

    items = _by_id(_post(fake_llm, ["r1", "r2"]))

    assert items["r1"]["rating"] == 7
    assert "justification" not in items["r2"]


def test_fake_llm_503_en_las_primeras_llamadas(fake_llm: FakeLLM) -> None:
    fake_llm.fail_with_503(2)

    first, second, third = (_post(fake_llm, ["a"]) for _ in range(3))

    for failed in (first, second):
        assert failed.status_code == 503
        assert failed.json()["error"]["code"] == "dependency_unavailable"
        assert "Retry-After" in failed.headers
    assert third.status_code == 200
    assert fake_llm.call_count == 3


def test_fake_llm_demora_la_respuesta(fake_llm: FakeLLM) -> None:
    fake_llm.delay(3)

    started = time.monotonic()
    with pytest.raises(httpx.ReadTimeout):
        _post(fake_llm, ["a"], timeout=0.3)
    assert time.monotonic() - started < 2


def test_fake_llm_demora_solo_las_primeras_llamadas(fake_llm: FakeLLM) -> None:
    fake_llm.delay(3, calls=1)

    with pytest.raises(httpx.ReadTimeout):
        _post(fake_llm, ["a"], timeout=0.3)
    # El servidor atiende en hilos: la segunda llamada no espera a la primera.
    assert _post(fake_llm, ["a"], timeout=1).status_code == 200


def test_fake_llm_otro_status(fake_llm: FakeLLM) -> None:
    fake_llm.respond_status(400)

    response = _post(fake_llm, ["a"])

    assert response.status_code == 400
    assert response.json()["error"]["code"] == "invalid_request"


def test_fake_llm_guarda_los_pedidos(fake_llm: FakeLLM) -> None:
    _post(fake_llm, ["a", "b"])
    _post(fake_llm, ["c"])

    assert fake_llm.call_count == 2
    assert fake_llm.requested_ids == ["a", "b", "c"]
    assert fake_llm.requests[0]["items"][0] == {"id": "a", "text": "texto de a"}


def test_fake_llm_arranca_limpio_en_cada_test(fake_llm: FakeLLM) -> None:
    # Los tests anteriores programaron 503, status 400, etc.
    assert fake_llm.call_count == 0
    assert _post(fake_llm, ["a"]).status_code == 200
