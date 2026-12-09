# DCIC-Flix26

Plataforma web de catálogo cinematográfico construida con microservicios y orquestada con Docker Compose. Incluye un agente de curación de datos con LLM, un motor de recomendaciones híbrido de baja latencia, ingesta asincrónica de reseñas con RabbitMQ, una ruta de auditoría (`/audit`), traducción dinámica al español y un asistente cinéfilo conversacional.

Proyecto final de **Tópicos Avanzados de Desarrollo Web 2026**: Departamento de Ciencias e Ingeniería de la Computación (DCIC), Universidad Nacional del Sur.

**Integrantes:** Germán Schnaider · Laureano Gandrup · Fernando Champredonde Brandan

## Índice

1. [Cómo ejecutarlo](#1-cómo-ejecutarlo)
2. [Arquitectura](#2-arquitectura)
3. [Redes y seguridad](#3-redes-y-seguridad)
4. [Ciclo de vida: cold start y warm start](#4-ciclo-de-vida-cold-start-y-warm-start)
5. [Agente de limpieza y uso del LLM](#5-agente-de-limpieza-y-uso-del-llm)
6. [Auditoría en `/audit`](#6-auditoría-en-audit)
7. [Motor de recomendaciones](#7-motor-de-recomendaciones)
8. [Ingesta asincrónica de reseñas](#8-ingesta-asincrónica-de-reseñas)
9. [Frontend y funciones con LLM](#9-frontend-y-funciones-con-llm)
10. [Estructura del repositorio y documentación](#10-estructura-del-repositorio-y-documentación)
11. [Tests](#11-tests)

---

## 1. Cómo ejecutarlo

```bash
docker compose up --build
```

| | URL |
|---|---|
| Aplicación | <http://localhost:8080> |
| Auditoría de la curación | <http://localhost:8080/audit> |

No hace falta `.env` ni ningún paso manual:

- Mongo carga el dataset con el script de la cátedra (`dataset/dataset/mongo-init.sh`).
- RabbitMQ crea exchanges, colas, el stream de estado y el usuario de la aplicación desde `rabbitmq/definitions.json`.
- El modelo de lenguaje local se descarga durante el build de la imagen de `ollama`.

**Requisitos:** Docker Engine con Compose v2. Hace falta internet solo durante el build, para bajar las imágenes y el modelo `qwen2.5:0.5b` (unos 400 MB). Al ejecutarse, el sistema funciona sin salida a internet y solo con CPU.

### Qué esperar en cada arranque

| Arranque | Qué pasa | Duración |
|---|---|---|
| **Cold start** (primer `up`, volúmenes vacíos) | Mongo carga el dataset y el `sanitizer` lo cura, imputando con el LLM unas 2.100 notas. Después el `recommender` entrena. Durante todo el proceso se puede navegar el catálogo: un banner informa el estado, y los votos, las recomendaciones y el chat se habilitan a medida que corresponde (§4). | Curación: unos **10 min** en la máquina del equipo (8 núcleos) y unos 13 min con 4 núcleos. Entrenamiento: unos 11 s. |
| **Warm start** (`up` con volúmenes) | El `sanitizer` encuentra la marca de curación y termina. El `recommender` carga su modelo del volumen. | Segundos. Todo queda habilitado desde el inicio. |

> Que `docker compose ps` muestre el `sanitizer` como `exited (0)` es lo esperado: es un worker que termina cuando completa la curación, o enseguida en un warm start.

Para volver a un cold start desde cero:

```bash
docker compose down -v && docker compose up --build
```

### Opciones

Ninguna es necesaria. Las variables se pasan desde el shell o en un `.env` (ver `.env.example`).

| Variable o archivo | Efecto |
|---|---|
| `SANITIZER_GEMINI_API_KEY=<key>` | Activa Gemini (`gemini-3.5-flash-lite`) como modelo principal para la imputación de notas y el chat, con Ollama de respaldo automático. Tiene límites de 500 pedidos por día y 15 por minuto. Sin la clave, todo corre en local. |
| `LLM_MODEL=<modelo>` | Usa otro modelo de Ollama, por ejemplo `gemma3:1b`. Se descarga en el build. |
| `LLM_PROVIDER=fake` | El adaptador responde de forma determinista, sin LLM. Sirve para desarrollar. |
| `LLM_EGRESS_INTERNAL=true` | Corta la única salida a internet (`egress_net`) y deja el stack totalmente offline. |
| `docker-compose.gpu.yml` | GPU NVIDIA opcional para Ollama: `docker compose -f docker-compose.yml -f docker-compose.gpu.yml up --build`. Requiere el NVIDIA Container Toolkit. |

---

## 2. Arquitectura

<!-- TODO: reemplazar la ruta por la del diagrama exportado de diagrams.net (PDF o SVG). -->
> **Diagrama de arquitectura completo:** [`docs/diagrama-arquitectura.pdf`](docs/diagrama-arquitectura.pdf)

Los servicios se separaron según quién es dueño de cada dato y qué patrón de carga tiene, no según quién los consume. Cada colección de Mongo tiene un único escritor en cada momento. Como cada servicio elige su lenguaje, no hay código compartido: todo acuerdo entre servicios está escrito en los contratos de [`docs/contratos/`](docs/contratos/).

| Servicio | Tecnología | Responsabilidad | Acceso a Mongo |
|---|---|---|---|
| `frontend` | React 19, Vite, Tailwind, servido con nginx | SPA y proxy de `/api/*` hacia el backend. Es el **único servicio con puerto publicado** (8080). | No |
| `backend` | Go 1.24 | Gateway (BFF). Arma las respuestas, habilita funciones según el estado del sistema y publica las reseñas en RabbitMQ. | No |
| `catalog-api` | Go 1.24 | Lecturas del catálogo (tolerantes durante el cold start), consumidor de reseñas y exportación NDJSON para el recomendador. | Lee `movies` y `reviews`; escribe solo `reviews` |
| `sanitizer` | Python 3.13 | Worker de curación del cold start (fases F1–F9). | Lee y escribe `movies`, `reviews` y `curation` |
| `llm-adapter` | Go 1.24 | Único componente que conoce el LLM: inferencia de notas, traducción y chat. | No |
| `ollama` | Ollama 0.40 + `qwen2.5:0.5b` | Sirve el modelo local, que viene dentro de la imagen. | No |
| `recommender` | Python 3.13: FastAPI, NumPy, SciPy, scikit-learn | Motor híbrido en memoria. Entrena con la exportación de `catalog-api`. | No |
| `auditor` | Go 1.24 | Consume los registros de auditoría y los sirve a `/audit`. | Lee y escribe `audit_records` |
| `translator` | Go 1.24 + SQLite | Traducción dinámica con caché persistente. | No |
| `chatbot` | Go 1.24 | Asistente cinéfilo RAG. | No |
| `mongo` | `mongo:8.0` (imagen oficial) | Base de datos. | — |
| `rabbitmq` | `rabbitmq:4` (imagen oficial) | Broker: colas quorum y stream de estado. | — |

### Comunicación entre servicios

Línea continua: HTTP/JSON. Línea punteada: mensajes de RabbitMQ.

```mermaid
flowchart LR
    frontend -->|"/api"| backend
    backend --> catalog[catalog-api]
    backend --> recommender
    backend --> auditor
    backend --> translator
    backend --> chatbot
    chatbot --> catalog
    chatbot --> recommender
    chatbot --> llm[llm-adapter]
    translator --> llm
    sanitizer --> llm
    recommender -->|"export NDJSON"| catalog
    llm --> ollama
    llm -.->|"opcional"| gemini([Gemini API])

    backend -.->|"review.submitted"| catalog
    catalog -.->|"review.stored"| recommender
    sanitizer -.->|"curation.change_applied"| auditor
    sanitizer -.->|"estado"| state[("stream system.state")]
    recommender -.->|"estado"| state
    state -.-> backend
    state -.-> catalog
    state -.-> recommender

    catalog --- mongo[(mongo)]
    sanitizer --- mongo
    auditor --- mongo
```

- **Consultas** (quien llama necesita la respuesta en el momento): **HTTP**. Todos los servicios HTTP escuchan en el puerto 8000 y exponen `GET /health`.
- **Comandos y eventos** (no se espera respuesta, o los consumidores no se conocen): **RabbitMQ**. No se hace RPC sobre el broker.

| Exchange → cola | Mensaje | Productor → consumidor |
|---|---|---|
| `reviews` → `catalog-api.review-ingest` (quorum) | `review.submitted` | `backend` → `catalog-api` |
| `reviews` → `recommender.review-updates` (quorum) | `review.stored` | `catalog-api` → `recommender` |
| `curation` → `auditor.curation-changes` (quorum) | `curation.change_applied` | `sanitizer` → `auditor` |
| *(default)* → `system.state` (**stream**) | estado del sistema | `sanitizer`, `recommender` → `backend`, `catalog-api`, `recommender` |

Toda la topología se declara en `rabbitmq/definitions.json` y el broker la carga al arrancar: ningún servicio declara ni modifica colas. Detalle en [`04-mensajes.md`](docs/contratos/04-mensajes.md).

---

## 3. Redes y seguridad

El diagrama completo está en el archivo citado en la [§2](#2-arquitectura). Este muestra qué servicio está en qué red:

```mermaid
flowchart LR
    browser([Navegador]) -->|"localhost:8080"| frontend

    FN{{frontend_net}}
    AN{{"app_net (interna)"}}
    DN{{"data_net (interna)"}}
    LN{{"llm_net (interna)"}}
    EN{{"egress_net (opcional)"}}

    frontend --- FN
    backend --- FN
    backend --- AN
    catalog[catalog-api] --- AN
    catalog --- DN
    sanitizer --- AN
    sanitizer --- DN
    auditor --- AN
    auditor --- DN
    recommender --- AN
    translator --- AN
    chatbot --- AN
    rabbitmq --- AN
    llm[llm-adapter] --- AN
    llm --- LN
    llm --- EN
    ollama --- LN
    mongo[(mongo)] --- DN
    EN -.-> gemini([Gemini API])
```

| Red | Servicios | Interna | Justificación |
|---|---|---|---|
| `frontend_net` | `frontend`, `backend` | No | Docker no permite publicar puertos desde una red interna. Es la única red del frontend. |
| `app_net` | `backend`, `catalog-api`, `recommender`, `auditor`, `translator`, `chatbot`, `sanitizer`, `llm-adapter`, `rabbitmq` | Sí | Tráfico entre servicios y acceso al broker. |
| `data_net` | `mongo`, `catalog-api`, `sanitizer`, `auditor` | Sí | Solo los tres servicios dueños de datos llegan a Mongo. |
| `llm_net` | `llm-adapter`, `ollama` | Sí | Solo el adaptador conoce el modelo. Ollama no tiene salida a internet. |
| `egress_net` | `llm-adapter` | Opcional | Única salida a internet, usada solo para Gemini si hay clave. Con `LLM_EGRESS_INTERNAL=true` queda interna. |

- **El frontend no puede llegar a Mongo, ni siquiera resolver su nombre.** Está únicamente en `frontend_net`, y `mongo` está únicamente en `data_net`. Todo acceso a datos pasa por `backend` → `catalog-api` / `auditor`. Para comprobarlo con el sistema levantado:

  ```bash
  docker compose exec frontend getent hosts mongo       # no resuelve
  docker compose exec frontend nc -z -w 2 mongo 27017   # no conecta
  ```

  El test de sistema `frontend/tests/system/isolation.test.ts` verifica lo mismo y prueba además la conexión TCP directa a la IP de Mongo.
- **Un solo puerto expuesto.** nginx reenvía `/api/*` al backend sin reescribir la ruta. El navegador habla con un único origen, así que no hace falta CORS y el backend no queda expuesto.
- **Mínimo privilegio en el acceso a datos.** El `recommender` no lee Mongo: consume la exportación versionada de `catalog-api` (`/v1/export/...`), así que no depende del esquema físico y queda fuera de `data_net`. El `chatbot` y el `translator` tampoco acceden a la base.
- **Credenciales.** Mongo corre sin autenticación para no modificar el script de la cátedra: el aislamiento lo da `data_net`. Crear usuarios con mínimo privilegio queda pendiente. El usuario de RabbitMQ es una credencial de desarrollo, alcanzable solo desde `app_net`.

---

## 4. Ciclo de vida: cold start y warm start

El estado del sistema vive en el **stream `system.state` de RabbitMQ**. A diferencia de una cola, leer un stream no borra los mensajes. `backend`, `catalog-api` y `recommender` lo leen desde el primer mensaje y siguen suscritos: el estado es el último mensaje recibido. Cada servicio reacciona al estado actual con acciones idempotentes, así que no importa el orden en que arranquen.

```mermaid
stateDiagram-v2
    [*] --> initializing
    initializing --> curation_started : sanitizer
    curation_started --> curation_finished : sanitizer
    curation_finished --> indexed : recommender
```

| Funcionalidad | `initializing` / `curation_started` | `curation_finished` | `indexed` |
|---|---|---|---|
| Catálogo, fichas, reseñas previas y `/audit` | ✅ (lectura tolerante de datos sucios) | ✅ | ✅ |
| Votar y escribir reseñas | ❌ `503 not_ready` | ✅ | ✅ |
| Traducción al español | Se devuelve en inglés | ✅ | ✅ |
| Recomendaciones y chat cinéfilo | ❌ `503 not_ready` | ❌ `503 not_ready` | ✅ |

- **Cold start.** El `sanitizer` no encuentra la marca de curación (`curation` → `{_id: "current"}`) y publica `curation_started`. Después cura, publica `curation_finished`, espera la confirmación del broker y recién entonces guarda la marca. El `recommender` ve `curation_finished`, pide la exportación a `catalog-api`, entrena, guarda el modelo en su volumen y recién después publica `indexed`. Con esas dos reglas de orden nadie tiene que retroceder: si existe la marca, el anuncio ya salió, y si el estado es `indexed`, el modelo ya está guardado.
- **Warm start.** No se publica ningún mensaje: el stream ya termina en `indexed` y el frontend está habilitado desde el primer instante. Mientras el `recommender` carga su modelo (0,45 s medidos, §7), el backend responde `503 dependency_unavailable` y el frontend muestra las recomendaciones como "cargando".
- **Frontend.** Consulta `GET /api/status` cada 3 s hasta llegar a `indexed` y después cada 30 s. Muestra un banner con el estado y desbloquea las secciones sin recargar la página.
- **No hay estado de error.** Cada llamada a una dependencia tiene timeout y se reintenta dentro del proceso con backoff exponencial con tope. Por ejemplo, si el LLM no responde, el estado sigue en `curation_started` hasta que vuelva. Se reintenta dentro del proceso en vez de reiniciar el contenedor para no perder el trabajo hecho.
- **Persistencia.** Hay volúmenes para Mongo, RabbitMQ (con `hostname: rabbitmq` fijo; sin él, cada contenedor nuevo arrancaría con el stream vacío), el modelo del recomendador y la caché del traductor.

**Limitaciones conocidas.** Borrar **un solo** volumen (sobre todo `mongo_data`) o cortar el cold start **mientras corre la curación** deja el sistema en un estado que no se garantiza recuperar. En los dos casos la solución es `docker compose down -v`. Sí se cubren los reinicios de contenedores y un cold start interrumpido después de la curación, por ejemplo durante el entrenamiento.

Detalle en [`02-maquina-de-estados.md`](docs/contratos/02-maquina-de-estados.md).

---

## 5. Agente de limpieza y uso del LLM

El agente se reparte en tres servicios: el **`sanitizer`** diagnostica, decide y escribe en Mongo; el **`llm-adapter`** resuelve las ambigüedades semánticas; el **`auditor`** registra cada cambio.

### Fases de la curación

El orden de las fases importa: primero van las eliminaciones, para no gastar llamadas al LLM en reseñas que después se borran ni normalizar documentos que se eliminan.

| Fase | Anomalía | Qué hace | Categoría de auditoría (registros) |
|---|---|---|---|
| F1 | Reseñas anónimas (`usr_0000`, `""`) o de usuarios fuera de `usr_0001`–`usr_2000` | Las elimina | `anonymous_review` (459) |
| F2 | Películas sin título y sin ninguna copia que lo tenga | Las elimina | `missing_title` (0) |
| F3 | Reseñas huérfanas (`movie_id` inexistente) | Las elimina | `orphan_review` (350) |
| F4 | Votos duplicados de un usuario sobre la misma película, agrupando por la película canónica | Conserva la reseña más reciente. Si hay empate, prefiere la de rating válido, después la de comentario no basura y por último la de mayor `_id`. | `duplicate_vote` (472) |
| F5 | `rating` nulo (928) o fuera de 1–5 (1.211: `10`, `-1`, `999`, `100`, `0`, `6`) | **Pide la nota al LLM** según el texto del comentario. No reescala los valores fuera de rango. | `missing_rating`, `rating_out_of_range` (unas 2.100 imputaciones) |
| F6 | Películas duplicadas (mismo `imdb.id`, nunca por título: hay 23 homónimos reales) | La canónica es la de menor `_id`. Completa sus campos vacíos desde las copias, le reasigna las reseñas de las copias y elimina las copias. | `duplicate_movie` (705 `merged`, 2.286 `reassigned`) |
| F7 | Título con espacios espurios; años como string (`"2015è"`) o negativos; duración como `"120 min"`, `"1h 30m"` o negativa; géneros como `"Action, Drama"`; `imdb.rating` y `imdb.votes` inválidos | Normaliza con las reglas de [`06-reglas-de-curacion.md`](docs/contratos/06-reglas-de-curacion.md) §2 | `title_whitespace` (396), `invalid_year` (499), `invalid_runtime` (324), `malformed_genres` (648), `invalid_imdb_rating` (2.215), `invalid_imdb_votes` (407) |
| F8 | `rating` como string; fechas en texto, en milisegundos o futuras; comentarios basura (`"..."`, `""`, `"none"`, `"test"` y otros 11 de una lista cerrada) | Convierte el rating a entero y las fechas a `ISODate` (si la fecha es irrecuperable, `null`, con el original en la auditoría). El comentario basura pasa a `null` y la nota se conserva. | `rating_wrong_type` (871), `invalid_date` (924), `spam_comment` (1.561) |
| F9 | — | Crea los índices únicos `reviews (user_id, movie_id)` y `movies (imdb.id)` y aplica un validador `$jsonSchema` con `validationLevel: "strict"`. Desde ahí Mongo rechaza cualquier escritura que no cumpla el modelo canónico. | — |

Los conteos son los que verifican los tests del `sanitizer` sobre el dataset completo: 14.246 registros en total. Cuentan **cambios aplicados**, no anomalías detectadas: lo que ya se eliminó en una fase anterior no se vuelve a normalizar. Cuántas notas se imputan y cuántas reseñas se eliminan en F5 depende de las respuestas del modelo.

**Las mismas reglas en dos lenguajes.** Durante el cold start, `catalog-api` (Go) sirve los datos sucios normalizándolos al vuelo con las mismas reglas que aplica el `sanitizer` (Python). Lo que no puede interpretar lo devuelve como `null`, nunca como error 500. Las reglas están escritas una sola vez en el contrato 06, y los dos servicios corren los mismos casos de [`normalization-test-cases.json`](docs/contratos/normalization-test-cases.json).

### Uso del LLM: imputación de notas

Unas 2.100 reseñas tienen un comentario detallado en inglés pero no tienen una nota válida. Eso no se puede resolver con reglas: el LLM deduce la nota entera de 1 a 5 a partir del texto.

- **El LLM se usa "como función", no como agente.** El `sanitizer` manda lotes de 20 reseñas (`LLM_BATCH_SIZE`). El adaptador los parte en llamadas de 5, con hasta 4 en paralelo, y pide una salida JSON con un esquema de orden fijo. Después valida cada resultado: la nota tiene que ser un entero de 1 a 5. El adaptador no decide nada sobre los datos: el `sanitizer` lee cada resultado, decide qué hacer y es el único que escribe en Mongo.
- **Modelo local `qwen2.5:0.5b`**, elegido con un benchmark sobre reseñas reales ([`BENCHMARK.md`](docs/sdd/llm-adapter/BENCHMARK.md)). Dio 0 % de salidas inválidas, 88,5 % de notas a ±1 de la real y 840 MiB de RAM. Como comparación, `gemma3:270m` dio 70,5 % a ±1, y los modelos de 1B tardaban el doble sin una mejora proporcional.
- **Justificación.** Con el modelo local, la justificación copiaba la reseña en el 75 % de los casos y ocupaba más de la mitad del tiempo de cada llamada. Por eso el modelo local devuelve solo la nota (85 % a ±1 en la muestra de control), y el registro de auditoría lleva un texto fijo que indica que la nota la infirió el modelo local. Para que la nota se pueda juzgar, `/audit` muestra junto a cada imputación el comentario que se le envió al modelo. Si se configura Gemini, devuelve además una justificación de una oración.
- **Gemini opcional.** Con `SANITIZER_GEMINI_API_KEY` es el modelo principal para la imputación y el chat, con límites diarios y por minuto. Si falla o se agota la cuota, el adaptador recurre a Ollama automáticamente. La traducción usa siempre el modelo local.
- **Errores.** Si el modelo devuelve una salida inválida para una reseña, el `sanitizer` la elimina: hace un solo intento por reseña y la eliminación queda auditada como `deleted`. Si en cambio el adaptador no está disponible (timeout o `503`), se reenvía el mismo lote, sin límite y sin eliminar nada, y el estado sigue en `curation_started`.
- **Memoria acotada.** Con `LLAMA_ARG_CACHE_RAM=0` en `ollama/Dockerfile` se evita que la caché de prompts de `llama-server` crezca unos 2,5 GB durante la curación.

### Garantías

- **Auditoría completa por construcción.** Para cada cambio, el `sanitizer` publica el registro `curation.change_applied`, espera la confirmación del broker y recién después aplica el cambio en Mongo. Así ningún cambio llega a la base sin su registro.
- **Sin registros duplicados.** El `record_id` es un UUID v5 calculado a partir de la colección, el documento, el campo y la categoría. El `auditor` lo usa como `_id`, así que un mensaje que llega dos veces no se duplica.
- **Integridad al final.** Los índices únicos y el validador de F9 impiden que una escritura posterior, incluso de un servicio con un bug, rompa el modelo canónico.
- **Sin escrituras innecesarias.** Los campos que el dataset no trae no se agregan, salvo `genres`, que pasa a `[]`. Así se evitan unas 70.000 escrituras que no corrigen nada y que taparían las métricas de `/audit`.

Especificación completa: [`docs/sdd/sanitizer/spec.md`](docs/sdd/sanitizer/spec.md) y [`docs/sdd/llm-adapter/spec.md`](docs/sdd/llm-adapter/spec.md).

---

## 6. Auditoría en `/audit`

**Funciona y se accede por URL directa: <http://localhost:8080/audit>.** Ninguna pantalla enlaza la ruta y la página lleva `<meta name="robots" content="noindex">`. Está disponible en todos los estados: durante la curación muestra el avance a medida que llegan los registros.

- **Métricas macro:** el total de registros y la cantidad por categoría y acción, por ejemplo películas deduplicadas, reseñas reasignadas, años normalizados, géneros corregidos, ratings de IMDb ajustados, comentarios basura limpiados, reseñas huérfanas eliminadas y notas imputadas por el LLM.
- **Explorador de registros:** se puede filtrar por categoría, acción, colección, origen (`rule` o `llm`) y ID de documento. Los filtros quedan en la URL, así que una búsqueda se puede compartir. Los resultados están paginados, con los más recientes primero, y cada registro se despliega para ver el **antes y el después**, la reseña que se le envió al LLM y la justificación. Las películas fusionadas enlazan a su película canónica.

Los datos los sirve el `auditor` (`GET /v1/summary` y `GET /v1/records`) a través del backend (`/api/audit/*`).

---

## 7. Motor de recomendaciones

El `recommender` es un motor **híbrido en memoria** que combina tres señales: contenido, filtrado colaborativo y calidad ponderada de IMDb. Todo lo costoso se calcula al entrenar; cada pedido HTTP es una lectura de resultados precomputados.

### Estrategia

1. **Películas similares (`/similar`): contenido con re-ranking por calidad.**
   - Arma una matriz **TF-IDF dispersa con varios campos ponderados**: géneros, directores, reparto, guionistas, título y sinopsis, tipo, década, idiomas y países.
   - Calcula la similitud coseno por lotes de 1.024 sobre la matriz dispersa, sin armar una matriz densa de 20.000 × 20.000 (unos 3,2 GB).
   - Toma los 120 candidatos más parecidos y los reordena con 85 % de similitud y 15 % del rating ponderado de IMDb. Así una película mal calificada no aparece arriba solo por tener una sinopsis parecida.
   - Guarda los **50 mejores por película** (`int32` + `float32`).
2. **Recomendadas para vos (`/recommendations`): filtrado colaborativo con baseline.**
   - Usa **ALS explícito regularizado con sesgos**: $\hat r_{ui} = \mu + b_u + b_i + p_u^\top q_i$, con 24 factores latentes y 12 iteraciones, entrenado solo con las notas observadas (1–5).
   - El puntaje final combina 85 % de la predicción del ALS con 15 % del rating ponderado de IMDb y **excluye las películas que el usuario ya calificó**.
   - Las **50 mejores por usuario** se precomputan con productos matriciales BLAS por lotes.
3. **Cold start de usuarios.** Con menos de 5 reseñas (`MIN_USER_RATINGS`), responde `strategy: "popular_fallback"`: las películas ordenadas por el **rating ponderado de IMDb**, $WR = \frac{v}{v+m}R + \frac{m}{v+m}C$, excluyendo las que el usuario ya vio. El frontend titula esa sección "Populares".
4. **Cold start de películas.** El modelo de contenido funciona aunque la película no tenga ninguna reseña.
5. **Actualización incremental.** Cuando `catalog-api` guarda una reseña nueva, publica `review.stored`. El recomendador la agrega a un log en disco (`online_reviews.ndjson`, con `fsync`) y recalcula solo el vector de ese usuario con **fold-in analítico**: una regresión ridge con los factores de las películas fijos, en menos de 1 ms. Después refresca su lista de 50 recomendaciones. El proceso es idempotente (gana la `date` más reciente) y el log se vuelve a aplicar al reiniciar.
6. **Búsqueda para el chatbot (`/v1/search`).** Un índice TF-IDF sobre título, géneros, personas y sinopsis, con filtros por género y rango de años. El puntaje combina 85 % de relevancia del texto y 15 % del rating ponderado de IMDb.

### Por qué este modelo

- **Híbrido y no un único enfoque.** Hay unas 58.000 reseñas válidas para 2.000 usuarios y casi 20.000 películas, una densidad de alrededor del 0,15 %. El filtrado colaborativo solo no sirve para películas sin reseñas ni para usuarios nuevos. El basado en contenido solo encierra al usuario en lo que ya vio e ignora la calidad. El baseline de IMDb cubre las dos debilidades.
- **ML clásico en RAM y no redes neuronales o LLM.** El objetivo es responder en menos de 100 ms, en una red interna sin GPU ni internet. Un modelo con transformers o llamadas a un LLM sumaría gigas a la imagen y segundos a cada pedido.
- **ALS propio con NumPy y SciPy, no `TruncatedSVD` ni `scikit-surprise`.** `TruncatedSVD` trata las películas no vistas como nota 0 y sesga las predicciones; ALS explícito optimiza solo sobre las notas observadas. `scikit-surprise` obliga a compilar extensiones C en la imagen y no permite el fold-in incremental.

### Latencia: menos de 100 ms

Durante un pedido HTTP no se entrena nada ni se calculan similitudes. El entrenamiento y la precomputación ocurren una sola vez, al recibir `curation_finished`. El modelo se guarda de forma atómica (archivo temporal, `fsync` y `os.replace`) **antes** de publicar `indexed`. En un warm start se carga del volumen sin reentrenar.

Medido con `recommender/benchmark.py` sobre el dataset completo (19.842 películas, 58.101 reseñas válidas, 2.000 usuarios), en un AMD Ryzen 7 7435HS. Las latencias corresponden a 200 pedidos HTTP por endpoint, servidos dentro del mismo proceso, sin pasar por la red de Docker.

| Métrica | Resultado | Objetivo |
|---|---|---|
| RMSE del ALS (split aleatorio 80/20) | **0,824** (baseline de media global: 0,883) | < 1,0 |
| `GET /v1/users/{id}/recommendations` | p50 0,43 ms · p95 0,60 ms · p99 **0,98 ms** | < 100 ms |
| `GET /v1/movies/{id}/similar` | p50 0,43 ms · p95 0,72 ms · p99 **1,06 ms** | < 100 ms |
| `GET /v1/search` | p50 0,59 ms · p95 0,91 ms · p99 **1,62 ms** | < 100 ms |
| Fold-in de una reseña nueva | p50 0,24 ms · p95 0,27 ms | < 1 ms |
| Entrenamiento completo (carga, TF-IDF, ALS y guardado) | 11,2 s | Solo en el cold start |
| Warm start (carga desde el volumen) | 0,45 s | Pocos segundos |
| Artefacto en disco / memoria del proceso | 18,8 MB / 733 MB | — |

```bash
cd recommender && LOCAL_DATA_DIR=../dataset/dataset uv run python benchmark.py
```

---

## 8. Ingesta asincrónica de reseñas

El voto y el comentario se envían en una sola acción y nunca se escriben en Mongo de forma síncrona:

1. El frontend envía `POST /api/movies/{id}/reviews` con `{ user_id, rating, comment }`.
2. El `backend` valida los datos: que el usuario esté en la lista, que la nota sea de 1 a 5, que el comentario tenga entre 1 y 2.000 caracteres y que la película exista. Después completa el nombre y el email del usuario y publica `review.submitted` con *publisher confirms*. Responde **`202 Accepted` recién cuando el broker confirma** el mensaje, y `503` si no lo confirma a tiempo.
3. `catalog-api` consume la cola, solo en los estados `curation_finished` e `indexed`, así que nunca escribe al mismo tiempo que el `sanitizer`. Hace un *upsert* por `(user_id, movie_id)` solo si `submitted_at` es más reciente que lo guardado, y después hace el ack.
4. `catalog-api` publica `review.stored` y el `recommender` actualiza ese usuario (§7).

**Confiabilidad:** colas quorum durables con mensajes persistentes; ack manual **después** de escribir en Mongo; mensajes inválidos al exchange `dlx`, que los deja en `<cola>.dlq`; límite de 5 reentregas para que un mensaje problemático no trabe la cola; consumidores idempotentes, porque la entrega es "al menos una vez". Si el sistema se apaga con votos en la cola, esos votos persisten en RabbitMQ y se procesan al volver.

---

## 9. Frontend y funciones con LLM

El frontend está hecho con React 19, React Router, TanStack Query y Tailwind, compilado con Vite y servido con nginx. La interfaz está en **español e inglés**, con un selector de idioma.

- **Catálogo:** grilla de pósters con búsqueda por título, filtro por los 25 géneros y paginación.
- **Ficha de película:** datos técnicos, sinopsis (`plot` y `fullplot`), reparto, dirección, reseñas paginadas de la comunidad, formulario de voto y reseña, y la sección **"Películas similares"**.
- **Selector de usuario** (`usr_0001`–`usr_2000`, con su nombre): define con qué identidad se ven las recomendaciones y se vota. Cada usuario tiene una página con sus reseñas.
- **"Recomendadas para vos"** en la página principal, según el usuario activo.
- **Estado transitorio:** un banner informa la curación y la indexación en curso, y las recomendaciones, el formulario de reseña y el chat aparecen deshabilitados con su explicación hasta que el estado los habilita (§4).

### Traducción dinámica al español (`translator`)

- Al elegir español, el frontend guarda la cookie `lang=es`. Con esa cookie, el backend devuelve traducidas las sinopsis y los comentarios de las reseñas. Las etiquetas de los géneros salen de un mapa fijo, sin LLM.
- **Se conservan los nombres propios.** El título, los directores y el reparto se envían como términos que no se traducen (`preserve_terms`). Tampoco se traducen los valores de vocabulario cerrado ni los datos de auditoría, que son evidencia.
- **Caché persistente.** El `translator` guarda las traducciones en SQLite (modo WAL) en un volumen, con una clave que combina el contenido, el idioma, los términos protegidos y la versión del prompt. Poda por LRU por encima de 50.000 entradas y no repite trabajo dentro de un lote ni entre pedidos simultáneos (`singleflight`). Solo los textos nuevos llegan al `llm-adapter` (`POST /v1/translate`, siempre con el modelo local).
- **Una lectura nunca falla por la traducción, y lo que se pudo traducir se muestra traducido.** Si el traductor falla en algunos textos, esos quedan en el inglés original y los demás van en español, con `Content-Language: es, en`; el frontend avisa que algunos textos no se pudieron traducir. Si no responde a tiempo o no puede traducir nada, se devuelve todo el original con `Content-Language: en`, y el frontend avisa que el contenido se muestra sin traducir. La traducción se habilita desde `curation_finished`, porque antes el LLM está ocupado con la curación.

### Asistente cinéfilo (`chatbot`)

Es un chat integrado en un panel lateral, habilitado en `indexed`, que responde con conocimiento del catálogo real (por ejemplo: *"una película de ciencia ficción de los 90 con un giro inesperado"* o *"¿qué tienen en común Inception e Interstellar?"*). Funciona como un pipeline RAG:

1. **Intención:** el LLM extrae del mensaje el género, los años, las personas, los títulos y el tipo de pedido. Una heurística determinista lo respalda si el modelo falla.
2. **Recuperación de películas reales:** busca los títulos en `catalog-api`, hace búsquedas con filtros en `recommender /v1/search` y suma las recomendaciones personalizadas del usuario activo y las similares de una película mencionada.
3. **Generación:** el `llm-adapter` (`POST /v1/chat`) redacta la respuesta con el contexto recuperado y la justifica.
4. **Verificación:** se descartan las películas que no estaban entre las recuperadas y se detectan títulos, años o géneros inventados y respuestas en otro idioma. Si el modelo se desvía, la respuesta se reconstruye a partir de los datos recuperados.

La respuesta trae el texto y **tarjetas de las películas citadas**, que enlazan a su ficha. El chat conserva hasta 20 turnos de historial y responde en el idioma elegido.

---

## 10. Estructura del repositorio y documentación

```text
.
├── docker-compose.yml        # Orquestación completa (redes, volúmenes, healthchecks)
├── docker-compose.gpu.yml    # GPU opcional para ollama
├── dataset/dataset/          # Dataset y script de inicialización de la cátedra
├── rabbitmq/                 # definitions.json (topología) y rabbitmq.conf
├── ollama/                   # Imagen del modelo local (se descarga en el build)
├── frontend/                 # React + nginx
├── backend/                  # Gateway (Go)
├── catalog-api/              # Catálogo y consumidor de reseñas (Go)
├── sanitizer/                # Agente de curación (Python)
├── llm-adapter/              # Adaptador del LLM (Go)
├── recommender/              # Motor de recomendaciones (Python)
├── auditor/                  # Registros de auditoría (Go)
├── translator/               # Traducción con caché (Go)
├── chatbot/                  # Asistente cinéfilo (Go)
└── docs/
    ├── ENUNCIADO_PROYECTO_FINAL_TADW_2026.md
    ├── REQUERIMIENTOS_FUNCIONALES.md
    ├── DECISIONES_ARQUITECTURA.md
    ├── contratos/            # Contratos entre servicios (normativos)
    └── sdd/                  # Especificaciones con las que se programó cada servicio
```

| Documento | Contenido |
|---|---|
| [`DECISIONES_ARQUITECTURA.md`](docs/DECISIONES_ARQUITECTURA.md) | Decisiones de diseño y sus motivos. |
| [`contratos/01-modelo-canonico.md`](docs/contratos/01-modelo-canonico.md) | Modelo de datos canónico y registro de auditoría. |
| [`contratos/02-maquina-de-estados.md`](docs/contratos/02-maquina-de-estados.md) | Cold start, warm start y estados. |
| [`contratos/03-convenciones.md`](docs/contratos/03-convenciones.md) | Nombres, HTTP, errores, configuración y redes. |
| [`contratos/04-mensajes.md`](docs/contratos/04-mensajes.md) | Topología de RabbitMQ y formato de los mensajes. |
| [`contratos/05-apis.md`](docs/contratos/05-apis.md) | APIs HTTP de todos los servicios. |
| [`contratos/06-reglas-de-curacion.md`](docs/contratos/06-reglas-de-curacion.md) | Reglas de normalización y de curación. |
| [`sdd/`](docs/sdd/) | `spec`, `plan` y `tasks` de `sanitizer`, `llm-adapter`, `auditor` y `frontend`, y el benchmark del LLM. |

---

## 11. Tests

| Servicio | Comando (desde su carpeta) | Qué cubre |
|---|---|---|
| Servicios en Go: `backend`, `catalog-api`, `auditor`, `llm-adapter`, `translator`, `chatbot` | `go test ./...` | Unitarios y de HTTP. `catalog-api` corre los casos compartidos de normalización. |
| `sanitizer` | `uv run pytest` | Unitarios, incluidos los casos compartidos de normalización. |
| | `uv run pytest -m integration` | Contra Mongo y RabbitMQ reales (Testcontainers; requiere Docker). |
| | `uv run pytest -m dataset` | Curación del dataset completo contra los conteos esperados (lento). |
| `recommender` | `uv run pytest` | Validación, motor, persistencia, API y máquina de estados. |
| `frontend` | `npm ci && npm test` | Unitarios y de componentes. |
| | `npm run test:container` | La imagen real de nginx contra un backend de prueba. |
| | `npm run test:system` | De punta a punta contra el stack levantado en `:8080`: API, reseñas, idioma, chat y aislamiento de red. |
