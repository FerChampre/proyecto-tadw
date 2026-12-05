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
├── Dockerfile                    # Imagen python:3.12-slim (sin gcc), puerto 8000 y HEALTHCHECK HTTP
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
│   │   ├── routes.py             # Endpoints GET /health, /v1/users/{user_id}/recommendations y /v1/movies/{movie_id}/similar
│   │   ├── schemas.py            # Modelos Pydantic de respuesta
│   │   └── errors.py             # Manejo unificado de errores {"error": {"code", "message", "details"}} (convierte 422 -> 400)
│   ├── data/
│   │   ├── validation.py         # Parsing y validación defensiva (acepta NDJSON canónico o Extended JSON crudo)
│   │   ├── catalog_client.py     # Cliente streaming NDJSON hacia catalog-api con timeout y backoff exponencial
│   │   └── local_loader.py       # Loader local desde .ndjson o .json.gz para LOCAL_DEV_MODE=true y benchmark
│   ├── engine/
│   │   ├── baseline.py           # Rating ponderado de IMDb (WR) normalizado y ranking popular_fallback
│   │   ├── content_model.py      # Metadata soup + TF-IDF ponderado multi-campo + Top-50 por lotes + re-ranking IMDb
│   │   ├── collaborative_model.py# ALS explícito regularizado con sesgos (NumPy + SciPy), inferencia vectorizada y fold-in
│   │   ├── hybrid.py             # Orquestador thread-safe en memoria (recomendaciones, similares, umbral cold start, apply_review)
│   │   └── storage.py            # Guardado atómico (*.tmp + fsync + os.replace), carga rápida y replay de online_reviews.ndjson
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
   - La predicción sobre todo el catálogo se resuelve con un único producto matricial BLAS (`mu + bu[u] + bi + Q @ pu[u]`) combinado con el baseline de IMDb y excluyendo las películas ya calificadas por el usuario.
   - **Cold start de usuario:** si el usuario tiene menos de `MIN_USER_RATINGS` reseñas (por defecto `5`), responde `strategy: "popular_fallback"` usando el orden de rating ponderado de IMDb (siempre excluyendo sus películas vistas).
   - **Actualización incremental (`review.stored`):** al persistirse una nueva reseña en `catalog-api`, `recommender` actualiza de forma idempotente (por `date`) el historial del usuario, persiste la actualización en `online_reviews.ndjson` para mantener la exclusión y el *fold-in* tras un *Warm Start*, y recalcula su vector `(bu_u, pu_u)` en `< 1 ms`.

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

### Tests y benchmark
```cmd
cd recommender
.venv\Scripts\python.exe -m pytest -v
set LOCAL_DATA_DIR=..\dataset\dataset
.venv\Scripts\python.exe benchmark.py
```
