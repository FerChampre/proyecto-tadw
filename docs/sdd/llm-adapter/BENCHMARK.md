# `llm-adapter` — Benchmark y elección del modelo

Resultados de [plan.md](plan.md) §5 (tarea T09), medidos el 2026-12-05. Verifican los requisitos de rendimiento (R1–R4) y de calidad (Q1–Q3) de [spec.md](spec.md) §6 y §7.

## Condiciones

| | |
|---|---|
| Máquina del equipo | AMD Ryzen 7 7435HS (8 núcleos, 16 hilos), 23 GB de RAM. GPU sin usar: el compose no la pide. |
| Ollama | `ollama/ollama:0.40.21`, modelo dentro de la imagen, `OLLAMA_CONTEXT_LENGTH=2048`. |
| Adaptador | `LLM_BATCH_SIZE=20` y `LLM_ITEMS_PER_CALL=5`. Slots (`LLM_MAX_CONCURRENCY` = `OLLAMA_NUM_PARALLEL`): 2 en las §1 y §2 (el valor que proponía el plan), 4 en la §4 (el elegido en la §3). |
| Perfil normal (A10, R4) | `ollama` con `cpuset: 0-7` (núcleos 0–3 con sus dos hilos: 4 núcleos y 8 hilos) y 4 GB de RAM. Es optimista: estos núcleos son más rápidos que los de una computadora común. |
| Perfil del equipo (R1) | Sin límites. |
| Cliente | `cmd/bench`, de a un pedido por vez, como el sanitizer. |
| Muestras | `llm`: reseñas que el sanitizer manda al LLM (la misma regla; son 2.139). `rated`: reseñas con nota válida, para comparar con la nota real. Muestras de 200 con semilla fija 2026. |

Las columnas "proyección" multiplican los segundos por reseña de la muestra por 2.139. El tiempo por reseña es estable entre corridas (los pedidos son iguales y van de a uno), así que la extrapolación lineal es razonable; los totales medidos de punta a punta están en la última sección.

## 1. Dos ajustes antes de comparar modelos

**El orden del esquema.** El primer smoke test dio **42 % de inválidos**. El esquema se armaba con un `map` de Go, y `encoding/json` ordena alfabéticamente sus claves: el modelo generaba la justificación antes que el número y la nota, y repetía el mismo número para todo el grupo. En una prueba directa con 12 llamadas de 5 reseñas, el orden alfabético falló en 6 y el orden original en ninguna. Se cambió a un esquema con una clave por reseña, armado como texto con el orden fijo (plan §4.3): desde entonces, **0 % de inválidos** en todas las corridas.

**El largo de la justificación.** La justificación es casi toda la salida del modelo, y la salida es lo que más tarda. Con `qwen2.5:0.5b`, 100 reseñas con nota, perfil normal:

| `maxLength` de la justificación | Tokens por reseña | s/reseña | ±1 | Exacta | Error medio |
|---|---|---|---|---|---|
| 120 | 35,8 | 0,43 | 77 % | 36 % | 0,91 |
| **80** (elegido) | 30,7 | 0,30 | 77 % | 41 % | 0,86 |
| 50 | 27,2 | 0,27 | 75 % | 35 % | 0,94 |

Con 80 caracteres cada reseña tarda un 30 % menos, con la misma coherencia de la nota. Con 50 casi no gana y corta más las justificaciones.

## 2. Candidatos (perfil normal)

200 reseñas por muestra. "Inválidos" es la muestra `llm` (Q1); la coherencia, la muestra `rated` (Q2, Q3). s/reseña y latencia, de la muestra `llm`.

| Modelo | s/reseña | Proyección a 2.139 | Latencia por pedido (mediana / máx.) | Inválidos (Q1) | ±1 (Q2) | Exacta | Error medio | RAM pico de `ollama` |
|---|---|---|---|---|---|---|---|---|
| **`qwen2.5:0.5b`** | **0,41** | **14,5 min** | 8,2 s / 8,5 s | **0 %** | **88,5 %** | 44,5 % | 0,71 | 840 MiB |
| `gemma3:270m` | 0,36 | 12,8 min | 7,1 s / 7,8 s | 0 % | 70,5 % | 27,5 % | 1,15 | 962 MiB |
| `gemma3:1b` | 0,69 | 24,7 min | 13,9 s / 15,3 s | 0 % | 95,0 % | 57,0 % | 0,50 | 1.617 MiB |
| `llama3.2:1b` | 0,81 | 28,9 min | 16,4 s / 17,9 s | 0 % | 86,5 % | 48,0 % | 0,70 | 2.119 MiB |

Los cuatro cumplen Q1 (≥ 98 % válidos), Q2 (≥ 60 % a ±1), R2 (ningún pedido pasa de 30 s) y R3 (≤ 3 GB).

**Elegido: `qwen2.5:0.5b`.** La regla del plan es "el más rápido que cumpla los requisitos", y por esa regla sola ganaría `gemma3:270m`. Pero es apenas un 10 % más rápido (1,7 min menos en toda la curación), usa más memoria, y su coherencia queda cerca del mínimo: 70,5 % a ±1, con un error medio de 1,15 contra 0,71. Los modelos de 1B mejoran poco la nota y tardan el doble. Para usar otro, alcanza con `LLM_MODEL=<modelo>` al levantar el compose.

## 3. Valores por defecto (perfil normal, `qwen2.5:0.5b`)

200 reseñas de la muestra `llm`. 0 % de inválidos en todas.

| Reseñas por llamada | Slots | s/reseña | Proyección a 2.139 | Latencia por pedido (mediana / máx.) | RAM pico |
|---|---|---|---|---|---|
| 1 | 1 | 0,67 | 23,9 min | 13,5 s / 14,1 s | 768 MiB |
| 1 | 2 | 0,57 | 20,3 min | 11,5 s / 11,7 s | 772 MiB |
| 5 | 1 | 0,50 | 17,9 min | 10,2 s / 10,7 s | 818 MiB |
| 5 | 2 | 0,41 | 14,5 min | 8,2 s / 8,5 s | 840 MiB |
| **5** | **4** | **0,35** | **12,6 min** | **7,0 s / 8,0 s** | **906 MiB** |
| 10 | 1 | 0,50 | 17,7 min | 10,3 s / 11,0 s | 808 MiB |
| 10 | 2 | 0,39 | 13,8 min | 7,9 s / 8,7 s | 832 MiB |

- **Slots: 4** (el plan proponía 2). Más slots rinden más incluso con 4 núcleos: en CPU, generar varias secuencias juntas cuesta poco más que una, porque los pesos del modelo se leen de memoria una vez por paso para todas. De 2 a 4 se gana un 13 %, con +66 MiB. No se prueba más de 4: el sanitizer manda un pedido por vez, y uno de 20 con 5 por llamada son 4 llamadas, así que un quinto slot nunca se usaría.
- **Reseñas por llamada: 5.** Con 1 se pierde un 40 %, porque cada llamada repite las instrucciones. Entre 5 y 10 la diferencia está dentro del ruido (0,41 contra 0,39 con 2 slots), pero con 10 una respuesta rota pierde el doble de reseñas y un pedido de 20 ocupa solo 2 slots.

## 4. Corridas completas (`qwen2.5:0.5b`, 5 reseñas por llamada, 4 slots)

| Corrida | Reseñas | Tiempo total | s/reseña | Latencia por pedido (mediana / máx.) | Inválidos | RAM pico de `ollama` |
|---|---|---|---|---|---|---|
| Perfil normal, benchmark, muestra `llm` completa | 2.139 | **12,7 min** (medido) | 0,355 | 7,1 s / 8,6 s | 0 % | 2.515 MiB (ver abajo) |
| Perfil normal, con la caché de prompts apagada | 400 | 2,3 min (proyección a 2.139: 12,3 min) | 0,346 | 6,9 s / 7,9 s | 0 % | **758 MiB, plana** |
| Perfil del equipo, benchmark | 400 | 1,8 min (proyección: 9,4 min) | 0,264 | 5,3 s / 5,8 s | 0 % | 1.097 MiB |
| **Perfil del equipo, de punta a punta con el sanitizer** | 2.129 | **9,5 min** de imputación (medido); 10,1 min la curación completa | 0,268 | 5,3 s / 6,4 s | 0 % | — |

En el perfil del equipo, la coherencia con 200 reseñas con nota fue la misma que en el normal: exacta 46,5 %, ±1 89,5 %, error medio 0,69. La nota no depende del hardware.

**La caché de prompts de `llama-server`.** En la corrida completa la memoria de `ollama` creció en forma lineal, de 0,7 a 2,5 GB (~0,85 MiB por reseña). Ollama 0.40 corre el modelo con `llama-server` de llama.cpp, que por defecto guarda en RAM la caché de cada prompt procesado, hasta 8 GB (`prompt cache is enabled, size limit: 8192 MiB` en el log). Con reseñas que no se repiten no sirve: el prefijo común, las instrucciones, ya queda en la caché KV de cada slot. Pero en una computadora de 8 GB, la curación completa la hubiera hecho crecer hasta quedarse sin memoria. Se apagó con `LLAMA_ARG_CACHE_RAM=0` en `ollama/Dockerfile`; Ollama no le pasa `--cache-ram` a `llama-server`, así que este toma la variable. Con eso, la memoria queda plana en ~760 MiB y la velocidad no cambia.

**La prueba de punta a punta** (sanitizer T25, adaptador T10) corrió en un proyecto de compose aparte (`docker compose -p dcic-e2e`), sin límites y con un cold start de cero:
- El sanitizer terminó con código 0. Las postcondiciones 1–17 y 19 del sanitizer (`sanitizer/tests/support/postconditions.py`) dieron **0 violaciones**: ningún `rating` fuera de 1..5 o faltante, marca de curación, índices, validadores y `system.state` con `curation_started` y `curation_finished`.
- 14.246 registros de auditoría. De las 2.129 reseñas que fueron al LLM, las 2.129 se imputaron (`rating_source: "llm"`): 923 por `missing_rating` y 1.206 por `rating_out_of_range`. Ninguna se borró por `invalid_output`.
- Un segundo arranque (warm start) terminó con código 0 en 2 s, sin publicar nada.

## 5. Requisitos

| # | Requisito | Resultado | |
|---|---|---|---|
| R1 | 2.139 reseñas en ≤ 15 min, solo CPU, en la máquina del equipo | 9,5 min de punta a punta (2.129 reseñas); proyección del benchmark a 2.139: 9,4 min | ✅ |
| R2 | Ningún pedido tarda más que la mitad de `LLM_TIMEOUT_S` (30 s), incluido el primero | Máximo 8,6 s en el perfil normal y 6,4 s en el del equipo. El primero no paga la carga del modelo, porque el adaptador lo precalienta al arrancar. | ✅ |
| R3 | `ollama` usa ≤ 3 GB de RAM | 758 MiB con la caché de prompts apagada (2.515 MiB antes de apagarla) | ✅ |
| R4 | Perfil normal: R2 y R3 con los valores por defecto; tiempo total medido e informado | R2 ✅, R3 ✅; **12,7 min** medidos para las 2.139 | ✅ |
| Q1 | ≥ 98 % de salidas válidas en 200 reseñas reales | 100 % (y 100 % en las 2.139 y en la prueba de punta a punta) | ✅ |
| Q2 | ≥ 60 % a ±1 de la nota real en 200 reseñas con nota | 88,5–89,5 % | ✅ |
| Q3 | Informar acierto exacto y error absoluto medio | Exacta 44,5–46,5 %, error medio 0,69–0,71 | ✅ |

## Cómo reproducirlo

Desde la raíz del repo (plan §8). El perfil normal es el valor por defecto del archivo de benchmark; para el del equipo, `BENCH_CPUSET=0-15 BENCH_MEM=16g`.

```sh
bench() { docker compose -f docker-compose.yml -f llm-adapter/docker-compose.bench.yml "$@"; }
bench up -d --build ollama llm-adapter
bench run --rm bench -sample rated -n 200      # Q2, Q3
bench run --rm bench -sample llm -n 200        # Q1 y latencia
bench run --rm bench -sample llm               # las 2.139 (R4)
LLM_MODEL=gemma3:1b bench up -d --build ollama llm-adapter              # otro candidato
LLM_ITEMS_PER_CALL=10 LLM_MAX_CONCURRENCY=2 bench up -d ollama llm-adapter
bench down
```

La memoria de `ollama` se tomó con `docker stats` cada segundo durante cada corrida.
