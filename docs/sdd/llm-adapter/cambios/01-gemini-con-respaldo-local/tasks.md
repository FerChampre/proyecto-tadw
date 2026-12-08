# Cambio 01 — Tareas

Partición de [plan.md](plan.md) en tareas verificables. Sigue la numeración de las tareas de la base ([../../tasks.md](../../tasks.md)), a partir de T11. Cada tarea dice qué cubre de [spec.md](spec.md), qué sección del plan sigue y **qué la da por terminada**.

**Cómo se trabajó.** A diferencia del método de la base, los tests de cada parte se escribieron junto con el código, no antes. Al final se corrió todo junto:

```sh
docker run --rm -v "$PWD":/src -w /src golang:1.24 sh -c 'gofmt -l . && go vet ./... && go test -race ./...'
```

Las pruebas contra Gemini se hicieron con pocas llamadas reales (cada una gasta un pedido de los 500 diarios), y el respaldo, con una key inválida.

## Resumen

| # | Tarea | Depende de | Estado |
|---|---|---|---|
| T11 | Diagnóstico de las justificaciones cortadas | — | ✅ |
| T12 | Prompt y límites compartidos | T11 | ✅ |
| T13 | Recorte de las justificaciones cortadas por el tope | T12 | ✅ |
| T14 | Proveedor Gemini | T12 | ✅ |
| T15 | Control de cuota | — | ✅ |
| T16 | Remoto primero y respaldo local en `inference.Service` | T13, T14, T15 | ✅ |
| T17 | Configuración, arranque y logs | T16 | ✅ |
| T18 | Compose y archivos de entorno | T17 | ✅ |
| T19 | Verificación con el sistema levantado | T18 | ✅ |
| T20 | Documentación base, contratos y mediciones pendientes | T19 | pendiente |

---

### T11 — Diagnóstico de las justificaciones cortadas
- **Qué:** medir en `audit_records` de una curación con el modelo local por qué las justificaciones quedaban cortadas, y descartar las otras causas posibles: el parseo en Go, `max_tokens` y los servicios que vienen después.
- **Spec:** §1.
- **Cierra con:** las causas medidas sobre las 2.129 justificaciones.
- **Resultado:**
  - 743 medían exactamente 80 caracteres, y 1.234 medían 73 o más sin `.`, `!` ni `?` al final: era el tope del esquema.
  - Unas 426 terminaban justo antes de una cita ("The reviewer describes the movie as a"): era la comilla sin escapar.
  - El parseo en Go, `max_tokens` y los servicios de después quedaron descartados.

### T12 — Prompt y límites compartidos
- **Qué:** `systemPrompt` nuevo (una oración, 18 palabras, menos de 120 caracteres, sin comillas), `MaxJustificationChars` 80 → 120, `maxTokensPerItem` 80 → 120, y extraer `numberedReviews`.
- **Spec:** §5.1, A16. **Plan:** §4.2.
- **Cierra con:** `TestPedidoAlModelo` con `"maxLength":120`, `TestPromptPideUnaOracionSinComillas`, y los tests de la base en verde.

### T13 — Recorte de las justificaciones cortadas por el tope
- **Qué:** `trimCappedJustification` en `validate`, antes del recorte a 300, contado en `truncated`.
- **Spec:** §5.2, A17. **Plan:** §4.6.
- **Cierra con:** los cinco `TestTopeDelEsquema_*` (J1–J6), y los de la base (I7, A4, 300 exactos) sin cambios.

### T14 — Proveedor Gemini
- **Qué:** `provider/gemini.go`:
  - el pedido a `generateContent`, con `systemInstruction`, `responseJsonSchema` y `maxOutputTokens`, sin `temperature`;
  - la lectura de `candidates[0]` sin las partes de pensamiento;
  - `QuotaError` y su lectura del 429;
  - la clasificación de errores.
- **Spec:** §3.2. **Plan:** §4.3.
- **Cierra con:** los 10 tests de `gemini_test.go` contra un servidor falso con `httptest`.

### T15 — Control de cuota
- **Qué:** `inference/remote.go`: `remoteGate`, con la cuota diaria y su reinicio a medianoche del Pacífico, la separación por RPM y su espera máxima, las pausas por tipo de error y los logs de entrada y salida. El reloj y el `sleep` son inyectables.
- **Spec:** §4, A13, A14. **Plan:** §4.4.
- **Cierra con:** los 7 tests de `remote_test.go` (U1–U8 y cada fila de la tabla de pausas), con un reloj falso.
- **Nota:** el primer intento de `TestGateSeparacionPorRPM` esperaba esperas de 0, 4 y 8 s, pero el reloj falso avanzaba al dormir, así que cada pedido encontraba la fila vacía. Se agregó al reloj un modo `hold`, donde dormir no avanza la hora, para simular pedidos concurrentes. Además se probó el caso secuencial: 4 s por pedido.

### T16 — Remoto primero y respaldo local en `inference.Service`
- **Qué:**
  - `EnableRemote`;
  - el `Infer` de antes pasa a llamarse `InferLocal`, sin cambios;
  - el `Infer` nuevo, con el flujo del plan §3;
  - `inferRemote`, con timeout propio y `recover`;
  - la mezcla de los ítems reintentados;
  - `Stats.RemoteCalls` y `Stats.LocalItems`.
- **Spec:** §3, A11, A12, A15. **Plan:** §3, §4.5.
- **Cierra con:** los 10 tests nuevos de `service_test.go` (G1–G11, más la cuota agotada a través del servicio), y los de la base en verde sin tocarlos.

### T17 — Configuración, arranque y logs
- **Qué:**
  - en `config`, las variables `LLM_REMOTE_*`, `RemoteEnabled()` y `validateURL(name, raw)`;
  - en `main`, `import _ "time/tzdata"`, crear Gemini y llamar a `EnableRemote` con el remoto activo, el log de arranque sin la key, y `warmUp` con `InferLocal`;
  - en `router`, `remote_calls` y `local_items`.
- **Spec:** §6, §7, A18. **Plan:** §4.1, §4.7.
- **Cierra con:** los 4 tests nuevos de `config_test.go`, `TestDefaults` con los defaults nuevos, y los tests de arranque (S1, S2) en verde.

### T18 — Compose y archivos de entorno
- **Qué:**
  - en `llm-adapter.environment`, las variables `LLM_REMOTE_*`, con la key tomada de `SANITIZER_GEMINI_API_KEY`;
  - la red `egress_net`, no interna y solo para el adaptador, con su comentario;
  - el comentario de `llm_net`;
  - `.env.example` y `.gitignore` con `.env`.
- **Spec:** §6, A18, A19. **Plan:** §4.8.
- **Cierra con:** `docker compose config -q` válido, y que el `.env` con la key real no se versiona (`git check-ignore .env`).

### T19 — Verificación con el sistema levantado
- **Qué:** los pasos 2 a 5 del plan §6: arranque, llamadas reales, respaldo con una key inválida y una curación completa.
- **Spec:** §9. **Plan:** §6.
- **Cierra con:** el arranque con `remote_enabled=true` y el calentamiento local; respuestas completas y sin comillas desde Gemini; el respaldo funcionando; la curación completa con código 0.
- **Resultado (2026-12-06 y 2026-12-07):**
  - **Tests:** todos en verde con `-race`; `cmd/bench` compila.
  - **Arranque:** `remote_enabled=true`, `remote_model=gemini-3.5-flash-lite`, sin la key, y "modelo cargado" en 536 ms (local).
  - **Llamadas reales:** 3 pedidos (3, 1 y 20 reseñas), todos con `remote_calls=1 local_items=0`. Las justificaciones son oraciones completas, sin comillas, de 51 a 86 caracteres. La inyección de prompt no funcionó.
  - **Respaldo:** con `SANITIZER_GEMINI_API_KEY=invalida`, 400 → pausa de 10 min (log `error`) → `200` desde ollama con `local_items=3`; los pedidos siguientes, con `remote_calls=0`. El modelo local siguió cortando las reseñas con comillas (spec §9).
  - **Curación completa** (`docker compose down -v` y `up -d --build`):
    - F5 imputó 2.129 reseñas en 7 min 42 s (la base tardaba 9,5 min);
    - 97 llamadas a Gemini, una con timeout, que pausó el remoto 60 s;
    - 220 ítems resueltos en local;
    - 0 inválidos y 52 recortados;
    - la curación terminó con código 0.

    Detalle en la spec §9.

### T20 — Documentación base, contratos y mediciones pendientes
- **Qué:**
  - Incorporar el cambio a `docs/sdd/llm-adapter/spec.md` (spec §8) y a `docs/sdd/llm-adapter/plan.md` (plan §9), y marcar esta carpeta como historial.
  - Proponerle al equipo el cambio de los contratos y de `DECISIONES_ARQUITECTURA.md` (spec §11). Este cambio contradice "solo modelo local" y "sin salida a internet".
  - Aclarar en `docker-compose.bench.yml` y en `BENCHMARK.md` que el benchmark se corre sin key.
  - Medir Q2 (coherencia de la nota) con Gemini.
  - Medir el camino solo local con el tope de 120 (R1, R2), porque se espera que sea más lento.
  - Repetir la consulta de `audit_records` de T11 sobre la curación de T19, para contar cuántas justificaciones quedaron cortadas.
- **Spec:** §10, §11, A20.
- **Cierra con:** la spec y el plan base describiendo el sistema tal como quedó, los contratos acordados con el equipo, y Q2 y R1 informados.

---

## Resuelto durante la implementación

Cosas que el plan de implementación no decía y se resolvieron al programar. Ya están reflejadas en la spec y el plan de este cambio.

| Tema | Cómo quedó | Dónde |
|---|---|---|
| Ítems inválidos del remoto cuando el local falla | **Corregido el 2026-12-08.** Primero se resolvió que quedaran con `invalid_output` y el resto del pedido saliera `200`, para no tirar el pedido entero por unos pocos ítems. Pero el sanitizer elimina las reseñas con `invalid_output` y solo reintenta los `503` (06 §3, regla 8): una caída momentánea de ollama borraba reseñas válidas. Ahora el pedido completo es `503` (o `500` por configuración) y el sanitizer lo reintenta. Si el local responde pero no los resuelve, siguen siendo `invalid_output`. | Spec G6, G12; plan §3, §4.5 |
| `panic` en el proveedor remoto | Se recupera y lleva al respaldo, como `safeCall` en el camino local. | Spec G11, plan §3 |
| Cancelación del cliente contra timeout remoto | Se distingue con el contexto del pedido: la cancelación no tiene respaldo ni pausa; el timeout, sí. | Spec G7, plan §3 |
| Status 408 de Gemini | No disponible, como un 5xx, y no configuración. | Spec §3.2 |
| 429 sin `retryDelay` | Se prueba con el header `Retry-After`; si tampoco está, la pausa es de 60 s. | Plan §4.3 |
| Respuesta `200` sin texto | Ilegible. | Plan §4.3 |
| Espera por RPM de más de 10 s | El pedido va al local **sin** reservar lugar en la cuota diaria. | Spec U6 |
| Cuota diaria agotada | Se loguea una sola vez por día, con la hora del reinicio. | Spec U1, §7 |
| La key en los errores | `redactKey` la tapa si apareciera en un error de red, como defensa: va en un header, así que no debería aparecer. | Plan §4.3 |
| `Stats.Calls` | Cuenta solo las llamadas locales; las remotas van en `RemoteCalls`. | Spec §7 |
