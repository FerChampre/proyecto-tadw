# `llm-adapter` — Tareas

Partición de [plan.md](plan.md) en tareas chicas y verificables, en el orden en que conviene hacerlas. Cada tarea dice qué cubre de [spec.md](spec.md), qué sección del plan sigue y **qué la da por terminada**.

## Cómo se trabaja una tarea

1. Leer las secciones de la spec y del plan que indica la tarea.
2. Escribir primero los tests de "Cierra con": tienen que fallar.
3. Implementar lo mínimo para que pasen.
4. Correr `go test -race ./...`, `go vet ./...` y `gofmt -l .` (sin Go instalado: con la imagen `golang:1.24`, ver plan §8).
5. Marcar la tarea con ✅ en la tabla.

Si al implementar aparece algo que la spec no resuelve, se frena: primero se actualiza la spec (y el contrato que corresponda) y después se sigue.

Los tests llevan el ID del caso de la spec en el nombre (`TestI15_...`, `TestS2_...`), así se puede ver qué casos están cubiertos.

## Resumen

| # | Tarea | Hito | Depende de | Estado |
|---|---|---|---|---|
| T01 | Esqueleto, configuración, logs y `/health` | H0 Esqueleto | — | ✅ |
| T02 | Imagen de `ollama` y verificación de la salida estructurada | H0 Esqueleto | — | ✅ |
| T03 | Validación del pedido | H1 Núcleo | T01 | ✅ |
| T04 | Validación de la salida y proveedor `fake` | H1 Núcleo | T01 | ✅ |
| T05 | Reparto del lote y límite global | H1 Núcleo | T03, T04 | ✅ |
| T06 | Proveedor `openai_compatible` | H1 Núcleo | T02, T04 | ✅ |
| T07 | Logs por pedido y arranque completo | H1 Núcleo | T05, T06 | ✅ |
| T08 | Imagen del adaptador y compose | H2 Integración | T02, T07 | ✅ |
| T09 | Benchmark y elección del modelo | H3 Medición | T08 | ✅ |
| T10 | Prueba de punta a punta con el sanitizer | H2 Integración | T08, T09 | ✅ |

T02 no depende de nada y es el riesgo principal del plan (§9): conviene hacerla en paralelo con T01.

---

## H0 — Esqueleto

### T01 — Esqueleto, configuración, logs y `/health`

- **Qué:**
  - `go.mod` (`dcic-flix26/llm-adapter`, Go 1.24, sin dependencias) y la estructura de plan §2.
  - `internal/config`: `LoadFromLookup` con las variables y validaciones de plan §4.1.
  - `internal/logging`: el mismo formato que `catalog-api`, con `service: "llm-adapter"`.
  - `internal/httpapi`: `GET /health`, `404` con el formato de 03 §4.1 y el *middleware* de `panic`.
  - `cmd/llm-adapter`: arranque, flag `-healthcheck` y apagado ordenado.
- **Spec:** §2, §3 (S2, S4), §8. **Plan:** §2, §4.1, §4.2, §4.6.
- **Cierra con:** tests de S2 (cada variable inválida nombrada en el error), S4 y el formato de los logs.

### T02 — Imagen de `ollama` y verificación de la salida estructurada

- **Qué:**
  - `ollama/Dockerfile` en la raíz del repo, con la versión de Ollama fija y el modelo descargado en el build (plan §4.7).
  - Una llamada real a `/v1/chat/completions` con `response_format: json_schema`, para confirmar que la versión fijada respeta el esquema y que `OLLAMA_CONTEXT_LENGTH` existe.
- **Spec:** §2. **Plan:** §4.7, §9.
- **Cierra con:** la imagen se construye, levanta sin red (`--network none`) y responde un JSON que cumple el esquema.

---

## H1 — Núcleo

### T03 — Validación del pedido

- **Qué:** decodificar el cuerpo con límite de tamaño, validar según la spec §4.1 y recortar los textos a 2.000 runas.
- **Spec:** §4.1. **Plan:** §4.2, §4.3.
- **Cierra con:** I12, I13 e I14.

### T04 — Validación de la salida y proveedor `fake`

- **Qué:**
  - La validación de cada ítem: nota como texto crudo de un dígito 1..5 y justificación con `TrimSpace` y recorte a 300 runas en el último espacio.
  - El proveedor `fake`: nota con `sha256(id)` y justificación fija.
- **Spec:** §4.2, §4.3, §5. **Plan:** §4.4, §4.5.
- **Cierra con:** I2–I7 sobre la validación, y que el `fake` da la misma nota que el LLM falso del sanitizer para los mismos `id`.

### T05 — Reparto del lote y límite global

- **Qué:** el paquete `inference`: partir el pedido, una goroutine por grupo, semáforo global, resultados en orden, cancelación ante el primer error de disponibilidad.
- **Spec:** §4.2, §4.3, §4.4, A9. **Plan:** §3.
- **Cierra con:** I1, I15, I16 e I17, con un proveedor programable de test y `-race`.

### T06 — Proveedor `openai_compatible`

- **Qué:** prompt numerado, `response_format` con el esquema, `max_tokens`, traducción `n` → `id` y la clasificación de errores de plan §4.3.
- **Spec:** §4.3, §4.4, §5. **Plan:** §4.3.
- **Cierra con:** I1, I4, I5, I8, I9, I10 e I11 contra un Ollama falso con `httptest`.

### T07 — Logs por pedido y arranque completo

- **Qué:** el log `info` por pedido, los `warn` y `error` de la spec §8, el log de arranque de S1 y el calentamiento del modelo (plan §3).
- **Spec:** §3 (S1, S3), §8. **Plan:** §3, §4.6.
- **Cierra con:** test de S1 y S3 (Ollama caído: `/health` responde `200` y la inferencia `503`), y que los logs nunca incluyen los textos.

---

## H2 — Integración

### T08 — Imagen del adaptador y compose

- **Qué:**
  - `Dockerfile` del adaptador (plan §7) y `.dockerignore`.
  - Los cambios del compose de plan §4.8: servicio `ollama`, anclas de slots y de modelo, `llm_net` interna, sin `egress_net` ni `LLM_API_KEY`.
  - `docker-compose.gpu.yml` opcional (plan §4.7).
- **Spec:** §2, A6, A7. **Plan:** §4.7, §4.8, §7.
- **Cierra con:** `docker compose config` válido; `ollama` y `llm-adapter` levantan, el adaptador queda `healthy` y responde una inferencia real desde `app_net`.

### T10 — Prueba de punta a punta con el sanitizer

- **Qué:** la T25 del sanitizer: un cold start completo con el modelo real y un warm start.
- **Spec:** S1–S4; sanitizer §3 (C1, C2). **Plan:** §6.
- **Cierra con:** lo que pide la T25 del sanitizer (código 0, marca, ningún `rating` fuera de 1..5, índices y validadores, último estado `curation_finished` o `indexed`), y el tiempo total de la imputación.
- **Resultado (2026-12-05):** cold start con código 0 y 0 violaciones de las postcondiciones del sanitizer; 2.129 reseñas imputadas en 9,5 min, ninguna inválida; warm start con código 0 en 2 s, sin publicar nada. Detalle en [BENCHMARK.md](BENCHMARK.md) §4.

---

## H3 — Medición

### T09 — Benchmark y elección del modelo

- **Qué:**
  - `cmd/bench` y `docker-compose.bench.yml` con los dos perfiles (plan §5).
  - La pasada corta de los candidatos, la corrida del elegido y la confirmación de los valores por defecto.
  - Si una corrida completa tarda demasiado, se mide una muestra y el total se extrapola en forma lineal, aclarándolo en los resultados.
  - `BENCHMARK.md` con las tablas y la decisión; el modelo elegido queda como default en el compose.
- **Spec:** §6 (R1–R4), §7 (Q1–Q3). **Plan:** §5.
- **Cierra con:** `BENCHMARK.md` con R1–R4 y Q1–Q3 informados, y cumplidos o con la desviación explicada.
