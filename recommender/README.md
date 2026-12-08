# Microservicio `recommender` — DCIC-Flix26

Motor de recomendaciones híbrido en memoria RAM de baja latencia (`< 100 ms`) para **DCIC-Flix26**.

- **Puerto interno:** `8000` (ver `docker-compose.yml` y `docs/contratos/03-convenciones.md`).
- **Red Docker:** `app_net` (red interna; **no accede a MongoDB** ni a internet).
- **Volumen persistente:** `/data/model` (para *Warm Start* inmediato en reinicios).
- **Fuentes de datos:** en producción consume `GET /v1/export/movies` y `GET /v1/export/ratings` (NDJSON) desde `catalog-api` al ver `curation_finished` en el stream `system.state`. En desarrollo soporta `LOCAL_DEV_MODE=true` leyendo archivos locales.

---

## Estructura de archivos y responsabilidad de cada componente

```text
recommender/
├── Dockerfile                    # Imagen python:3.13-slim + uv 0.13 (uv sync --frozen --no-dev), usuario no-root appuser (uid 10001), puerto 8000 y HEALTHCHECK HTTP
├── .python-version               # Versión fijada de Python (3.13, unificada con sanitizer)
├── pyproject.toml                # Dependencias de producción y dev (uv) + configuración de pytest (pythonpath, asyncio_mode=auto)
├── uv.lock                       # Lockfile reproducible de dependencias para Python 3.13
├── .dockerignore                 # Excluye .venv, __pycache__, tests/ y benchmark.py de la imagen final
├── .gitignore                    # Ignora .venv, __pycache__, .pytest_cache y artefactos locales
├── benchmark.py                  # Script de evaluación real sobre ~20k películas y ~61k reseñas (RMSE, tiempos, RAM y p95/p99)
├── app/
│   ├── __main__.py               # Entrypoint python -m app (configura logs JSON y arranca Uvicorn en PORT)
│   ├── main.py                   # Factory create_app() y lifespan de FastAPI (arranca/detiene el coordinador)
│   ├── config.py                 # Settings cargados desde variables de entorno (UPPER_SNAKE_CASE)
│   ├── logging_config.py         # Formateador JSON a stdout (campos ts, level, service, msg)
│   ├── api/
│   │   ├── routes.py             # Endpoints GET /health, /v1/users/{user_id}/recommendations, /v1/movies/{movie_id}/similar y /v1/search
│   │   ├── schemas.py            # Modelos Pydantic de respuesta
│   │   └── errors.py             # Manejo unificado de errores {"error": {"code", "message", "details"}} (convierte 422 -> 400)
│   ├── data/
│   │   ├── validation.py         # Parsing y validación defensiva (acepta NDJSON canónico o Extended JSON crudo)
│   │   ├── catalog_client.py     # Cliente streaming NDJSON hacia catalog-api con timeout y backoff exponencial
│   │   └── local_loader.py       # Loader local desde .ndjson o .json.gz para LOCAL_DEV_MODE=true y benchmark
│   ├── engine/
│   │   ├── baseline.py           # Rating ponderado de IMDb (WR) normalizado y ranking popular_fallback
│   │   ├── content_model.py      # TF-IDF multi-campo Top-50 + SearchIndex CSC (búsqueda híbrida y filtros estructurados)
│   │   ├── collaborative_model.py# ALS explícito regularizado con sesgos (NumPy + SciPy), inferencia vectorizada y fold-in
│   │   ├── hybrid.py             # Orquestador thread-safe en memoria (Top-50 por usuario O(1), similares, búsqueda y apply_review)
│   │   └── storage.py            # Guardado atómico v2 (*.tmp + fsync + os.replace), carga rápida y replay de online_reviews.ndjson
│   └── messaging/
│       ├── state_machine.py      # Máquina de estados (Cold Start, Warm Start, LOCAL_DEV_MODE)
│       ├── rabbitmq.py           # Suscriptor al stream system.state (offset=first) y publicador de "indexed" con confirms
│       └── review_consumer.py    # Consumidor idempotente de recommender.review-updates (review.stored) con DLQ
└── tests/
    ├── test_validation.py        # Tests de parsing canónico/sucio, anónimas, huérfanas y deduplicación por fecha
    ├── test_engine.py            # Tests de similitud, exclusión de vistas, fallback, persistencia atómica y fold-in
    ├── test_api.py               # Tests de contratos HTTP (200, 400, 404, 503 not_ready con Retry-After)
    └── test_state_machine.py     # Tests de transiciones Cold/Warm Start y validación de mensajes review.stored
```

---

## Estrategia algorítmica híbrida

El servicio implementa un **motor híbrido en memoria RAM** que combina filtrado basado en contenido, filtrado colaborativo explícito y un baseline de calidad de IMDb para cubrir los tres endpoints del servicio (`/similar`, `/recommendations` y `/search`) y resolver tanto el *cold start* de ítems como el de usuarios:

1. **Películas similares (`GET /v1/movies/{movie_id}/similar?limit=`) — Filtrado Basado en Contenido + Re-ranking de calidad:**
   - Construye una matriz **TF-IDF esparsa ponderada multi-campo** (`genres`, `directors`, `cast`, `writers`, `title + plot`, `type`, década, `languages` y `countries`).
   - En el arranque calcula similitud coseno por lotes (`batch_size=1024`) sobre la matriz esparsa —evitando alojar una matriz densa de ~20.000 × 20.000 (~3.2 GB)—, selecciona el Top-120 por contenido y lo reordena combinando similitud coseno (`0.85`) + calidad IMDb ponderada (`0.15`, acotada por un umbral mínimo de similitud) para evitar recomendar películas mal calificadas con sinopsis parecidas o populares sin relación temática.
   - Almacena en RAM y disco únicamente el **Top-50** por película (`int32` + `float32`), resolviendo cada consulta en **O(1)**.

2. **Recomendadas para vos (`GET /v1/users/{user_id}/recommendations?limit=`) — Filtrado Colaborativo (ALS explícito regularizado) + Baseline IMDb:**
   - Entrena un modelo de factorización matricial **ALS explícito regularizado con sesgos** ($\hat{r}_{ui} = \mu + b_u + b_i + p_u^\top q_i$, 24 factores latentes, 12 iteraciones) estrictamente sobre los ratings observados (`1..5`), usando NumPy + SciPy.
   - Al terminar el entrenamiento (o al cargar el artefacto en *Warm Start*), se precomputa el **Top-50** personalizado por usuario elegible mediante producto matricial BLAS por lotes (`mu + bu + bi + P @ Q.T`) combinado con el baseline de IMDb (`85/15`) y **excluyendo siempre las películas que el usuario ya calificó**. En runtime responde en **O(1)** directo desde caché sin multiplicar matrices contra el catálogo.

3. **Manejo de *Cold Start* y actualizaciones en vivo (`review.stored`):**
   - ***Cold start* de ítems:** resuelto por el modelo basado en contenido (funciona aunque una película tenga 0 reseñas).
   - ***Cold start* de usuarios:** si el usuario tiene menos de `MIN_USER_RATINGS` reseñas (`5` por defecto), responde `strategy: "popular_fallback"` ordenado por **IMDb Weighted Rating** ($\text{WR} = \frac{v}{v+m}R + \frac{m}{v+m}C$), siempre excluyendo las películas ya votadas.
   - **Actualización incremental:** al persistirse una nueva reseña en `catalog-api`, `recommender` persiste primero el delta en el log append-only `online_reviews.ndjson` (sobrevive a reinicios) antes de confirmar la mutación en memoria y hacer `ACK` en RabbitMQ. Luego actualiza de forma idempotente (por `date`) el historial del usuario, excluye la película votada, recalcula su vector `(bu_u, pu_u)` con ***fold-in* analítico** (*ridge regression* manteniendo fijos los factores de ítems) y refresca su Top-50 en caché.

4. **Búsqueda híbrida en memoria para `chatbot` (`GET /v1/search?q=&genre=&year_from=&year_to=&limit=`):**
   - Usa `SearchIndex` (matriz **CSC** TF-IDF L2-normalizada de hasta 50.000 términos sobre título, géneros, directores, reparto, guionistas y sinopsis, persistida en el artefacto `v2` sin `pickle`).
   - Filtra *stopwords* inglesas en consultas en lenguaje natural (preservando títulos compuestos solo por *stopwords* como `"Up"` o `"It"`), aplica máscaras por género (catálogo cerrado de 25 géneros) y rango de años (`1870..2100`), y combina relevancia textual (`85 %`) + IMDb WR (`15 %`).

---

## Justificación de decisiones técnicas

- **¿Por qué un modelo híbrido y no un único enfoque?** Con ~61.000 reseñas sobre ~20.000 películas y 2.000 usuarios (~0,15 % de densidad), el filtrado colaborativo puro sufre *cold start* en películas sin reseñas y usuarios nuevos, mientras que el filtrado basado en contenido puro genera burbuja de filtro e ignora la calidad percibida. Combinar ambos junto con un baseline ponderado de IMDb cubre las debilidades de cada enfoque.
- **¿Por qué ML clásico en RAM en lugar de redes neuronales o LLM?** El contrato exige respuestas en **`< 100 ms`** y el servicio opera aislado en la red interna `app_net` sin acceso a internet ni GPU. Modelos basados en Transformers/GNN o llamadas a LLM agregarían varios GB a la imagen Docker y segundos de latencia por petición.
- **¿Por qué ALS explícito en NumPy/SciPy en lugar de `scikit-surprise` o `TruncatedSVD`?**
  - Frente a `TruncatedSVD` puro: `TruncatedSVD` rellena las películas no vistas con `0`, sesgando las predicciones sobre ratings explícitos `1..5`; ALS explícito optimiza exclusivamente sobre entradas observadas.
  - Frente a `scikit-surprise`: evita compilar extensiones C (`gcc`/`build-essential`) y fijar `numpy<2` en Docker (`Python 3.13`), habilita precomputación e inferencia vectorizada BLAS sobre matrices NumPy y permite recalcular preferencias por usuario con *fold-in* analítico en pocos milisegundos ante nuevos votos.

---

## Garantía de baja latencia (`< 100 ms`), Cold/Warm Start y métricas reales

Está prohibido entrenar modelos o calcular similitudes completas durante peticiones HTTP: todo el entrenamiento y la precomputación ocurren al recibir `curation_finished` en el stream `system.state`. El artefacto `v2` se guarda **atómicamente** en `/data/model` (`*.tmp` + `fsync` + `os.replace`, escribiendo `manifest.json` al final) **antes** de publicar `indexed`. En *Warm Start*, los artefactos se recargan directo a RAM desde disco y se reproducen los eventos de `online_reviews.ndjson` sin reentrenar.

Resultados medidos con `benchmark.py` sobre el dataset completo (`19.842` películas, `58.101` reseñas válidas, `2.000` usuarios):

| Métrica | Referencia nativa (Windows) | Contenedor (`Python 3.13.18` + `uv.lock`)* | Objetivo |
| :--- | :--- | :--- | :--- |
| **RMSE (split aleatorio 80/20 ALS)** | **`0.8242`** *(baseline: `0.8829`)* | **`0.8242`** *(baseline: `0.8829`)* | `< 1.0` |
| **Cold Start total** *(carga + TF-IDF + ALS + save)* | **`23.45 s`** *(fit `21.06 s`)* | `70.89 s` *(fit `65.86 s`)* | Solo primer arranque |
| **Warm Start** *(carga + caché Top-50)* | **`1.51 s`** *(artefacto `v2`: `18.75 MB`)* | **`1.71 s`** *(artefacto `v2`: `18.75 MB`)* | Pocos segundos |
| **Latencia `GET /v1/users/{id}/recommendations`** *(200 reqs)* | p50 `2.40 ms` · p95 `3.53 ms` · p99 **`4.10 ms`** | p50 `1.87 ms` · p95 `2.58 ms` · p99 **`3.66 ms`** | `< 100 ms` |
| **Latencia `GET /v1/movies/{id}/similar`** *(200 reqs)* | p50 `2.69 ms` · p95 `3.74 ms` · p99 **`4.05 ms`** | p50 `1.77 ms` · p95 `2.48 ms` · p99 **`2.78 ms`** | `< 100 ms` |
| **Latencia `GET /v1/search`** *(200 reqs)* | p50 `2.69 ms` · p95 `3.86 ms` · p99 **`5.88 ms`** | p50 `2.68 ms` · p95 `4.30 ms` · p99 **`5.17 ms`** | `< 50 ms` |
| **Latencia *fold-in* (`review.stored`)** | p50 `0.63 ms` · p95 **`1.23 ms`** | p50 `3.39 ms` · p95 `11.72 ms` | — |
| **RAM (RSS)** | **`259.3 MB`** en régimen · `638.8 MB` pico | `708.84 MB` pico (`ru_maxrss`) | — |

*\*Medición en contenedor realizada dentro de Docker Desktop / WSL2 con el resto del stack levantado en paralelo (la contención de CPU afecta los loops de entrenamiento y fold-in, manteniendo las latencias HTTP en 2–5 ms).*

---

## Cómo probarlo localmente (modo standalone, sin `catalog-api` ni RabbitMQ)

### Con `uv` (recomendado, Python 3.13)
```cmd
cd recommender
uv sync --frozen
set LOCAL_DEV_MODE=true
set LOCAL_DATA_DIR=..\dataset\dataset
set MODEL_DIR=.\.local_model
uv run --frozen python -m app
```

### En PowerShell (con entorno `.venv` local existente)
```powershell
cd recommender
$env:LOCAL_DEV_MODE="true"
$env:LOCAL_DATA_DIR="..\dataset\dataset"
$env:MODEL_DIR=".\.local_model"
.\.venv\Scripts\python.exe -m app
```

### Endpoints para probar en el navegador
- Swagger UI interactivo: `http://127.0.0.1:8000/docs`
- Healthcheck: `http://127.0.0.1:8000/health`
- Recomendadas para un usuario con historial: `http://127.0.0.1:8000/v1/users/usr_0001/recommendations?limit=10`
- Fallback para usuario sin historial: `http://127.0.0.1:8000/v1/users/usr_9999/recommendations?limit=5`
- Películas similares: `http://127.0.0.1:8000/v1/movies/573a13a4f29313caabd10527/similar?limit=10`
- Búsqueda híbrida: `http://127.0.0.1:8000/v1/search?q=space+dream&genre=Sci-Fi&limit=8`

### Tests y benchmark
```cmd
cd recommender
uv run --frozen pytest -v
set LOCAL_DATA_DIR=..\dataset\dataset
uv run --frozen python benchmark.py
```
