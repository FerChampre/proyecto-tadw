"""T18: cliente de `llm-adapter` contra el falso (docs/contratos/05 §5)."""

import dataclasses
import logging

import pytest

from sanitizer.config import Config
from sanitizer.infra.llm_client import LlmAdapterError, LlmClient
from tests.support.fake_llm import DEFAULT_JUSTIFICATION, FakeLLM, default_rating


def _config(fake: FakeLLM, **overrides: float | str) -> Config:
    base = Config(
        mongo_uri="mongodb://unused/db",
        mongo_timeout_s=1,
        rabbitmq_uri="amqp://unused",
        rabbitmq_timeout_s=1,
        llm_adapter_url=fake.url,
        llm_adapter_timeout_s=5,
        retry_max_backoff_s=30,
        llm_batch_size=20,
    )
    return dataclasses.replace(base, **overrides)


@pytest.fixture
def sleeps() -> list[float]:
    return []


@pytest.fixture
def client(fake_llm: FakeLLM, sleeps: list[float]):
    llm = LlmClient(_config(fake_llm), sleep=sleeps.append)
    yield llm
    llm.close()


def test_una_respuesta_valida_se_devuelve_tal_cual(client: LlmClient, fake_llm: FakeLLM) -> None:
    items = client.infer([("a", "texto a"), ("b", "texto b")])

    assert sorted(items, key=lambda i: i["id"]) == [
        {
            "id": i,
            "rating": default_rating(i),
            "justification": DEFAULT_JUSTIFICATION,
            "error": None,
        }
        for i in ("a", "b")
    ]


def test_no_valida_los_items(client: LlmClient, fake_llm: FakeLLM) -> None:
    fake_llm.set_item("r1", rating=7, error=None)  # fuera de rango y sin justification
    fake_llm.set_invalid_output("r2")

    items = client.infer([("r1", "x"), ("r2", "y")])

    assert items == [
        {"id": "r1", "rating": 7, "error": None},
        {"id": "r2", "rating": None, "justification": None, "error": "invalid_output"},
    ]


def test_el_cuerpo_enviado_tiene_el_formato_del_contrato(
    client: LlmClient, fake_llm: FakeLLM
) -> None:
    client.infer([("6af3753e68313c9a2da138a5", "Muy buena"), ("abc", "Mala")])

    assert fake_llm.requests == [
        {
            "items": [
                {"id": "6af3753e68313c9a2da138a5", "text": "Muy buena"},
                {"id": "abc", "text": "Mala"},
            ]
        }
    ]


def test_F5_7_reintenta_los_503_cada_5_s_y_devuelve_la_respuesta(
    client: LlmClient, fake_llm: FakeLLM, sleeps: list[float], caplog: pytest.LogCaptureFixture
) -> None:
    fake_llm.set_invalid_output("b")
    fake_llm.fail_with_503(3)

    with caplog.at_level(logging.WARNING):
        items = client.infer([("a", "texto"), ("b", "otro")])

    # Recién cuando el adaptador responde se devuelve la respuesta, con el invalid_output
    # tal cual: decidir qué se elimina es de F5.
    assert [(i["id"], i["error"]) for i in items] == [("a", None), ("b", "invalid_output")]
    assert fake_llm.call_count == 4
    assert sleeps == [5, 5, 5]  # espera fija, sin esperar de verdad
    # Siempre se reenvía el mismo lote: no avanza ni se descarta.
    assert all(body == fake_llm.requests[0] for body in fake_llm.requests)
    retries = [r for r in caplog.records if r.levelno == logging.WARNING]
    assert [r.wait_s for r in retries] == [5, 5, 5]  # type: ignore[attr-defined]


def test_F5_7_el_503_espera_siempre_lo_mismo_sin_tope_ni_crecimiento(
    fake_llm: FakeLLM, sleeps: list[float]
) -> None:
    fake_llm.fail_with_503(8)
    config = _config(fake_llm, llm_adapter_retry_s=2, retry_max_backoff_s=1)
    llm = LlmClient(config, sleep=sleeps.append)
    try:
        llm.infer([("a", "t")])
    finally:
        llm.close()

    assert sleeps == [2] * 8


def test_un_timeout_se_reintenta(
    fake_llm: FakeLLM, sleeps: list[float], caplog: pytest.LogCaptureFixture
) -> None:
    fake_llm.delay(5, calls=2)
    llm = LlmClient(_config(fake_llm, llm_adapter_timeout_s=0.3), sleep=sleeps.append)
    try:
        with caplog.at_level(logging.WARNING):
            items = llm.infer([("a", "texto")])
    finally:
        llm.close()

    assert [i["id"] for i in items] == ["a"]
    assert fake_llm.call_count == 3
    assert sleeps == [1, 2]
    assert any(r.levelno == logging.WARNING for r in caplog.records)


def _sleeps_until_stop(sleeps: list[float], stop_after: int):
    """`sleep` que anota la espera y corta el reintento sin fin tras `stop_after` esperas."""

    class Stop(Exception):
        pass

    def sleep(seconds: float) -> None:
        sleeps.append(seconds)
        if len(sleeps) == stop_after:
            raise Stop

    return sleep, Stop


def test_un_error_de_red_se_reintenta_con_backoff(sleeps: list[float], fake_llm: FakeLLM) -> None:
    # Puerto sin nadie escuchando: la conexión se rechaza siempre. Cortamos tras 3 esperas.
    sleep, stop = _sleeps_until_stop(sleeps, 3)
    llm = LlmClient(
        dataclasses.replace(_config(fake_llm), llm_adapter_url="http://127.0.0.1:1"), sleep=sleep
    )
    try:
        with pytest.raises(stop):
            llm.infer([("a", "t")])
    finally:
        llm.close()

    assert sleeps == [1, 2, 4]  # backoff exponencial: la espera fija es solo para el 503


def test_el_backoff_de_un_error_de_red_tiene_tope(sleeps: list[float], fake_llm: FakeLLM) -> None:
    sleep, stop = _sleeps_until_stop(sleeps, 5)
    config = _config(fake_llm, llm_adapter_url="http://127.0.0.1:1", retry_max_backoff_s=3)
    llm = LlmClient(config, sleep=sleep)
    try:
        with pytest.raises(stop):
            llm.infer([("a", "t")])
    finally:
        llm.close()

    assert sleeps == [1, 2, 3, 3, 3]


@pytest.mark.parametrize("status", [400, 500])
def test_otro_status_lanza_error(
    client: LlmClient, fake_llm: FakeLLM, sleeps: list[float], status: int
) -> None:
    fake_llm.respond_status(status)

    with pytest.raises(LlmAdapterError, match=str(status)):
        client.infer([("a", "texto")])

    assert fake_llm.call_count == 1  # no se reintenta
    assert sleeps == []


def test_un_200_sin_lista_items_lanza_error(
    client: LlmClient, fake_llm: FakeLLM, httpserver
) -> None:
    httpserver.clear()
    httpserver.expect_request("/v1/rating-inference", method="POST").respond_with_json(
        {"items": "no es una lista"}
    )

    with pytest.raises(LlmAdapterError):
        client.infer([("a", "texto")])


def test_un_200_que_no_es_json_lanza_error(client: LlmClient, httpserver) -> None:
    httpserver.clear()
    httpserver.expect_request("/v1/rating-inference", method="POST").respond_with_data("<html>")

    with pytest.raises(LlmAdapterError):
        client.infer([("a", "texto")])
