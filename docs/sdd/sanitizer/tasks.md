# `sanitizer` — Tareas

Partición de [plan.md](plan.md) en tareas chicas y verificables, en el orden en que conviene hacerlas. Cada tarea dice qué cubre de [spec.md](spec.md), qué sección del plan sigue y **qué test la da por terminada**.

## Cómo se trabaja una tarea

1. Leer las secciones de la spec y del plan que indica la tarea.
2. Escribir primero los tests de "Cierra con": tienen que fallar.
3. Implementar lo mínimo para que pasen.
4. Correr `uv run pytest` (más `-m integration` si la tarea lo usa) y `uv run ruff check . && uv run ruff format --check .`.
5. Marcar la tarea con ✅ en la tabla y hacer un commit por tarea.

Si al implementar aparece algo que la spec no resuelve, se frena: primero se actualiza la spec (y el contrato que corresponda, avisando al equipo si es compartido) y después se sigue.

Los casos de la spec se nombran por su ID (`F4.3`, `C2`…) y los tests llevan ese ID en el nombre, por ejemplo `test_F4_3_misma_fecha_gana_rating_valido`. Así se puede verificar qué casos están cubiertos.

## Resumen

| # | Tarea | Hito | Depende de | Estado |
|---|---|---|---|---|
| T01 | Esqueleto del proyecto | H0 Esqueleto | — | ✅ |
| T02 | Configuración y logs | H0 Esqueleto | T01 | ✅ |
| T03 | Imagen Docker y compose | H0 Esqueleto | T02 | ✅ |
| T04 | Modelo base y comparación con tipos | H1 Reglas | T01 | ✅ |
| T05 | Reglas de normalización de `movies` | H1 Reglas | T04 | ✅ |
| T06 | Reglas de `reviews`, comentarios basura y usuarios | H1 Reglas | T05 | ✅ |
| T07 | `record_id` y registro de auditoría | H2 Auditoría | T04 | ✅ |
| T08 | Serialización de `before` y `after` | H2 Auditoría | T07 | ✅ |
| T09 | Película canónica y fases F1–F3 | H3 Fases | T06, T08 | ✅ |
| T10 | F4: votos duplicados | H3 Fases | T09 | ✅ |
| T11 | F5: imputación (parte pura) | H3 Fases | T06, T08 | ✅ |
| T12 | F6: películas duplicadas | H3 Fases | T05, T09 | ✅ |
| T13 | F7: normalización de `movies` | H3 Fases | T05, T08 | ✅ |
| T14 | F8: normalización de `reviews` | H3 Fases | T06, T08 | ✅ |
| T15 | Soporte de tests de integración | H4 Infraestructura | T01 | ✅ |
| T16 | Reintentos y acceso a Mongo | H4 Infraestructura | T02, T15 | ✅ |
| T17 | Publicador de RabbitMQ | H4 Infraestructura | T08, T16 | ✅ |
| T18 | Cliente de `llm-adapter` | H4 Infraestructura | T16 | ✅ |
| T19 | Executor | H4 Infraestructura | T07, T16, T17 | ✅ |
| T20 | F9: índices y validador | H4 Infraestructura | T16 | ✅ |
| T21 | Mini-dataset y verificador de postcondiciones | H5 Ciclo de vida | T15 | ✅ |
| T22 | Ciclo de vida completo | H5 Ciclo de vida | T09–T14, T17–T21 | ✅ |
| T23 | Dependencias caídas | H5 Ciclo de vida | T22 | ✅ |
| T24 | Dataset completo y conteos esperados | H6 Validación | T23 | ✅ |
| T25 | Prueba en el compose | H6 Validación | T03, T24 + externos | ✅ |
| T26 | Sacar del alcance la curación interrumpida (A16) | H7 Cambios de spec | T24 | ✅ |
| T27 | Fechas futuras al momento de referencia (A15) | H7 Cambios de spec | T26 | ✅ |
| T28 | `LLM_BATCH_SIZE` sin tope fijo, compartida con `llm-adapter` | H7 Cambios de spec | T27 | ✅ |

**Se pueden repartir.** H1–H3 son código puro y no necesitan Docker. T15–T20 (infraestructura) pueden avanzar en paralelo con H1–H3, porque solo dependen del esqueleto. Todo confluye en T22.

---

## H0 — Esqueleto

### T01 — Esqueleto del proyecto

- **Qué:**
  - `pyproject.toml` con Python 3.13. Dependencias: `pymongo`, `pika` y `httpx`. De desarrollo: `pytest`, `pytest-httpserver`, `testcontainers` y `ruff`.
  - `uv.lock`.
  - La estructura de carpetas de plan §2, con los paquetes vacíos.
  - `__main__.py`, que por ahora solo termina con código 0.
  - Configuración de `ruff` y de `pytest`, con los marcadores `integration` y `dataset` excluidos por defecto.
- **Plan:** §1, §2, §8.
- **Cierra con:** `uv run pytest` pasa (un test de humo), `ruff` no marca nada y `uv run python -m sanitizer` termina con código 0.

### T02 — Configuración y logs

- **Qué:** `config.py` lee las variables de plan §5.10 y valida tipos y rangos (`LLM_BATCH_SIZE` entre 1 y 20). `logs.py` emite cada log como una línea JSON.
- **Spec:** §2, §7. **Plan:** §5.10, §5.11.
- **Cierra con** (unitarios):
  - Los valores por defecto coinciden con los del compose.
  - Un valor inválido da un error de configuración.
  - Cada línea de log es JSON con `ts`, `level`, `service: "sanitizer"`, `msg` y los campos extra.

### T03 — Imagen Docker y compose

- **Qué:**
  - `Dockerfile` y `.dockerignore` según plan §7. Reemplazan el Dockerfile provisorio.
  - Agregar `LLM_BATCH_SIZE: "20"` al `environment` de `sanitizer` en `docker-compose.yml`.
- **Plan:** §7.
- **Cierra con:**
  - `docker compose build sanitizer` funciona.
  - `docker compose run --rm --no-deps sanitizer` imprime logs JSON y termina con código 0.
  - La imagen no contiene `tests/`.

---

## H1 — Reglas (código puro)

### T04 — Modelo base y comparación con tipos

- **Qué:**
  - En `model.py`: `MISSING` y los enums `Category` (las 16 categorías de 01 §3.4.1) y `Action`.
  - En `rules/compare.py`: `same_value`.
- **Spec:** P3, A10. **Plan:** §3, §5.1.
- **Cierra con:** unitarios que muestran que:
  - `7` y `7.0` son distintos, y `True` y `1` también;
  - las listas se comparan elemento por elemento;
  - dos fechas con zona que son el mismo instante son iguales;
  - `MISSING` es distinto de `None`;
  - `Category` tiene exactamente las categorías de 01.

### T05 — Reglas de normalización de `movies`

- **Qué:** en `rules/normalize.py`, las funciones de 06 §2.1 a §2.6: `title`, `year` (con el año de referencia y `released`), `runtime`, `genres`, `imdb.rating` e `imdb.votes`. Reciben un valor o `MISSING`, y nunca tratan un `bool` como número.
- **Spec:** P6; RF-SAN-03, 04, 05, 13. **Plan:** §5.1.
- **Cierra con:** `test_normalization_shared.py` pasa el 100 % de las suites `title`, `year`, `runtime`, `genres`, `imdb_rating` e `imdb_votes` de `docs/contratos/normalization-test-cases.json`, con un test por caso.

### T06 — Reglas de `reviews`, comentarios basura y usuarios

- **Qué:**
  - En `rules/normalize.py`: `review_rating` (06 §2.8) y `review_date` (06 §2.9).
  - `rules/spam.py`: 06 §3, regla 4.
  - `rules/users.py`: 06 §3, regla 1.
- **Spec:** P6; RF-SAN-06, 07, 13; A3, A12. **Plan:** §5.8.
- **Cierra con:**
  - El archivo de casos compartidos completo pasa al 100 %.
  - Unitarios de `spam`: los 17 valores medidos, `"  OK "` y `"N/A"` son basura; un comentario normal no.
  - Unitarios de `users`: `usr_0001` y `usr_2000` son válidos; `usr_0000`, `""`, `usr_2001`, `usr_4000` y un valor que no es string, no.

---

## H2 — Auditoría (código puro)

### T07 — `record_id` y registro de auditoría

- **Qué:** `AuditRecord` y `Change` en `model.py`, y `record_id.py`.
- **Spec:** §6, P3. **Plan:** §3, §5.4.
- **Cierra con:**
  - Los dos vectores de plan §5.4 dan exactamente el ID esperado.
  - La misma entrada da siempre el mismo ID.
  - `field=None` y `field=""` dan el mismo ID.

### T08 — Serialización de `before` y `after`

- **Qué:** `serialization.py` según plan §5.5.
- **Spec:** P7, A10, A14. **Plan:** §5.5.
- **Cierra con** (unitarios):
  - `ObjectId` sale en hex.
  - Las fechas salen en ISO con `Z`, con milisegundos solo si no son cero.
  - `MISSING` sale como `null`.
  - `7.0` sale como `7.0`.
  - `NaN` sale como `"NaN"`.
  - Un documento completo sale con `_id` → `id` e incluye `user_email`.
  - Un tipo desconocido lanza una excepción.

---

## H3 — Fases (código puro)

Cada fase es una función `snapshot → list[Change]`. Los tests arman los documentos en memoria: no hace falta Mongo. En cada caso se verifica también la categoría, la acción, el `field`, el `before`, el `after` y el `record_id` del registro.

### T09 — Película canónica y fases F1–F3

- **Qué:** `phases/canonical.py`, `f1_invalid_users.py`, `f2_missing_title.py` y `f3_orphans.py`.
- **Spec:** F1, F2, F3; A1, A12, A13. **Plan:** §5.8.
- **Cierra con:**
  - Casos **F1.1–F1.4**, **F2.1–F2.4** (en F2.2 y F2.3, que F2 no produce cambios) y **F3.1–F3.3**.
  - La canónica de un grupo es la de menor `_id`.

### T10 — F4: votos duplicados

- **Qué:** `f4_duplicate_votes.py`.
- **Spec:** F4, A5. **Plan:** §5.8.
- **Cierra con:** casos **F4.1–F4.7**, más un grupo que solo existe al agrupar por película canónica.

### T11 — F5: imputación (parte pura)

- **Qué:** `f5_imputation.select` y `f5_imputation.to_changes`, con la validación de respuestas de plan §5.6.
- **Spec:** F5, A4, A7, A2. **Plan:** §5.6, §5.8.
- **Cierra con:**
  - Casos **F5.1–F5.6** y **F5.9**. F5.7 se cubre en T18 y T23.
  - Un `id` que no se pidió se ignora.
  - Cada reseña eliminada por salida inválida del LLM loguea un `warn` con su `review_id`, `category` y `reason`; las que se eliminan por no tener texto útil (F5.6), no.
  - Una imputación hace un `$set` de `rating` y `rating_source` con un solo registro.

### T12 — F6: películas duplicadas

- **Qué:** `f6_duplicate_movies.py`.
- **Spec:** F6, A1, A2. **Plan:** §5.8.
- **Cierra con:**
  - Casos **F6.1–F6.6**.
  - Por grupo, la lista sale en orden: campos completados, reasignaciones, eliminaciones.

### T13 — F7: normalización de `movies`

- **Qué:** `f7_movies.py`.
- **Spec:** F7, A9, A10. **Plan:** §5.8.
- **Cierra con:** casos **F7.1–F7.10**.

### T14 — F8: normalización de `reviews`

- **Qué:** `f8_reviews.py`.
- **Spec:** F8, A3, A6, A9. **Plan:** §5.8.
- **Cierra con:** casos **F8.1–F8.7**.

---

## H4 — Infraestructura

### T15 — Soporte de tests de integración

- **Qué:**
  - Fixtures de `pytest` con Testcontainers: `mongo:8.0`, y `rabbitmq:4` con `rabbitmq/rabbitmq.conf` y `rabbitmq/definitions.json` montados igual que en el compose.
  - `support/rabbit_reader.py`: consume `auditor.curation-changes` y lee `system.state` desde `first`.
  - `support/fake_llm.py`: un `llm-adapter` falso sobre `pytest-httpserver`, con respuestas programables por reseña.
- **Plan:** §6.2.
- **Cierra con** un test de humo `integration` que verifica:
  - lo que se publica en el exchange `curation` llega a `auditor.curation-changes`;
  - lo que se publica en `system.state` se lee desde `first`;
  - el falso responde lo que se le programó.

### T16 — Reintentos y acceso a Mongo

- **Qué:** `retry.py` e `infra/mongo.py`: conexión con `tz_aware=True`, snapshot de colecciones, `bulk_write`, y leer y guardar la marca.
- **Spec:** C5. **Plan:** §5.1, §5.7.
- **Cierra con:**
  - Unitarios de `retry` con la espera inyectada: 1, 2, 4… hasta el tope; reintenta las excepciones transitorias y deja pasar las otras; con `fixed_wait_s`, la espera fija no crece, no tiene tope y no hace avanzar el backoff.
  - Integración:
    - el snapshot devuelve las fechas con zona y distingue un campo ausente de uno `null`;
    - `bulk_write` aplica un `$set` sobre `"imdb.rating"` y las eliminaciones;
    - la marca se guarda y se lee.

### T17 — Publicador de RabbitMQ

- **Qué:** `infra/publisher.py`.
- **Spec:** §6, C5. **Plan:** §5.3.
- **Cierra con** (integración):
  - Los mensajes de estado y de registro llegan con los campos comunes y el formato de 04 §5.1 y §5.3.
  - Un mensaje sin cola de destino da error.
  - Si se cierra la conexión desde el broker, el siguiente envío reconecta y el mensaje llega.

### T18 — Cliente de `llm-adapter`

- **Qué:** `infra/llm_client.py`.
- **Spec:** F5 (llamadas), C6. **Plan:** §5.6.
- **Cierra con** (contra el falso):
  - una respuesta válida se devuelve tal cual;
  - **F5.7**: 503 las primeras N veces y después 200: reenvía el mismo lote cada 5 s (`LLM_ADAPTER_RETRY_S`, spec A17), con un `warn` por reintento, y devuelve la respuesta;
  - un timeout y un error de red se reintentan con backoff exponencial con tope;
  - un `400` lanza una excepción.

### T19 — Executor

- **Qué:** `executor.py`: arma tramos consecutivos de la misma colección, publica con confirmación y después escribe con `bulk_write`.
- **Spec:** P2. **Plan:** §5.2.
- **Cierra con:**
  - Unitarios con publicador y Mongo falsos:
    - en cada tramo se publica todo antes de escribir;
    - los tramos respetan el orden de la lista;
    - un tramo no supera 500 cambios.
  - Integración: los registros llegan a la cola y los cambios a Mongo.

### T20 — F9: índices y validador

- **Qué:** `schemas/movies.json` y `schemas/reviews.json` (copia de 06 §3.1); en `infra/mongo.py`, crear los índices y aplicar el validador con `collMod`.
- **Spec:** F9, A8. **Plan:** §5.9.
- **Cierra con:**
  - Un unitario que compara los esquemas con los bloques JSON de 06 §3.1.
  - Integración: casos **F9.1–F9.4**.

---

## H5 — Ciclo de vida

### T21 — Mini-dataset y verificador de postcondiciones

- **Qué:**
  - `tests/fixtures/mini/`: `movies.json` y `reviews.json` en Extended JSON, con al menos un documento por cada caso de F1–F8.
  - El resultado esperado: el estado final de las colecciones y la lista de registros como `(category, action, collection, document_id, field)`.
  - `support/postconditions.py`: las postcondiciones 1–17 de spec §8 como consultas a Mongo, **sin importar código del sanitizer**.
- **Spec:** §5, §8. **Plan:** §6.2, §6.3.
- **Cierra con:** cargado el mini-dataset crudo en Mongo, el verificador marca al menos una violación por cada postcondición que el dataset crudo rompe. Es la prueba de que el verificador detecta lo que tiene que detectar.

### T22 — Ciclo de vida completo

- **Qué:** `lifecycle.py` y `__main__.py`, según plan §4.
- **Spec:** §3 (C1, C2, C7), §5, §6, §7. **Plan:** §4.
- **Cierra con** (integración):
  - **C1:** con la marca, no publica nada ni cambia nada.
  - **C2** sobre el mini-dataset:
    - el estado final y los registros coinciden con el esperado;
    - pasan las postcondiciones 1–17;
    - cada documento eliminado tiene un único registro (P4);
    - `system.state` muestra `curation_started` y después `curation_finished`, y la marca existe.
  - **C7:** una configuración inválida y un `400` del adaptador terminan con código 1.
  - Hay un log por fase con los conteos.

### T23 — Dependencias caídas

- **Qué:** tests de robustez. No debería requerir código nuevo; si aparecen bugs, se corrigen acá. Los casos de corte y reanudación (C3, C4, F6.7) se eliminaron en T26.
- **Spec:** C5, C6. **Plan:** §6.2.
- **Cierra con** (integración):
  - **C5:** se pausan los contenedores de RabbitMQ y de Mongo en medio de una fase, y la curación termina igual.
  - **C6:** con 503 las primeras N veces, termina sin eliminar reseñas de más.

---

## H6 — Validación final

### T24 — Dataset completo y conteos esperados

- **Qué:**
  - `tests/dataset/`: Mongo se inicializa con el dataset y el `mongo-init.sh` de la cátedra, igual que en el compose.
  - El falso del LLM es determinista y responde `invalid_output` para una fracción fija de reseñas.
  - Se corren las postcondiciones 1–17.
  - Se genera `expected_counts.json`, se revisa contra spec §10 y se versiona.
  - Se reemplazan los números aproximados del anexo de la spec por los exactos.
- **Spec:** §8 (postcondición 18), §10. **Plan:** §6.3.
- **Cierra con:** `uv run pytest -m dataset` pasa, y el anexo de la spec coincide con `expected_counts.json`.

### T25 — Prueba en el compose

- **Qué:** probar el sanitizer con el sistema real.
  - `docker compose down -v && docker compose up --build`: cold start completo.
  - Un segundo `docker compose up`: warm start.
- **Spec:** §3 (C1, C2), RF-SAN-01, RF-SAN-12.
- **Cierra con:**
  - En el cold start, el sanitizer termina con código 0.
  - En el warm start, termina en segundos, también con código 0, y sin publicar nada.
  - Con `docker compose exec mongo mongosh` se ve la marca, ningún `rating` fuera de 1..5 ni nulo, y los índices y validadores aplicados.
  - En `system.state`, el último estado es `curation_finished` (o `indexed`, si el recomendador ya existe).
- **Depende de otros equipos:**
  - `llm-adapter` tiene que responder `POST /v1/rating-inference`, al menos con `LLM_PROVIDER=fake`. Ya está implementado, con el modelo local por defecto.
  - Para ver los registros en `/audit` hace falta además el `auditor`. Sin él, los mensajes quedan esperando en `auditor.curation-changes`, que no afecta al sanitizer.
- **Resultado (2026-12-05), con el modelo real (`qwen2.5:0.5b`) y en un proyecto de compose aparte (`-p dcic-e2e`, para no tocar los volúmenes de desarrollo):**
  - Cold start: código 0 en 10,1 min, de los que 9,5 son la imputación de 2.129 reseñas; ninguna volvió `invalid_output`.
  - Las postcondiciones de `tests/support/postconditions.py` (1–17 y 19), corridas contra ese Mongo: 0 violaciones. 14.246 registros de auditoría; `system.state` con `curation_started` y `curation_finished`.
  - Warm start: código 0 en 2 s, sin publicar nada en `auditor.curation-changes` ni en `system.state`.
  - Detalle en `docs/sdd/llm-adapter/BENCHMARK.md` §4.

---

## H7 — Cambios de spec

Cambios de comportamiento decididos después de terminar H0–H6. Siguen el mismo flujo: primero la spec y los contratos, después los tests y al final el código.

### T26 — Sacar del alcance la curación interrumpida (A16)

- **Qué:**
  - Quitar la inyección de fallas (`Fault`) del executor y del ciclo de vida.
  - Borrar los tests de lo que ya no está en la spec: C3, C4, F6.7, F5.8, F9.5 y el corte entre publicar y aplicar del executor.
- **Spec:** A16 (§3, §4, §9). **Plan:** §4, §5.2, §6.2.
- **Cierra con:**
  - No queda código de inyección de fallas.
  - Las tres suites pasan.

### T27 — Fechas futuras al momento de referencia (A15)

- **Qué:**
  - `rules/dates.py` con `clamp_future(fecha, ahora)`.
  - El momento de referencia se fija una vez al arrancar la curación y se pasa a todas las fases, en lugar del año de referencia. F7 usa su año; F4 y F8 lo usan para ajustar las fechas futuras.
  - La postcondición 19 en el verificador.
  - El resultado esperado del mini-dataset actualizado.
  - Los conteos del dataset regenerados.
- **Spec:** A15, §3, F4.8, F8.5, F8.8, F8.9, postcondiciones 18 y 19, §10. **Plan:** §4, §5.8.
- **Cierra con:**
  - Unitarios de `clamp_future` y casos **F4.8**, **F8.5**, **F8.8** y **F8.9**.
  - C2 sobre el mini-dataset pasa con el esperado actualizado y la postcondición 19.
  - El dataset completo pasa. En el diff de `expected_counts.json` solo cambia `invalid_date`, y el anexo §10 de la spec coincide con el archivo.

### T28 — `LLM_BATCH_SIZE` sin tope fijo, compartida con `llm-adapter`

- **Qué:** el tamaño del lote deja de estar limitado a 20 en la configuración del sanitizer. Se define una sola vez en el compose (ancla `x-llm-batch`) y la usan el sanitizer (tamaño de sus lotes) y `llm-adapter` (máximo que acepta por pedido).
- **Spec:** §2, §5.5; decisión A8 de [llm-adapter/spec.md](../llm-adapter/spec.md); 05 §5. **Plan:** §5.10.
- **Cierra con:** `test_config.py` acepta 1, 20 y 200 y rechaza 0, decimales y texto; el compose pasa la misma variable a los dos servicios.
