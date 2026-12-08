# Microservicio `recommender` — DCIC-Flix26

Motor de recomendaciones híbrido de baja latencia (`< 100 ms`) para **DCIC-Flix26**.

- **Puerto interno:** `8000` (ver `docker-compose.yml` y `docs/contratos/03-convenciones.md`).
- **Red Docker:** `app_net` (red interna; **no accede a MongoDB** ni a internet).
- **Volumen persistente:** `/data/model` (para *Warm Start* inmediato en reinicios).
- **Fuentes de datos:** en producción consume `GET /v1/export/movies` y `GET /v1/export/ratings` (NDJSON) desde `catalog-api` al ver `curation_finished` en el stream `system.state`. En desarrollo soporta `LOCAL_DEV_MODE=true` leyendo archivos locales.

---

## Estructura de archivos y responsabilidad de cada componente

```text
recommender/
├── Dockerfile                    # Imagen python:3.12-slim (sin gcc, usuario no-root appuser uid 10001), puerto 8000 y HEALTHCHECK HTTP
├── pyproject.toml                # Configuración de pytest (pythonpath, asyncio_mode=auto)
├── requirements.txt              # Dependencias de producción (FastAPI, Uvicorn, httpx, aio-pika, NumPy, SciPy, scikit-learn)
├── requirements-dev.txt          # Dependencias de desarrollo/test (pytest, pytest-asyncio)
├── .dockerignore                 # Excluye .venv, __pycache__, tests/ y benchmark.py de la imagen final
├── .gitignore                    # Ignora .venv, __pycache__, .pytest_cache y archivos temporales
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

1. **"Películas similares" (`GET /v1/movies/{movie_id}/similar?limit=`):**
   - Vectoriza con **TF-IDF** ponderado (`genres`, `directors`, `cast`, `writers`, `title + plot`, `type`, década, `languages`, `countries`).
   - En el arranque calcula similitud coseno por lotes (`batch_size=1024`), selecciona Top-120 candidatos y reordena combinando similitud coseno (`0.85`) + calidad IMDb ponderada (`0.15`, acotada por similitud mínima).
   - Almacena en RAM y disco únicamente el **Top-50** por película (`int32` + `float32`). En runtime responde en O(1).
2. **"Recomendadas para vos" (`GET /v1/users/{user_id}/recommendations?limit=`):**
   - **ALS explícito regularizado con sesgos (`r_hat = mu + bu + bi + pu @ qi`)** entrenado estrictamente sobre los ratings observados (`1..5`), usando NumPy + SciPy.
   - Al terminar el entrenamiento (o al cargar el modelo en *Warm Start*), se precomputa el **Top-50** personalizado por usuario elegible mediante producto matricial BLAS por lotes (`mu + bu + bi + P @ Q.T`) combinado con el baseline de IMDb (`85/15`) y excluyendo películas ya calificadas. En runtime responde en **O(1)** directo desde caché sin multiplicar matrices contra el catálogo.
   - **Cold start de usuario:** si el usuario tiene menos de `MIN_USER_RATINGS` reseñas (por defecto `5`), responde `strategy: "popular_fallback"` usando el orden de rating ponderado de IMDb (siempre excluyendo sus películas vistas).
   - **Actualización incremental (`review.stored`):** al persistirse una nueva reseña en `catalog-api`, `recommender` persiste el delta en `online_reviews.ndjson` antes de confirmar en RAM y hacer `ACK`, actualiza de forma idempotente (por `date`) el historial del usuario, recalcula su vector `(bu_u, pu_u)` con *fold-in* analítico y refresca su Top-50 en caché en `~0.6–1.2 ms`.
3. **Búsqueda en memoria para `chatbot` (`GET /v1/search?q=&genre=&year_from=&year_to=&limit=`):**
   - Usa `SearchIndex` (matriz **CSC** TF-IDF L2-normalizada de hasta 50.000 términos sobre título, géneros, directores, reparto, guionistas y sinopsis, persistida en el artefacto `v2` sin `pickle`).
   - Filtra *stopwords* inglesas en queries de lenguaje natural (preservando títulos compuestos solo de *stopwords* como `"Up"` o `"It"`), aplica máscaras por género (catálogo cerrado de 25 géneros) y rango de años (`1870..2100`), y combina relevancia textual (`85 %`) + IMDb WR (`15 %`).

---

## Métricas reales medidas (`benchmark.py` sobre `19.842` películas y `58.101` reseñas)

| Métrica | Resultado medido | Objetivo |
| :--- | :--- | :--- |
| **RMSE (split 80/20 ALS)** | **`0.8242`** *(baseline media global: `0.8829`)* | `< 1.0` |
| **Cold Start total** | **`23.45 s`** *(carga `2.04 s` + fit `21.06 s` + save `0.35 s`)* | Solo primer arranque |
| **Warm Start (carga + cache Top-50)** | **`1.51 s`** *(artefacto `v2`: `18.75 MB`)* | Pocos segundos |
| **RAM (RSS)** | **`259.3 MB`** en régimen · **`638.8 MB`** pico | — |
| **Latencia `/v1/users/{id}/recommendations`** | p50: `2.40 ms` · p95: `3.53 ms` · p99: **`4.10 ms`** | `< 100 ms` |
| **Latencia `/v1/movies/{id}/similar`** | p50: `2.69 ms` · p95: `3.74 ms` · p99: **`4.05 ms`** | `< 100 ms` |
| **Latencia `/v1/search`** | p50: `2.69 ms` · p95: `3.86 ms` · p99: **`5.88 ms`** | `< 50 ms` |
| **Latencia *fold-in* (`review.stored`)** | p50: `0.63 ms` · p95: **`1.23 ms`** | `< 5 ms` |

---

## Cómo probarlo localmente (modo standalone, sin `catalog-api` ni RabbitMQ)

### En Windows CMD
```cmd
cd recommender
set LOCAL_DEV_MODE=true
set LOCAL_DATA_DIR=..\dataset\dataset
set MODEL_DIR=.\.local_model
.venv\Scripts\python.exe -m app
```

### En PowerShell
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
.venv\Scripts\python.exe -m pytest -v
set LOCAL_DATA_DIR=..\dataset\dataset
.venv\Scripts\python.exe benchmark.py
```
