# `llm-adapter` — Plan técnico

**Estado:** implementado. Modelo elegido por el benchmark: `qwen2.5:0.5b`; resultados en [BENCHMARK.md](BENCHMARK.md).

Este plan dice **cómo** se implementa lo que pide [spec.md](spec.md). No agrega comportamiento: si al implementar aparece algo que la spec no resuelve, primero se actualiza la spec (y el contrato que corresponda) y después el código.

Sigue las convenciones del otro servicio en Go, `catalog-api`, para que el código sea coherente entre servicios: módulo `dcic-flix26/<servicio>`, `cmd/` e `internal/`, logs con `slog`, configuración con una función que recibe el *lookup* de variables, y la misma forma de Dockerfile.

Fuera de esta carpeta, el plan:
- crea `ollama/` en la raíz del repo (como `rabbitmq/`), con la imagen del modelo;
- cambia el `docker-compose.yml` (§4.8).

---

## 1. Stack

| Componente | Elección | Por qué |
|---|---|---|
| Lenguaje | Go 1.24 | Decisión del equipo. Es la misma versión que `catalog-api`. |
| Dependencias | **Solo la biblioteca estándar**: `net/http`, `encoding/json`, `log/slog`, `context`, `sync` y `crypto/sha256`. | El servicio es chico: un servidor HTTP, un cliente HTTP y validación. Sin dependencias no hay `go.sum` que mantener, y la rúbrica penaliza las superfluas. |
| Tests | `testing` y `net/http/httptest` | Un Ollama falso dentro del mismo test, sin Docker. |
| Servidor de modelos | Imagen oficial `ollama/ollama` con versión fija y el modelo incluido en la imagen | Spec §2: sin pasos manuales ni internet al correr. |
| API de Ollama | La compatible con OpenAI (`/v1/chat/completions`), con `response_format` de tipo `json_schema` | Spec §5. Ollama restringe la generación al esquema, así que hasta un modelo diminuto devuelve JSON con la forma pedida. |

---

## 2. Estructura

```text
llm-adapter/
├── Dockerfile
├── .dockerignore
├── go.mod                          # module dcic-flix26/llm-adapter; sin go.sum: no hay dependencias
├── spec.md · plan.md · tasks.md
├── BENCHMARK.md                    # resultados de §5, versionados
├── cmd/
│   ├── llm-adapter/main.go         # arranque: config, logs, servidor, apagado ordenado, flag -healthcheck
│   └── bench/main.go               # benchmark de §5; no entra en la imagen
└── internal/
    ├── config/                     # variables de entorno → Config validada (spec §2, S2)
    ├── logging/                    # slog en JSON con ts, level, service y msg (03 §7)
    ├── httpapi/                    # rutas, validación del pedido (§4.1) y formato de errores (03 §4.1)
    ├── inference/                  # reparto del lote, límite global, validación de la salida, armado de la respuesta
    └── provider/                   # interfaz Provider; openai.go (Ollama) y fake.go

ollama/                             # en la raíz del repo
└── Dockerfile                      # ollama/ollama + el modelo descargado durante el build
```

Dependencias entre paquetes: `httpapi` usa `inference`; `inference` usa `provider`; `main` arma todo y le pasa `config` y `logging`. Ningún paquete de `internal/` lee variables de entorno ni escribe logs por su cuenta: todo entra por parámetros, así se prueba sin trucos.

---

## 3. Flujo de un pedido

```text
POST /v1/rating-inference
  httpapi:   decodifica y valida el pedido (spec §4.1)            → 400 si no cumple
  inference: grupos = el pedido partido en trozos de LLM_ITEMS_PER_CALL, en orden
             por cada grupo, en paralelo (una goroutine por grupo):
                 esperar un lugar en el semáforo GLOBAL, o que se cancele el pedido
                 respuesta = provider.Infer(contexto con timeout LLM_TIMEOUT_S, grupo)
                 liberar el lugar
                 si el modelo no está disponible → cancelar los otros grupos; el pedido es 503
                 si la respuesta no se puede interpretar → los ítems del grupo: invalid_output (I8, I15)
                 si no → validar cada ítem (spec §4.3) y guardarlo en la posición de su grupo
             juntar los resultados en el orden del pedido
  httpapi:   200 con los ítems | 503 con Retry-After | 500
```

- **Concurrencia entre pedidos (gratis):** `net/http` atiende cada pedido en su propia goroutine. No hace falta código para eso.
- **Límite global:** un canal con buffer de tamaño `LLM_MAX_CONCURRENCY`, creado una vez en `main` y compartido por todos los pedidos. Tomar un lugar es mandar al canal y liberarlo es leer. La espera escucha también el contexto del pedido, así que si el cliente corta, no se queda colgada.
- **Juntar resultados:** cada goroutine escribe solo en su tramo de un slice preasignado, así que no hay carreras. El primer error de disponibilidad se guarda con `sync.Once` y cancela el contexto de los demás grupos. Todo con `sync.WaitGroup`, sin `errgroup`, para no sumar dependencias.
- **`panic` dentro de un grupo:** cada goroutine lo recupera y lo convierte en un error (el pedido es `500`). El *middleware* de `httpapi` solo cubre la goroutine del pedido: sin esto, un `panic` en un grupo terminaría el proceso. Lo encontró el test del *middleware*.
- **Timeouts:** cada llamada al modelo tiene su propio `context.WithTimeout(LLM_TIMEOUT_S)`. El servidor no tiene `WriteTimeout` global: si lo tuviera, podría cortar un pedido legítimo que espera su turno en el semáforo.
- **Calentamiento:** al arrancar, `main` lanza en segundo plano una llamada de una reseña para que Ollama cargue el modelo en memoria. Así, el primer lote del sanitizer no paga la carga (spec R2). Mientras Ollama no responda, reintenta con espera exponencial hasta `RETRY_MAX_BACKOFF_S` (03 §5); ante un error de configuración, lo loguea y deja de intentar. `/health` no depende de eso (S3, S4).

---

## 4. Decisiones técnicas

### 4.1 Configuración y valores por defecto

| Variable | Default | Validación |
|---|---|---|
| `LLM_PROVIDER` | `openai_compatible` | `openai_compatible` o `fake`. |
| `LLM_BASE_URL` | `http://ollama:11434/v1` | URL `http(s)` no vacía (obligatoria con `openai_compatible`). |
| `LLM_MODEL` | `qwen2.5:0.5b`, elegido en §5 | No vacío (obligatorio con `openai_compatible`). |
| `LLM_TIMEOUT_S` | `60` | Entero > 0. |
| `LLM_BATCH_SIZE` | `20` | Entero ≥ 1. Compartida con el sanitizer (ancla del compose). |
| `LLM_ITEMS_PER_CALL` | `5` | Entero ≥ 1. |
| `LLM_MAX_CONCURRENCY` | `4` | Entero ≥ 1. Compartida con `OLLAMA_NUM_PARALLEL` (ancla del compose). |

Los valores que tienen que coincidir entre servicios se definen **una sola vez** en el compose, con anclas de YAML (§4.8): el tamaño del lote, los slots y el nombre del modelo.

**Por qué estos valores para una computadora normal** (4 núcleos, 8 GB, sin GPU; spec A10):

| Valor | Razón |
|---|---|
| 4 slots (`LLM_MAX_CONCURRENCY` = `OLLAMA_NUM_PARALLEL`) | El plan proponía 2, suponiendo que más slots competirían por los mismos núcleos. La medición lo desmintió: en CPU, generar varias secuencias juntas cuesta poco más que una, porque los pesos del modelo se leen de memoria una vez por paso para todas. En el perfil normal, con 5 reseñas por llamada: 1 slot 0,50 s/reseña, 2 → 0,41 y 4 → 0,35, con solo +66 MiB de RAM (BENCHMARK.md §3). Con 4, un pedido de 20 son 4 llamadas en una sola ronda. Más de 4 no sirve mientras el sanitizer mande de a un pedido: uno de 20 nunca tiene más de 4 llamadas. |
| 5 reseñas por llamada | Un prompt de unos 350 tokens y una respuesta de unos 150; cada llamada tarda unos 7 s en el perfil normal, lejos del timeout de 60. Con 10 por llamada el rendimiento es parecido (BENCHMARK.md §3), pero una respuesta rota pierde el doble de reseñas y un pedido usa menos slots. Con 1 por llamada se pierde un 40 %, porque cada llamada repite las instrucciones. |
| Contexto de 2.048 tokens (`OLLAMA_CONTEXT_LENGTH`) | Es por slot: Ollama le pide a `llama-server` 2.048 × slots (verificado en el log: `n_ctx = 8192`, `n_ctx_seq = 2048` con 4 slots). 5 reseñas ocupan unos 600 tokens. Deja margen para subir `LLM_ITEMS_PER_CALL` hasta unas 12 sin tocarlo. Si se sube más, hay que subir también este valor: lo aclara un comentario en el compose. |
| Justificación de 80 caracteres como máximo, en el esquema (`maxLength`) | La justificación es la mayor parte de la salida, y la salida es lo que más tarda. Medido con 100 reseñas: con 120 caracteres, 0,43 s por reseña; con 80, 0,30 s, con la misma coherencia de la nota; con 50 casi no gana y corta más. Igual se valida el máximo de 300 de la spec (§4.4). |
| `max_tokens` = 80 × reseñas + 40 | Última defensa contra una respuesta que no termina: el esquema ya acota la salida a unos 30 tokens por reseña. |
| `OLLAMA_KEEP_ALIVE=-1` | El modelo queda cargado entre lotes y nunca se descarga por inactividad. |
| `OLLAMA_MAX_LOADED_MODELS=1` | Hay un solo modelo: evita reservar memoria de más. |
| `LLAMA_ARG_CACHE_RAM=0` | Apaga la caché de prompts en RAM de `llama-server`, que Ollama 0.40 usa para correr el modelo. Por defecto guarda cada prompt procesado, hasta 8 GB: con reseñas que no se repiten no sirve, y en la curación completa la memoria crecía de 0,7 a 2,5 GB. Apagada, queda plana en ~760 MiB, con la misma velocidad (BENCHMARK.md §4). |

Estos valores se verifican en §5 con el perfil normal (spec R4). Si no cumplen, se ajustan ahí y se actualiza esta tabla.

### 4.2 HTTP y errores (`httpapi`)

- `http.ServeMux` con patrones de Go 1.22: `GET /health` y `POST /v1/rating-inference`. Una ruta desconocida responde `404 not_found` con el formato de 03 §4.1, no el texto por defecto de Go.
- El cuerpo se limita con `http.MaxBytesReader` (1 MB; 20 reseñas de 2.000 caracteres son unos 40 KB). Los campos que no están en el contrato se ignoran (spec §4.1), así que **no** se usa `DisallowUnknownFields`.
- Errores con el formato de 03 §4.1: `400 invalid_request` (con `details.field`), `503 dependency_unavailable` con `Retry-After: 5`, y `500 internal_error`. Un *middleware* convierte un `panic` en `500` y lo loguea.
- Flag `-healthcheck`: hace `GET http://127.0.0.1:8000/health` y termina con 0 o 1, igual que `catalog-api`, para el `HEALTHCHECK` de la imagen.
- Apagado ordenado con `SIGTERM`: deja de aceptar pedidos y espera a los que están en curso.

### 4.3 Llamada al modelo (`provider/openai.go`)

- `POST {LLM_BASE_URL}/chat/completions` con `model`, `temperature: 0`, `max_tokens` (§4.1), `messages` y `response_format: {type: "json_schema", json_schema: {name, strict: true, schema}}`. Sin cabecera de autorización (spec A7).
- **Esquema pedido:** un objeto con **una clave por reseña** (`"1"`, `"2"`… hasta la cantidad del grupo), todas obligatorias y sin claves de más; cada una con `rating` (entero en `[1,2,3,4,5]`) y `justification` (string de 1 a 80 caracteres). Ollama restringe la generación al esquema, así que el modelo devuelve cada número exactamente una vez y en orden: no puede repetir ni saltear reseñas.
- **El orden del esquema importa:** el modelo genera las propiedades en el orden en que aparecen. El primer esquema era una lista `results` con `n`, `rating` y `justification`, armado con `map`; `encoding/json` ordena alfabéticamente las claves de un `map`, así que el modelo escribía primero la justificación y después repetía el mismo `n` para todo el grupo. El smoke test dio 42 % de inválidos; en una prueba directa con 12 llamadas, el orden alfabético falló en 6 y el original en ninguna. Por eso el esquema se arma como texto, con el orden fijo (la reseña 1 antes que la 2, la nota antes que la justificación), y un test lo verifica.
- **Prompt:** las instrucciones van en inglés, porque los modelos chicos las siguen mejor: "para cada reseña numerada, devolvé bajo su número una nota de 1 (muy negativa) a 5 (muy positiva) y una justificación en español de 12 palabras o menos". El mensaje del usuario es la lista numerada `1. <texto>`, `2. <texto>`…
- **El modelo nunca ve los IDs:** el adaptador traduce el número → `id`. Copiar un hexadecimal de 24 caracteres cuesta tokens, y los modelos chicos lo copian mal.
- Cada texto se recorta a 2.000 caracteres al validar el pedido, contando runas y no bytes (I13), así vale para los dos proveedores. Al armar el prompt, sus saltos de línea pasan a espacios, para que la lista numerada no se confunda.
- **De la respuesta** se toma `choices[0].message.content`, que es el JSON. Una clave que no se pidió se ignora (I5); una que falta, ese ítem vuelve inválido (I4). Si el contenido no es un objeto JSON o no tiene ninguna de las claves pedidas, la respuesta es ilegible. Se tolera un bloque de código (` ```json `) alrededor.
- **Cómo se clasifican los errores:**

| Situación | Resultado |
|---|---|
| Error de red, conexión rechazada o se pasó el timeout | No disponible → `503` (I9, I10). |
| Status 5xx | No disponible → `503`. |
| Status 404 (el modelo no existe) u otro 4xx | Error de configuración → `500` (I11). |
| `200`, pero el contenido no es un objeto JSON con alguna de las claves pedidas | Ilegible → los ítems de esa llamada, `invalid_output` (I8, I15). |

### 4.4 Validación de la salida (`inference`)

- **Nota:** se lee como `json.RawMessage` y es válida solo si el texto crudo es exactamente un dígito del 1 al 5. Así se rechazan `"4"`, `4.0`, `4.5`, `7` y `true` sin depender de cómo convierte tipos `encoding/json` (I2, I3).
- **Justificación:** tiene que ser un string. Se le hace `TrimSpace`; si queda vacía, el ítem es inválido (I6). Si pasa de 300 runas, se recorta en el último espacio dentro de las 300 (o justo en la 300 si no hay espacios), y se cuenta el recorte para los logs (I7, A4).
- La validación se aplica igual a los dos proveedores (spec §5).

### 4.5 Proveedor `fake` (`provider/fake.go`)

La nota es `sha256(id)` tomando los 4 primeros bytes, módulo 5, más 1: la misma regla que el LLM falso de los tests del sanitizer, así los dos falsos coinciden. La justificación es un texto fijo: "Rating generated by the fake provider, without an LLM." Pasa por la misma validación que el proveedor real.

### 4.6 Logs (`logging`)

El mismo patrón que `internal/logging` de `catalog-api`, copiado y no compartido (03: cada servicio tiene su código): `slog.NewJSONHandler` con `ts` en RFC 3339, `level` en minúsculas (`warn` y no `warning`) y `service: "llm-adapter"`. Por cada pedido, un `info` con `items`, `calls`, `invalid`, `truncated` y `duration_ms`; un `warn` por cada `503` o respuesta ilegible; un `error` por configuración inválida o `500`. Nunca se loguean los textos.

### 4.7 Servicio `ollama` (`ollama/Dockerfile`)

```dockerfile
FROM ollama/ollama:0.40.21
ARG LLM_MODEL
# El modelo se descarga en el build: al correr no hace falta internet (spec A7).
RUN ollama serve & \
    for i in $(seq 1 30); do ollama list && break; sleep 1; done; \
    ollama pull "$LLM_MODEL"
ENV OLLAMA_KEEP_ALIVE=-1 OLLAMA_MAX_LOADED_MODELS=1 OLLAMA_CONTEXT_LENGTH=2048 \
    LLAMA_ARG_CACHE_RAM=0
```

- **Versión fija: 0.40.21** (la vigente al implementar). Verificado con esa versión, con una llamada real y sin red: respeta `response_format: json_schema` en la API compatible con OpenAI (cantidad de claves, `enum` y `maxLength`), reconoce `OLLAMA_CONTEXT_LENGTH` (`ollama ps` muestra el contexto de 2.048) y corre el modelo 100 % en CPU.

- `OLLAMA_NUM_PARALLEL` la pone el compose, con la misma ancla que `LLM_MAX_CONCURRENCY`.
- **Sin volumen:** el modelo vive en la imagen. Un volumen guardaría un modelo viejo si después se cambia `LLM_MODEL`.
- *Healthcheck* con `ollama list`. Sin puertos en el host. Solo en `llm_net`.
- **GPU opcional, solo para desarrollar:** un `docker-compose.gpu.yml` aparte agrega la reserva de GPU a `ollama`. El compose principal nunca la pide (spec §2).

### 4.8 Cambios en el compose

- **Anclas nuevas,** junto a `x-llm-batch`: `x-llm-slots` (`${LLM_MAX_CONCURRENCY:-2}`, para `LLM_MAX_CONCURRENCY` y `OLLAMA_NUM_PARALLEL`) y `x-llm-model` (`${LLM_MODEL:-<elegido>}`, para el `build.args` de `ollama` y el `LLM_MODEL` del adaptador). Son anclas de valor, así los dos servicios usan cada una con su propio nombre de variable. Se pueden pisar desde el shell sin editar el compose, y los dos servicios cambian juntos (así se corre el benchmark de §5).
- **Servicio `ollama`:** `build: ./ollama` con el argumento del modelo, `OLLAMA_NUM_PARALLEL`, *healthcheck*, `networks: [llm_net]`.
- **`llm-adapter`:**
  - `LLM_PROVIDER: ${LLM_PROVIDER:-openai_compatible}` (spec A6);
  - `LLM_BASE_URL`, `LLM_MODEL` (ancla), `LLM_ITEMS_PER_CALL`, `LLM_MAX_CONCURRENCY` (ancla) y `LLM_BATCH_SIZE` (ancla ya existente);
  - **sin `LLM_API_KEY`**;
  - `networks: [app_net, llm_net]`;
  - `depends_on: ollama` con `service_started`. No `service_healthy`: el adaptador ya tolera que Ollama no esté listo (S3).
- **Redes:** se agrega `llm_net` con `internal: true` y se borra `egress_net` (spec A7, 03 §8).

---

## 5. Benchmark y elección del modelo

Es la primera tarea después del esqueleto, porque el modelo y los valores de §4.1 dependen de lo que se mida.

- **Herramienta (`cmd/bench`):**
  - Lee `dataset/dataset/reviews.json.gz` y arma tres muestras, con semilla fija:
    - las 2.139 reseñas que van al LLM (para R1 y R4);
    - 200 de ellas (para Q1);
    - 200 reseñas que **sí** tienen nota (para Q2 y Q3).
  - Le pega al adaptador por HTTP en lotes de `LLM_BATCH_SIZE`, de a uno por vez, como el sanitizer.
  - Informa la latencia por pedido (mediana, p95 y máximo), el tiempo total, el porcentaje de inválidos, el acierto exacto, el acierto a ±1 y el error absoluto medio.
- **Cómo corre:** `llm-adapter/docker-compose.bench.yml` se suma al compose principal y agrega un servicio `bench` (`go run ./cmd/bench` en `golang:1.24-alpine`) en `app_net`, que le pega al adaptador por su nombre. No se publica el adaptador en el host: Docker no publica puertos desde una red interna, y así se mide por la misma red que usa el sanitizer.
- **Perfiles,** con el mismo archivo:
  - **Normal** (por defecto): `ollama` con `cpuset: 0-7` y 4 GB de memoria. En la máquina del equipo, los CPU 0–7 son los núcleos 0–3 con sus dos hilos (`lscpu -e`): 4 núcleos y 8 hilos, como pide la spec A10 (R4). Es una simulación optimista: estos núcleos son más rápidos que los de una computadora común.
  - **Equipo:** `BENCH_CPUSET=0-15 BENCH_MEM=16g`: sin límites y sin GPU (spec R1).
- **Candidatos**, en este orden: `qwen2.5:0.5b`, `gemma3:270m`, `gemma3:1b` y `llama3.2:1b`.
  1. Primero, una pasada corta de los cuatro con las muestras de 200 (Q1, Q2 y latencia).
  2. Después, la corrida completa de los dos mejores en los dos perfiles.
- **Muestra del LLM:** el benchmark elige las reseñas con la misma regla que el sanitizer: nota que no es un entero 1..5 ni un texto `"1".."5"`, y comentario útil (no vacío ni basura). Da exactamente las 2.139 de la spec §6.
- **Regla de elección:** el más rápido que cumpla Q1, Q2, R2 y R3 en el perfil normal y R1 en el del equipo. Si ninguno llega a R1, se informa con los números antes de decidir: se puede acortar la justificación o revisar el objetivo.
- **Confirmación de los valores por defecto:** con el modelo elegido, se prueban `LLM_ITEMS_PER_CALL` en {1, 5, 10} y los slots en {1, 2} en el perfil normal.
- **Si una corrida completa tarda demasiado,** se mide una muestra y el total se extrapola en forma lineal (segundos por reseña × 2.139). El tiempo por reseña es estable porque los pedidos son iguales y van de a uno; el informe aclara qué números son medidos y cuáles extrapolados.
- **Resultados** en `BENCHMARK.md`, versionado: las tablas de cada corrida y la decisión.

---

## 6. Tests

| Nivel | Cómo | Qué cubre |
|---|---|---|
| Unitarios (`go test -race ./...`) | Tablas de casos, con nombres que llevan el ID de la spec (`TestI15_...`). Un Ollama falso con `httptest.Server`, que lee la lista numerada del prompt y responde lo que cada test programa. | S1–S4, I1–I17, la configuración (S2), el proveedor `fake` y que la validación es la misma para los dos proveedores. |
| Concurrencia (I16) | El Ollama falso cuenta las llamadas en curso y el test verifica que el máximo nunca pasa `LLM_MAX_CONCURRENCY`, con dos pedidos simultáneos. `-race` detecta carreras de datos. | El límite global y el orden de la respuesta. |
| Con el modelo real | El benchmark de §5. | R1–R4 y Q1–Q3. |
| De punta a punta | La prueba en el compose del sanitizer (su T25). | Que el sanitizer y el adaptador funcionan juntos. |

---

## 7. Docker

El mismo esquema que `catalog-api`:
- un *build* en dos etapas, `golang:1.24-alpine` → `alpine:3.21`, con `CGO_ENABLED=0`;
- `HEALTHCHECK` con el flag `-healthcheck`;
- solo se compila `./cmd/llm-adapter`, así el benchmark no entra en la imagen;
- `.dockerignore` excluye los `.md` y los resultados del benchmark.

## 8. Comandos

```sh
# Tests (sin Go instalado, con la imagen de Go; -race necesita cgo, que trae golang:1.24)
cd llm-adapter
docker run --rm -v "$PWD":/src -w /src golang:1.24 sh -c 'gofmt -l . && go vet ./... && go test -race ./...'

# Benchmark, desde la raíz del repo (perfil normal por defecto, ver §5)
docker compose -f docker-compose.yml -f llm-adapter/docker-compose.bench.yml run --rm bench -sample rated -n 200
docker compose -f docker-compose.yml -f llm-adapter/docker-compose.bench.yml run --rm bench -sample llm          # las 2.139
LLM_MODEL=gemma3:1b docker compose -f docker-compose.yml -f llm-adapter/docker-compose.bench.yml up -d --build ollama llm-adapter
```

---

## 9. Riesgos

| Riesgo | Mitigación |
|---|---|
| La imagen `ollama/ollama:0.40.21` ocupa **8,6 GB** en disco (trae las bibliotecas de CUDA, ROCm y Vulkan, aunque se use solo la CPU): el primer `docker compose up --build` del evaluador va a tardar varios minutos en descargarla. | Versión fija. Se documenta en el README. No hay una imagen oficial de Ollama solo para CPU; copiar el binario a una imagen más chica no ahorra la descarga, porque el build igual baja la imagen original. |
| ~~La versión fijada no respeta `response_format: json_schema`.~~ | Verificado en T02: lo respeta. |
| ~~`OLLAMA_CONTEXT_LENGTH` no existe en la versión fijada.~~ | Verificado en T02: existe. |
| Ollama elige la cantidad de hilos por los núcleos físicos que ve, no por los asignados al contenedor: con `cpuset: 0-7` usa 8 hilos (`n_threads = 8 / 16` en el log), uno por CPU lógico. En una computadora real de 4 núcleos usaría 4. | Medido así en el perfil normal. No se fija `num_thread`, para no frenar a las máquinas más potentes. |
| ~~La memoria de `ollama` crece con cada reseña (caché de prompts de `llama-server`).~~ | Encontrado en la corrida completa y resuelto con `LLAMA_ARG_CACHE_RAM=0` (§4.1). Si una versión futura de Ollama le pasara `--cache-ram` a `llama-server`, la variable dejaría de tener efecto: al actualizar Ollama, revisar la memoria con el benchmark. |
| Si alguien sube `LLM_ITEMS_PER_CALL` sin subir el contexto, el prompt no entra. | Comentario junto al valor en el compose. El síntoma son respuestas ilegibles, que los logs reportan como `warn`. |
| Un modelo diminuto contesta en inglés o con justificaciones pobres. | Aceptado (spec A5, Q2). |

---

## 10. Trazabilidad

| Spec | Módulos | Tests |
|---|---|---|
| §2 Configuración y A9 (reparto del lote y límite global) | `config`, `inference` | S2, I14–I17 |
| §3 Arranque y salud | `cmd/llm-adapter`, `httpapi` | S1–S4 |
| §4.1 Pedido | `httpapi` | I12–I14 |
| §4.2, §4.3 Respuesta y validación (A4, A5) | `inference` | I1–I8, I15 |
| §4.4 Errores | `provider`, `httpapi` | I9–I11, I17 |
| §5 Proveedores | `provider` | Tests del `fake`; I1–I17 con el Ollama falso |
| §6, §7 Rendimiento y calidad | — | Benchmark (§5), `BENCHMARK.md` |
| §8 Logs | `logging` | Unitarios del formato |
| A6, A7 Compose y redes | `ollama/`, compose | Prueba de punta a punta |
