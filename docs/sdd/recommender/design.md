# Design

## Context

`recommender` es el motor de recomendaciones interno de **DCIC-Flix26** (ver `proposal.md` y `spec.md`). Corre en el puerto `8000` dentro de la red interna `app_net` con volumen persistente `/data/model`. Recibe el catálogo curado exclusivamente vía HTTP desde `catalog-api` (`GET /v1/export/movies` y `GET /v1/export/ratings`) y coordina su estado a través de RabbitMQ (`system.state` y cola `recommender.review-updates`).

Restricciones técnicas del entorno:
- No accede a MongoDB ni a `data_net` ni a internet (`egress_net`), ni dispone de GPU.
- La latencia de respuesta HTTP exigida por contrato es **`< 100 ms`** por petición.
- La topología AMQP ya existe en `rabbitmq/definitions.json`; ningún servicio debe declararla ni alterarla.
- En *Cold Start* se esperan ~20.000 películas y ~61.000 reseñas (~58.101 válidas tras filtrar huérfanas/anónimas/duplicados), con ~2.000 usuarios (~0,15 % de densidad en la matriz usuario × película).

## Goals / Non-Goals

**Goals:**
- Servir `/v1/users/{user_id}/recommendations` y `/v1/movies/{movie_id}/similar` en `< 10 ms` en régimen desde RAM.
- Resolver tanto el *cold start* de películas nuevas (por contenido) como el de usuarios con pocas o nulas reseñas (`popular_fallback`).
- Mantener la calidad predictiva (`RMSE < 1.0` en split 80/20 de ALS) y evitar que reinicios reentrenen desde cero (*Warm Start* rápido desde `/data/model`).
- Actualizar preferencias de usuario en tiempo real ante `review.stored` sin bloquear ni perder deltas en disco.

**Non-Goals:**
- No utiliza LLMs, Transformers ni GNNs pesados que requieran GPU o agreguen GB/segundos por petición.
- No utiliza `pickle` ni formatos arbitrarios inseguros al persistir el modelo en `/data/model`.
- No hidrata resúmenes completos de películas (`MovieSummary`): devuelve únicamente `{movie_id, score}` según contrato (`backend` hidrata desde `catalog-api`).

## Decisions

### 1. Enfoque híbrido en memoria RAM y justificación frente a alternativas
- **¿Por qué un modelo híbrido y no un único enfoque?** Con ~61.000 reseñas sobre ~20.000 películas y 2.000 usuarios (~0,15 % de densidad), el filtrado colaborativo puro sufre *cold start* en películas sin reseñas y usuarios nuevos, mientras que el filtrado basado en contenido puro genera burbuja de filtro e ignora la calidad percibida. Combinar contenido + colaborativo explícito + baseline ponderado de IMDb cubre las debilidades de ambos.
- **¿Por qué ML clásico en RAM en lugar de redes neuronales o LLM?** El contrato exige `< 100 ms` y aislamiento en `app_net` sin GPU ni internet; Transformers/GNN/LLM sumarían varios GB a la imagen y segundos de latencia por pedido.
- **¿Por qué ALS explícito en NumPy/SciPy en lugar de `scikit-surprise` o `TruncatedSVD`?**
  - Frente a `TruncatedSVD`: rellena las películas no vistas con `0`, sesgando predicciones sobre ratings explícitos `1..5`; ALS explícito optimiza exclusivamente sobre entradas observadas.
  - Frente a `scikit-surprise`: evita compilar extensiones C (`gcc`/`build-essential`) y fijar `numpy<2`, habilita inferencia matricial BLAS directa en NumPy y permite *fold-in* analítico en milisegundos ante nuevos votos.

### 2. Estructura modular en `recommender/app/`
- **Decisión:**
  - `app/__main__.py` y `app/logging_config.py`: configura formato JSON (`ts`, `level`, `service: "recommender"`, `msg`) tanto para loggers propios como para `uvicorn.access` / `uvicorn.error`.
  - `app/main.py`: factory `create_app()` y `lifespan` de FastAPI que inicia y detiene limpiamente `RecommenderCoordinator`.
  - `app/config.py`: `Settings.from_env()` con parsing estricto y defaults compatibles con Compose.
  - `app/data/`: `CatalogClient` (streaming NDJSON con retry/backoff acotado), `local_loader.py` (`LOCAL_DEV_MODE`) y `validation.py` (`OBJECT_ID_RE`, parsing defensivo canónico o Extended JSON, deduplicación por timestamp más reciente).
  - `app/engine/`: `baseline.py` (IMDb Weighted Rating $\text{WR} = \frac{v}{v+m}R + \frac{m}{v+m}C$), `content_model.py` (TF-IDF multi-campo), `collaborative_model.py` (ALS explícito con sesgos + `fold_in_user`), `hybrid.py` (orquestador thread-safe con `RLock`), `storage.py` (guardado atómico + `online_reviews.ndjson`).
  - `app/messaging/`: `state_machine.py` (`RecommenderCoordinator`), `rabbitmq.py` (`SystemStateClient` con confirms al publicar `indexed`) y `review_consumer.py` (`ReviewUpdatesConsumer` sobre `recommender.review-updates`).
  - `app/api/`: `routes.py`, `schemas.py`, `errors.py` (convierte errores 422 de validación FastAPI/Pydantic al sobre estándar `400 invalid_request`).

### 3. Similitud de contenido por lotes y Top-50 precomputado
- **Decisión:** Construir una matriz TF-IDF esparsa ponderada sobre `genres`, `directors`, `cast`, `writers`, `title + plot`, `type`, década, `languages` y `countries`; calcular similitud coseno por lotes (`batch_size=1024`, evitando materializar una matriz densa de ~20k × 20k ≈ 3,2 GB), tomar Top-120 candidatos y reordenar con `0.85 * sim + 0.15 * wr_norm * gate` (con umbral mínimo de similitud), persistiendo únicamente el Top-50 (`int32` + `float32`).
- **Justificación:** Mantiene el pico de RAM acotado y resuelve `/v1/movies/{id}/similar` en O(1).

### 4. ALS explícito regularizado, *Cold Start* y *Fold-in* incremental
- **Decisión:** Entrenar $\hat{r}_{ui} = \mu + b_u + b_i + p_u^\top q_i$ (`24` factores, `12` iteraciones, regularización y damping sobre sesgos y factores latentes) estrictamente sobre ratings observados. Para usuarios con `< MIN_USER_RATINGS` (`5`), devolver `strategy: "popular_fallback"` ordenado por IMDb WR excluyendo películas vistas. Ante `review.stored`, recalcular únicamente `(bu_u, pu_u)` con *fold-in* analítico (*ridge regression*) manteniendo fijos los factores de ítems.
- **Justificación:** Preserva calidad (`RMSE ~0.8242` vs `0.8829` baseline global) y actualiza recomendaciones en tiempo real sin reentrenar todo el catálogo.

### 5. Persistencia atómica sin `pickle` y resiliencia Cold/Warm Start
- **Decisión:** Persistir artefactos en `/data/model` mediante archivos temporales `.tmp` + `flush()` + `os.fsync()` + `os.replace()`, escribiendo `manifest.json` al final (usando `model_arrays.npz` con `allow_pickle=False` y `model_meta.json`). Si el artefacto en disco está corrupto o incompleto en *Warm Start*, capturar el fallo, loguear advertencia y degradar automáticamente a entrenamiento completo (*Cold Start*).
- **Justificación:** Evita lecturas parciales tras reinicios abruptos y elimina riesgos de deserialización insegura (`pickle`).

## Risks / Trade-offs

- **[Artefacto ausente o corrupto en `/data/model`]** → `has_valid_model` y `load_model` validan integridad; si falla, el coordinador re-exporta desde `catalog-api` y reentrena sin bloquear el servicio con error permanente.
- **[Mensajes malformados en `recommender.review-updates`]** → `parse_review_stored_message` exige `schema_version == 1`, formato válido de `movie_id`/`user_id`, `rating` entero `1..5` y `date` obligatorio; los inválidos se rechazan con `reject(requeue=False)` hacia la DLQ.
- **[Contención en runtime Python dentro del event loop]** → Revisado y optimizado en el Cambio 01 pasando los handlers HTTP a funciones síncronas (`def`) y precomputando Top-50 por usuario.
