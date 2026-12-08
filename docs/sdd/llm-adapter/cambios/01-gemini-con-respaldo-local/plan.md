# Cambio 01 — Plan técnico

**Estado:** implementado (commit `944d24c`).

Cómo se implementa [spec.md](spec.md). Las decisiones de comportamiento están en la spec (§12); acá van las técnicas. Todo lo que este plan no menciona sigue como en el [plan de la base](../../plan.md). Si algo contradice la spec, vale la spec y se corrige el plan.

## 1. Dependencias

**No se agrega ninguna.** Se sigue usando solo la biblioteca estándar, como pide el plan base (§1):
- `net/http` y `encoding/json` alcanzan para la API REST de Gemini. No se usa el SDK de Google.
- `time/tzdata` (de la biblioteca estándar) embebe las zonas horarias en el binario, porque la imagen `alpine:3.21` no las trae y la cuota diaria usa `America/Los_Angeles`. Suma unos 450 KB.

## 2. Estructura nueva o modificada

```text
llm-adapter/
├── cmd/llm-adapter/main.go         # importa time/tzdata; arma Gemini y EnableRemote; log de arranque; warmUp → InferLocal
└── internal/
    ├── config/config.go            # variables LLM_REMOTE_*, RemoteEnabled(), validateURL(name, raw)
    ├── httpapi/router.go           # remote_calls y local_items en el log de cada pedido
    ├── inference/
    │   ├── remote.go               # NUEVO: remoteGate (cuota diaria, RPM, pausas)
    │   ├── service.go              # EnableRemote, Infer (remoto primero), InferLocal (el Infer de antes), Stats
    │   └── validate.go             # trimCappedJustification
    └── provider/
        ├── gemini.go               # NUEVO: proveedor Gemini y QuotaError
        └── openai.go               # systemPrompt nuevo, MaxJustificationChars 120, maxTokensPerItem 120, numberedReviews

docker-compose.yml                  # LLM_REMOTE_* en llm-adapter, red egress_net
.env.example                        # NUEVO: SANITIZER_GEMINI_API_KEY= (vacía)
.gitignore                          # NUEVO: .env
```

Las dependencias entre paquetes no cambian: `inference` usa `provider`, y `main` arma todo. `inference` conoce el tipo `provider.QuotaError` para decidir la pausa, pero no sabe que el remoto es Gemini: recibe un `provider.Provider` cualquiera.

## 3. Flujo de un pedido

```text
POST /v1/rating-inference
  httpapi:   decodifica y valida el pedido (sin cambios)
  inference.Infer:
    si no hay remoto                         → InferLocal (el flujo del plan base §3)
    gate.acquire(ctx)
      error del contexto                     → se devuelve
      false (pausa, cuota diaria, espera>10s)→ inferLocalOnly(todo el pedido)
    inferRemote: una llamada con todo el pedido, timeout LLM_REMOTE_TIMEOUT_S,
                 sin semáforo, con recover; validate de cada salida
    si falla:
      el ctx del pedido se canceló           → se devuelve, sin respaldo ni pausa
      si no                                  → warn, gate.failure(err), inferLocalOnly(todo el pedido)
    si sale bien:
      ítems inválidos                        → InferLocal(solo esos), se mezclan en su posición
      ese InferLocal falla:
        el ctx del pedido se canceló         → se devuelve
        si no                                → se devuelve su error, sin resultados (503 | 500)
  httpapi:   200 | 503 | 500, igual que la base
```

- **`InferLocal` es el `Infer` de antes, sin cambios:** reparto en grupos de `LLM_ITEMS_PER_CALL`, semáforo global y cancelación ante el primer error. `inferLocalOnly` lo llama y anota `LocalItems = len(items)`.
- **El remoto no usa el semáforo:** el semáforo representa los slots de ollama, y una llamada a Gemini no ocupa ninguno.
- **El timeout remoto se distingue de la cancelación del cliente** mirando el contexto del pedido (`ctx.Err()`), no el de la llamada: si se venció solo el de la llamada, es una falla del remoto y hay respaldo.
- **`panic` en el proveedor remoto:** `inferRemote` lo recupera con `recover` y lo convierte en un error, que lleva al respaldo (G11). Es el mismo motivo que `safeCall` del plan base §3.

## 4. Decisiones técnicas

### 4.1 Configuración (`config`)

| Variable | Default | Validación |
|---|---|---|
| `LLM_REMOTE_API_KEY` | `""` | Se lee con `lookup` y `TrimSpace`. **No** pasa por `stringValue`: vacía no es error, significa "apagado". |
| `LLM_REMOTE_MODEL` | `gemini-3.5-flash-lite` | `stringValue`: definida pero vacía es error. |
| `LLM_REMOTE_BASE_URL` | `https://generativelanguage.googleapis.com/v1beta` | `stringValue`. Además, URL `http(s)` con host, solo si `RemoteEnabled()`. |
| `LLM_REMOTE_TIMEOUT_S` | `20` | `positiveInt`. |
| `LLM_REMOTE_DAILY_LIMIT` | `500` | `positiveInt`. |
| `LLM_REMOTE_RPM` | `15` | `positiveInt`. |

- `Config` suma `RemoteAPIKey`, `RemoteModel`, `RemoteBaseURL`, `RemoteTimeout`, `RemoteDailyLimit` y `RemoteRPM`. Todos los campos siguen siendo comparables, así que el test de valores por defecto sigue comparando la `Config` entera.
- `RemoteEnabled()` es `Provider == openai_compatible && RemoteAPIKey != ""`. Es el único lugar que decide si el remoto se usa.
- `validateBaseURL` pasa a ser `validateURL(name, raw)`, para nombrar la variable correcta en el error (S2).

### 4.2 Prompt y límites compartidos (`provider/openai.go`)

- **`systemPrompt`**, compartido por los dos proveedores:
  > You rate movie reviews. For each numbered review, return under its number a rating from 1 (very negative) to 5 (very positive) and a short justification in Spanish explaining the rating. The justification must be a single complete sentence ending in a period, at most 18 words and under 120 characters. Never use double quotes and never quote the review: paraphrase it.
- **`MaxJustificationChars`: 80 → 120.** Es el `maxLength` del esquema y el umbral del recorte de la §4.6.
- **`maxTokensPerItem`: 80 → 120**, así `max_tokens` para ollama queda en `120 × reseñas + 40`.
- **`numberedReviews(items)`** se extrae de `request`: arma `1. <texto>\n2. <texto>\n…` con los saltos de línea pasados a espacios. Lo usan los dos proveedores.
- **`Schema(k)`, `parseResults` y `stripFences` se reutilizan tal cual.** Gemini acepta `type`, `properties`, `required`, `additionalProperties` y `enum` sobre enteros, e ignora `minLength` y `maxLength` sin dar error.

### 4.3 Proveedor Gemini (`provider/gemini.go`)

- **Pedido:** `POST {LLM_REMOTE_BASE_URL}/models/{model}:generateContent`. El nombre del modelo va escapado con `url.PathEscape`. La key va en el header `x-goog-api-key`, nunca en la URL.
- **Cuerpo:**

  ```json
  {
    "systemInstruction": {"parts": [{"text": "<systemPrompt>"}]},
    "contents": [{"role": "user", "parts": [{"text": "<numberedReviews>"}]}],
    "generationConfig": {
      "responseMimeType": "application/json",
      "responseJsonSchema": <Schema(k)>,
      "maxOutputTokens": <256 × k + 512>
    }
  }
  ```

  - **Sin `temperature`:** en Gemini 3.x está deprecada y se ignora.
  - **Sin `thinkingConfig`:** el pensamiento por defecto de 3.5 Flash-Lite ya es mínimo.
  - **`maxOutputTokens` es holgado** porque, si el modelo piensa, esos tokens cuentan contra el límite, y una respuesta cortada es ilegible.
- **Cliente HTTP:** un `http.Client` sin `Timeout`. Cada llamada trae su contexto con `LLM_REMOTE_TIMEOUT_S`, como en el proveedor de ollama.
- **Lectura de la respuesta** (`geminiText`):
  1. si el cuerpo no es JSON → ilegible;
  2. si hay `promptFeedback.blockReason` → ilegible;
  3. si no hay candidatos → ilegible;
  4. si `candidates[0].finishReason` no es vacío ni `STOP` → ilegible;
  5. se concatenan los `text` de `candidates[0].content.parts` que no tienen `thought: true`; si el resultado queda vacío → ilegible;
  6. el texto pasa por `parseResults`, igual que el de ollama.
- **`QuotaError`:** `{Daily bool, RetryAfter time.Duration, Detail string}`, con `Unwrap() error` que devuelve `ErrUnavailable`. Para quien no lo mira, es un "no disponible"; `inference` lo distingue con `errors.As`.
- **`quotaError(resp, body)`** arma el `QuotaError` a partir de `error.details` del cuerpo del 429:
  - si alguna violación de `QuotaFailure` tiene un `quotaId` que contiene `PerDay`, es la cuota diaria;
  - la espera sale de `RetryInfo.retryDelay` (`"34s"`, `"12.5s"`), leída con `time.ParseDuration`;
  - si no hay `retryDelay`, se prueba con el header `Retry-After` en segundos;
  - si el cuerpo no se puede leer, queda un `QuotaError` por minuto sin espera, que se pausa 60 s.
- **Clasificación de errores:**

  | Situación | Error |
  |---|---|
  | Error de red o timeout | `transportError` (el mismo de `openai.go`): `ErrUnavailable`, o el error del contexto si el pedido se canceló desde afuera |
  | 429 | `*QuotaError` |
  | 5xx o 408 | `ErrUnavailable` |
  | Otro status distinto de 200 | `ErrConfig` |
  | 200 que no se puede leer | `ErrUnreadable` |

- **La key nunca aparece en un error:** va en un header, así que `net/http` no la incluye en los errores de red. Por las dudas, `redactKey` la reemplaza por `[redacted]` si apareciera. Los errores 4xx incluyen un extracto del cuerpo (`excerpt`, 200 caracteres), que trae el mensaje de Google ("API key not valid") pero no la key.

### 4.4 Control de cuota (`inference/remote.go`)

`remoteGate` es un tipo con un `sync.Mutex`:

| Campo | Para qué |
|---|---|
| `dailyLimit`, `minInterval` (`time.Minute / rpm`), `maxWait` (10 s) | Configuración. |
| `now`, `sleep`, `loc` | Inyectables: los tests usan un reloj falso y nunca duermen de verdad. |
| `day`, `used`, `limitLogged` | Día de cuota en curso (medianoche del Pacífico), intentos del día y si ya se logueó el límite. |
| `nextSlot` | Primer instante en que puede arrancar la próxima llamada. |
| `pausedUntil`, `pauseReason`, `paused` | La pausa en curso, y si falta loguear la salida. |

- **`acquire(ctx) (bool, error)`:**
  1. con el mutex tomado: `rollDay`, y si la pausa terminó y estaba marcada, loguea la salida;
  2. si hay pausa → `false`;
  3. si `used >= dailyLimit` → `false` (y loguea una vez por día);
  4. calcula `start = max(now, nextSlot)` y la espera; si pasa de `maxWait` → `false`, **sin** reservar;
  5. reserva: `used++` y `nextSlot = start + minInterval`;
  6. sin el mutex: duerme la espera respetando el contexto. Si el contexto se cancela, devuelve el error; el lugar reservado no se devuelve.
- **`failure(err)`** decide la pausa con `errors.As(err, &QuotaError)` y `errors.Is`, en el orden de la spec §3.2. Solo extiende una pausa si la nueva termina más tarde, y solo loguea si no había una pausa en curso. El nivel del log es `error` para `ErrConfig` y `warn` para el resto.
- **`rollDay`** compara la medianoche del Pacífico de `now` con la guardada; si cambió, pone `used` en 0 y `limitLogged` en `false`. **`nextReset`** es `time.Date(año, mes, día+1, 0, 0, 0, 0, loc)`, que respeta los cambios de horario de verano.
- **Si `time.LoadLocation` falla** (no debería, por `time/tzdata`), se loguea un `error` y se usa UTC.

### 4.5 `inference.Service`

- **`EnableRemote(p, timeout, dailyLimit, rpm)`** guarda el proveedor y el timeout y crea el `remoteGate`. Los constructores `New` y `NewWithSemaphore` no cambian, así que `cmd/bench` y los tests de la base compilan igual.
- **`Stats`** suma `RemoteCalls` y `LocalItems`. `Calls` pasa a contar solo las llamadas al modelo local.
- **Mezcla de los ítems reintentados:** se guardan los índices de los ítems inválidos del remoto, se arma la lista de esos ítems, se llama a `InferLocal` y se escribe cada resultado en su índice. En `Stats` se suman `Calls`, `Truncated` y `Unreadable` del local, y `Invalid` queda en `remoto − reintentados + inválidos del local`.
- **Si ese `InferLocal` devuelve un error, `Infer` lo devuelve tal cual, sin resultados** (spec G6): `ErrUnavailable` es `503` y `ErrConfig`, `500`. Las notas del remoto se descartan; `Stats` igual lleva `RemoteCalls`, `LocalItems` y las llamadas locales, para el log del pedido. Un `ErrUnreadable` del local no llega acá: `InferLocal` lo convierte en `invalid_output` para los ítems de esa llamada (spec G12).

### 4.6 Recorte de la justificación (`inference/validate.go`)

`validate` aplica `trimCappedJustification` **antes** de `truncateJustification` (el recorte a 300 de la base). Un ítem cuenta como recortado si cualquiera de los dos recortó.

`trimCappedJustification`, sobre runas:
1. si mide menos de `provider.MaxJustificationChars` o termina en `.`, `!` o `?` → sin cambios;
2. busca de atrás hacia adelante un `.`, `!` o `?` en la segunda mitad; si lo encuentra, corta justo después;
3. si no, busca el último espacio, corta ahí, saca `,`, `;`, `:` y espacios del final, y agrega `…`;
4. si no hay espacios (o lo que queda está vacío) → sin cambios.

Usar `provider.MaxJustificationChars` como umbral ata el recorte al tope real del esquema: si se cambia el tope, el recorte lo sigue.

### 4.7 Logs y arranque (`router.go`, `main.go`)

- `router.go` agrega `remote_calls` y `local_items` a los atributos de cada pedido. La respuesta HTTP no cambia.
- `main.go`:
  - con `cfg.RemoteEnabled()`, crea `provider.NewGemini(base, model, key)` y llama a `service.EnableRemote(...)`;
  - loguea `remote_enabled`, `remote_model`, `remote_timeout_s`, `daily_limit` y `rpm`; nunca la key;
  - `warmUp` llama a `InferLocal`, para no gastar cuota.

### 4.8 Compose y archivos de entorno

- **`llm-adapter.environment`:**
  - `LLM_REMOTE_API_KEY: ${SANITIZER_GEMINI_API_KEY:-}`: sin la variable en el `.env`, queda vacía y el remoto se apaga;
  - `LLM_REMOTE_MODEL: ${LLM_REMOTE_MODEL:-gemini-3.5-flash-lite}`, que se puede pisar desde el shell;
  - `LLM_REMOTE_DAILY_LIMIT: "500"` y `LLM_REMOTE_RPM: "15"`;
  - un comentario explica el remoto, la cuota y que `/v1/translate` y el calentamiento no lo usan.
- **`llm-adapter.networks`:** `[app_net, llm_net, egress_net]`, con un comentario que dice por qué.
- **`networks`:** se agrega `egress_net: {}` (no interna), comentada. El comentario de `llm_net` pasa de "Nadie necesita salida a internet" a "Ollama no necesita salida a internet".
- **`.env.example`** con `SANITIZER_GEMINI_API_KEY=` vacía, y **`.gitignore`** con `.env`, para que la key real no se versione.

## 5. Tests

Todos con `testing` y `httptest`, sin dependencias. Los nombres no llevan el ID del caso, a diferencia de la base; la relación con los casos está en la §8.

| Archivo | Tests | Qué cubre |
|---|---|---|
| `provider/gemini_test.go` (nuevo, 10) | `TestGeminiFormaDelPedido` | URL con el modelo, header de la key, esquema, sin `temperature` ni `thinkingConfig`, `maxOutputTokens`, instrucciones y lista numerada. |
| | `TestGeminiSaltaLasPartesDePensamiento` | Partes con `thought: true` ignoradas; texto partido en varias partes. |
| | `TestGeminiRespuestasIlegibles` | `MAX_TOKENS`, `SAFETY`, `MALFORMED_RESPONSE`, `blockReason`, sin candidatos, texto que no es JSON, cuerpo inválido. |
| | `TestGemini429Diario`, `TestGemini429PorMinuto`, `TestGemini429SinDetalles` | `Daily`, `RetryAfter` (`34s`, `12.5s`) y que un `QuotaError` es `ErrUnavailable`. |
| | `TestGeminiErroresHTTP` | 500, 503 y 408 → no disponible; 400, 403 y 404 → configuración. |
| | `TestGeminiTimeoutYCancelacion`, `TestGeminiConexionRechazadaEsUnavailable` | Timeout → no disponible; cancelación → error del contexto; conexión rechazada sin la key en el error. |
| | `TestPromptPideUnaOracionSinComillas` | El prompt pide 18 palabras, 120 caracteres, punto final y nada de comillas. |
| `inference/remote_test.go` (nuevo, 7) | `TestGateLimiteDiarioYReinicioAMedianocheDelPacifico`, `TestGateElDiaNoSeReiniciaEnUTC` | U1–U3, y el log del límite una sola vez. |
| | `TestGateSeparacionPorRPM`, `TestGateEsperaRespetaElContexto` | U6, U7. El reloj falso tiene un modo `hold` (dormir no avanza la hora) para simular pedidos concurrentes. |
| | `TestGatePausas`, `TestGatePausaPorConfigLogueaComoError`, `TestGatePausaDiariaDuraHastaLaMedianocheYReiniciaElContador` | Cada fila de la tabla de pausas, U4, U5, U8 y el nivel `error` por configuración. |
| `inference/service_test.go` (+12) | `TestRemotoOK_UnaSolaLlamadaYNingunaLocal` | G1. |
| | `TestRemotoConError_RespaldoLocalDivididoYPausa` | G2–G4 y la cuota por minuto: 4 llamadas locales para 20 ítems, y el pedido siguiente sin llamar al remoto. |
| | `TestRemotoConItemsInvalidos_SoloEsosVanAlLocal`, `…_SinModeloLocalFallaElPedido`, `…_SiElLocalTampocoLosResuelveSonInvalidOutput`, `…_ClienteQueCortaDuranteElRespaldo` | G5; G6 (ollama caído, timeout local y configuración); G12 (respuesta ilegible y nota fuera de rango); cancelación durante el respaldo. |
| | `TestRemotoConCuotaAgotada_VaDirectoAlLocal` | U1 a través del servicio. |
| | `TestRemotoConClienteQueCorta_SinRespaldo`, `TestRemotoConTimeoutPropioHaceRespaldo`, `TestRemotoConPanic_HaceRespaldo` | G7 (sin pausa), timeout propio con respaldo, G11. |
| | `TestInferLocalNoTocaElRemoto`, `TestRemotoSinHabilitar_InferEsInferLocal` | G9, G10. |
| `httpapi/router_test.go` (+2) | `TestRemotoConItemsInvalidos_SinModeloLocalEs503`, `…_QueElLocalNoResuelveSon200ConInvalidOutput` | G6 y G12 a través del endpoint: `503 dependency_unavailable` con `Retry-After`, sin ítems y con `remote_calls`/`local_items` en el log; `200` con `invalid_output` solo en el ítem que el local no resolvió. |
| `inference/validate_test.go` (+5) | `TestTopeDelEsquema_*` | J1–J6. J7 lo cubre el `TestI7_…` de la base. |
| `config/config_test.go` (+4) | `TestRemotoApagadoSinKey`, `TestRemotoActivoConKey`, `TestRemotoNoSeActivaConElProveedorFake`, `TestRemotoConfiguracionInvalidaNombraLaVariable` | §6 de la spec y la extensión de S2. `TestDefaults` suma los defaults nuevos. |
| `provider/openai_test.go` | `TestPedidoAlModelo` | Ajustado: el esquema lleva `"maxLength":120`. |

**En los servicios de test**, el remoto se habilita con `LLM_REMOTE_RPM=60000` (1 ms entre llamadas), así no hay esperas reales.

## 6. Verificación

```sh
# 1. Tests (sin Go instalado; -race necesita cgo, que trae golang:1.24)
cd llm-adapter
docker run --rm -v "$PWD":/src -w /src golang:1.24 sh -c 'gofmt -l . && go vet ./... && go test -race ./...'

# 2. Imagen y arranque: el log muestra remote_enabled=true, sin la key, y "modelo cargado" (calentamiento local)
docker compose build llm-adapter && docker compose up -d llm-adapter

# 3. Una llamada real (gasta 1 de los 500): log con remote_calls=1 local_items=0
docker compose exec -T llm-adapter wget -qO- --header 'Content-Type: application/json' \
  --post-data '{"items":[{"id":"q1","text":"\"A masterpiece\" says everyone."}]}' \
  http://127.0.0.1:8000/v1/rating-inference

# 4. Respaldo: con una key inválida, 400 → pausa de 10 min y 200 desde ollama (local_items>0)
SANITIZER_GEMINI_API_KEY=invalida docker compose up -d llm-adapter
docker compose up -d llm-adapter        # vuelve a la key del .env

# 5. Curación completa (gasta ~107 de los 500)
docker compose down -v && docker compose up -d --build
```

Para resumir los logs de una curación, se filtran las líneas `"inferencia resuelta"` del adaptador y se suman `items`, `remote_calls`, `local_items`, `calls`, `invalid` y `truncated`. Así se sacaron los números de la spec §9.

## 7. Riesgos técnicos

| Riesgo | Mitigación |
|---|---|
| Gemini empieza a rechazar alguna palabra clave del esquema (hoy ignora `maxLength` y `minLength`). | Sería un 400 → configuración → pausa de 10 min con log `error`. El servicio sigue con el local, y el log lo hace visible. |
| El pensamiento del modelo consume `maxOutputTokens` y la respuesta termina con `MAX_TOKENS`. | Margen de 256 tokens por reseña más 512. Si pasa, es ilegible → respaldo y pausa de 60 s. |
| Si el cliente corta mientras espera su turno por RPM, el lugar de la cuota diaria ya se reservó y no se devuelve. | Aceptado: con el sanitizer, que no corta pedidos, no pasa. |
| `Calls` cambió de significado (antes eran todas las llamadas al modelo; ahora, solo las locales). | Los logs suman `remote_calls`; la spec §7 lo aclara. |
| `time/tzdata` agranda el binario. | Unos 450 KB. Sin eso, el reinicio diario quedaría en UTC, con 7 u 8 horas de diferencia con Google. |
| El remoto comparte el prompt con ollama: un cambio pensado para uno afecta al otro. | Es a propósito: el esquema y la validación son los mismos (spec §3.4). `TestPromptPideUnaOracionSinComillas` fija lo que tiene que pedir. |

## 8. Trazabilidad

| Spec | Módulos | Tests |
|---|---|---|
| §3.1, §3.3 Flujo y respaldo (A11, A12, A15) | `inference/service.go` | G1–G11 en `service_test.go` |
| §3.2 Errores del remoto | `provider/gemini.go`, `inference/remote.go` | `gemini_test.go`; `TestGatePausas` |
| §4 Cuota (A13, A14) | `inference/remote.go` | U1–U8 en `remote_test.go`; `TestRemotoConCuotaAgotada_…` |
| §5.1 Prompt y tope (A16) | `provider/openai.go` | `TestPromptPideUnaOracionSinComillas`, `TestPedidoAlModelo` |
| §5.2 Recorte (A17) | `inference/validate.go` | J1–J6 en `validate_test.go` |
| §6 Configuración y redes (A18, A19) | `config`, `cmd/llm-adapter`, compose | `config_test.go`; verificación 2 y 4 |
| §7 Logs | `httpapi/router.go`, `inference/remote.go` | `TestGatePausas` (una entrada y una salida); verificación 3 y 4 |
| §9 Resultados | — | Verificación 3 a 5 |

## 9. Cambios al plan base

Para cuando se incorpore el cambio (spec §11):

| Plan base | Cambio |
|---|---|
| §1 Stack | Suma la API REST de Gemini (`generateContent`), sin SDK. |
| §2 Estructura | `provider/gemini.go` e `inference/remote.go`. |
| §3 Flujo | El flujo de la §3 de este plan; el de la base pasa a ser `InferLocal`. |
| §4.1 | La fila "Justificación de 80 caracteres" pasa a 120, con la razón de la spec §1 (las frases cortadas), aunque cueste velocidad en el camino local. `max_tokens` pasa a `120 × reseñas + 40`. Se agregan las variables `LLM_REMOTE_*`. |
| §4.3 | El prompt nuevo (§4.2) y `numberedReviews`. |
| §4.4 | El recorte de la §4.6. |
| §4.6 Logs | `remote_calls`, `local_items`, y `calls` solo locales. |
| §4.8 Compose | Deja de valer "sin `LLM_API_KEY`" y "se borra `egress_net`": vuelve `egress_net`, solo para el adaptador. |
| §6 Tests | Los archivos nuevos de la §5. |
| §9 Riesgos | Los de la §7 de este plan y los de la spec §10. |
