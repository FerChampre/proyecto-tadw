"""El paquete se instala y el proceso arranca (T01); configuración inválida → C7 (T22).

El arranque real (con Mongo y RabbitMQ) se prueba en `tests/integration/test_lifecycle.py`.
"""

import json
import os
import subprocess
import sys


def test_el_paquete_se_importa() -> None:
    import sanitizer  # noqa: F401


def test_C7_configuracion_invalida_termina_con_codigo_1() -> None:
    env = os.environ | {"LLM_BATCH_SIZE": "99"}
    result = subprocess.run(
        [sys.executable, "-m", "sanitizer"], capture_output=True, text=True, timeout=30, env=env
    )
    assert result.returncode == 1, result.stderr
    (line,) = result.stdout.strip().splitlines()
    log = json.loads(line)
    assert log["level"] == "error" and log["service"] == "sanitizer"
    assert "LLM_BATCH_SIZE" in log["msg"]


def test_C7_uri_de_mongo_sin_base_termina_con_codigo_1() -> None:
    env = os.environ | {"MONGO_URI": "mongodb://mongo:27017"}
    result = subprocess.run(
        [sys.executable, "-m", "sanitizer"], capture_output=True, text=True, timeout=30, env=env
    )
    assert result.returncode == 1
    assert "MONGO_URI" in json.loads(result.stdout.strip().splitlines()[-1])["msg"]
