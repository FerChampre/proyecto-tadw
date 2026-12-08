# Decisiones de arquitectura

Resumen de las decisiones de diseño del equipo y de por qué se tomaron. Nació de las discusiones originales y está actualizado con los contratos de [contratos/](contratos/), que son la versión normativa. Si este documento no coincide con un contrato de [contratos/](contratos/), valen los contratos y conviene actualizar este.

Usa los nombres técnicos de [contratos/03-convenciones.md](contratos/03-convenciones.md) §1.

## Servicios y acceso a MongoDB

Regla general: **se separa por propiedad de los datos y por patrón de carga, no por consumidor.** Cada colección tiene un único escritor en cada momento.

| Servicio | Accede a Mongo | Rol |
|---|---|---|
| `sanitizer` | Sí: lee y escribe `movies`, `reviews` y `curation`; además `createIndex` y `collMod` sobre `movies` y `reviews` | Curación en el cold start: deduplica, normaliza, purga e imputa ratings pidiéndoselos a `llm-adapter`. Trabaja sobre el esquema físico "sucio". Publica los estados `curation_started` y `curation_finished` y un registro de auditoría por cada cambio. |
| `llm-adapter` | No | Único componente que conoce el LLM. Expone `POST /v1/rating-inference` (`sanitizer`), `POST /v1/translate` (`translator`) y `POST /v1/chat` (`chatbot`), compartiendo el semáforo global hacia Ollama y el gate opcional hacia Gemini. |
| `translator` | No | Microservicio de traducción dinámica (`RF-LLM-01`): mantiene caché persistente SQLite WAL en volumen local con poda LRU, deduplica en lote y por concurrencia (`singleflight`) y delega en `llm-adapter`. |
| `chatbot` | No | Asistente cinéfilo conversacional RAG (`RF-LLM-02`): interpreta la intención, recupera películas reales desde `catalog-api` y `recommender` (`GET /v1/search` y recomendaciones) y genera respuestas fundamentadas vía `llm-adapter`. |
| `catalog-api` | Sí: lee `movies` y `reviews`; escribe solo `reviews` | Lecturas del catálogo por HTTP (tolerantes durante el cold start) y escritura de reseñas desde un consumidor de RabbitMQ. Es el único dueño de `reviews` después de la curación. `movies` queda de solo lectura: no se guardan estadísticas de reseñas (D10). |
| `auditor` | Sí: lee y escribe `audit_records` | Consume los registros de auditoría, los guarda y los sirve para `/audit`. |
| `backend` (gateway / BFF) | No | Único punto de entrada del frontend. Arma las respuestas con `catalog-api`, `recommender`, `auditor`, `translator` y `chatbot`, sirve la lista de usuarios, publica las reseñas en RabbitMQ (`202 Accepted`) y habilita funciones según el estado del sistema. |
| `recommender` | No | Obtiene los datos con el contrato de exportación de `catalog-api` (`/v1/export/ratings`, `/v1/export/movies`, en NDJSON), entrena, guarda el modelo en su volumen y responde desde memoria (objetivo < 100 ms). |
| `frontend` | No | Único servicio publicado en el host. Sirve la aplicación y hace de proxy de `/api/*` hacia el backend. |

- **Descartado: `recomendador-db-api`.** Era una separación por consumidor, porque duplicaba el conocimiento del esquema de `movies` y `reviews`. Se reemplazó por los endpoints de exportación en `catalog-api`.
- **Por qué el recomendador no lee directo:** no es dueño de ningún dato. Leer directo lo ataría al esquema físico. El contrato de exportación es versionado (si necesita más campos, se agrega `/v2/export/...`) y lo saca de la red de datos.
- **Por qué la curación sí accede directo:** su trabajo es justamente arreglar el esquema físico, y es dueña de esa transformación.
- `reviews` tiene dos escritores, separados en el tiempo: primero la curación y después `catalog-api`. Lo garantiza la regla del enunciado de pausar los votos durante la curación. Además, el consumidor de `catalog-api` solo consume en los estados `curation_finished` e `indexed`, así que los dos nunca escriben a la vez ([contratos/02-maquina-de-estados.md](contratos/02-maquina-de-estados.md) §6).
- **Mongo corre sin autenticación por ahora.** El script de la cátedra importa el dataset sin credenciales y no se quiere modificarlo. El aislamiento lo da la red: `mongo` está solo en `data_net`, que es interna. La tabla de accesos es parte del contrato aunque Mongo todavía no la haga cumplir; los usuarios con mínimo privilegio quedan pendientes ([contratos/03-convenciones.md](contratos/03-convenciones.md) §9).

## IA en la curación

- **`llm-adapter` es un servicio aparte.** En el chat se había recomendado unir la parte de IA al sanitizador; quedó separado como el único componente que conoce el LLM, así que cambiar de modelo o de proveedor es cambiar variables de entorno de un solo servicio. Por defecto funciona 100 % en local con un modelo servido por Ollama dentro de `llm_net`, sin API keys ni `.env`. Opcionalmente, si se define `SANITIZER_GEMINI_API_KEY`, `/v1/rating-inference` y `/v1/chat` consultan primero a Gemini (`egress_net`, con límites configurables de RPM/día) y hacen respaldo automático a Ollama (`/v1/translate` y el calentamiento siempre usan el modelo local). `LLM_PROVIDER=fake` da respuestas deterministas sin LLM, para desarrollo y tests ([contratos/05-apis.md](contratos/05-apis.md) §5).
- **Se conservó la idea de usar el LLM "como función"**, no como agente con MCP: el sanitizador manda lotes de `LLM_BATCH_SIZE` reseñas (una sola variable en el compose, compartida con el adaptador) y recibe una salida estructurada `{rating, justification}`. El adaptador valida (`rating` entero de 1 a 5, `justification` no vacía; la pide en español y la recorta a 300 caracteres) y marca con `error: "invalid_output"` lo que no cumple. No decide nada sobre los datos: el sanitizador lee cada resultado, decide qué hacer y es el que escribe en Mongo. Los motivos: integridad, auditoría completa por construcción, reproducibilidad del cold start, y que la rúbrica penaliza las dependencias superfluas.
- Si el adaptador no puede resolver una reseña, el sanitizador la elimina: hace un solo intento por reseña. Si el adaptador no responde o responde `503`, en cambio, reenvía el mismo lote sin límite (cada 5 s ante un `503`) ([contratos/06-reglas-de-curacion.md](contratos/06-reglas-de-curacion.md) §3).
- Si se usan tools, deben ser **de dominio y acotadas**, no genéricas (`find`/`update` libres). No usar el MCP oficial de Mongo dentro del sistema; sirve solo como herramienta de desarrollo.
- Las capacidades interactivas con LLM del frontend se apoyan en microservicios dedicados detrás del `backend` (nunca directo a Mongo): traducción dinámica (`RF-LLM-01`) con `translator` (caché SQLite WAL, `Content-Language` y `Vary: Cookie` según cookie `lang`; [contratos/05-apis.md](contratos/05-apis.md) §1.1) delegando en `POST /v1/translate` de `llm-adapter`, y el asistente cinéfilo conversacional (`RF-LLM-02`) con `chatbot` (recuperación en `catalog-api` y `recommender`, y generación fundamentada vía `POST /v1/chat` en `llm-adapter`).
- El prompt injection no es un requisito del enunciado. No presentarlo como amenaza central; como mucho, mencionarlo en una línea del README.

## Comunicación: HTTP vs RabbitMQ

- **Consultas** (quien llama necesita la respuesta ya) → **HTTP**: `backend` → `catalog-api`, `recommender`, `auditor`, `translator` y `chatbot`; `translator` → `llm-adapter`; `chatbot` → `catalog-api`, `recommender` y `llm-adapter`; `sanitizer` → `llm-adapter`; `recommender` → `catalog-api` (exportación); y el estado para el frontend (`GET /api/status`, que el frontend consulta cada 3 segundos hasta `indexed` y después cada 30).
- **Comandos o eventos** (sin esperar respuesta, o con consumidores desconocidos) → **RabbitMQ** ([contratos/04-mensajes.md](contratos/04-mensajes.md)):
  - `review.submitted`: `backend` → `catalog-api`. La ingesta asincrónica de votos y reseñas la exige el enunciado.
  - `curation.change_applied`: `sanitizer` → `auditor`, un mensaje por registro de auditoría. El sanitizador no sabe quién lo lee.
  - Stream `system.state`: los estados del sistema (reemplaza a `evento_sanitizacion_lista` y `evento_recomendador_listo`).
  - `review.stored` (opcional): `catalog-api` → `recommender`, para actualizar el modelo de forma incremental.
- No hacer RPC sobre RabbitMQ para las consultas: agrega latencia y complejidad, y la rúbrica menciona el "acoplamiento innecesario". Las réplicas detrás de un nombre DNS de Compose o de un balanceador ya dan desacoplamiento espacial. No agregar réplicas "por si acaso", pero mantener los servicios HTTP stateless.
- **La topología la declara el archivo de definiciones del broker** (`rabbitmq/definitions.json`): exchanges, colas, bindings, el stream y el usuario de la aplicación existen antes de que se conecte cualquier servicio, sin pasos manuales. Ningún servicio declara ni modifica la topología.
- **Confiabilidad:**
  - Colas de trabajo **quorum** (durables, en disco) y mensajes persistentes (`delivery_mode: 2`).
  - *Publisher confirms*: un mensaje está enviado cuando el broker lo confirma. Por eso el backend responde `202` recién con la confirmación, y `503 dependency_unavailable` si no llega a tiempo.
  - Ack manual **después** de completar el efecto (escribir en Mongo).
  - Mensajes inválidos al exchange `dlx`, que los deja en `<cola>.dlq`; límite de 5 reentregas para que un mensaje que tira abajo al consumidor no trabe la cola.
  - Consumidores idempotentes, porque la entrega es "al menos una vez": `catalog-api` hace un upsert por `(user_id, movie_id)` solo si `submitted_at` es más reciente que lo guardado; `auditor` inserta con `_id = record_id`.
- **Auditoría sin huecos ni duplicados:** `record_id` es determinista (por ejemplo, UUID v5 de `collection`, `document_id`, `field` y `category`). El sanitizador publica el registro, espera la confirmación y recién después aplica el cambio en Mongo: ningún cambio llega a Mongo sin su registro. Si un mensaje llega dos veces, el auditor lo descarta por su `record_id`.
- RabbitMQ persiste en un volumen con **`hostname: rabbitmq` fijo**. Sin el hostname fijo, cada contenedor nuevo tiene otro nombre de nodo y arranca con datos vacíos: hasta un warm start normal perdería el estado.

## Estado del sistema (cold y warm start)

Detalle en [contratos/02-maquina-de-estados.md](contratos/02-maquina-de-estados.md).

- **Estados:** `initializing` → `curation_started` → `curation_finished` → `indexed`. `initializing` no es un mensaje: es el estado mientras el stream está vacío. Nunca se retrocede desde `indexed`.
- **El estado vive en el stream `system.state` de RabbitMQ**, no en una colección de Mongo. Leer un stream no borra, así que varios servicios pueden leerlo y releerlo. `backend`, `catalog-api` y `recommender` leen desde `first` y siguen escuchando en la misma suscripción: no hay carrera entre leer el estado y suscribirse. El estado es el último mensaje, y cada mensaje es una foto completa.
- **Quién publica:** el sanitizador publica `curation_started` y `curation_finished`; el recomendador publica `indexed`.
- **El sanitizador no lee el stream.** Decide con la marca de curación en Mongo (colección `curation`, documento `{ "_id": "current", "finished_at": … }`): sin marca, cura; con marca, termina sin publicar nada. El warm start no publica ningún mensaje.
- **Reglas de orden**, que hacen que nadie tenga que retroceder ni revisar el stream:
  1. El sanitizador publica `curation_finished`, espera la confirmación y recién después guarda la marca. Si existe la marca, el anuncio ya salió.
  2. El recomendador guarda el modelo en su volumen y recién después publica `indexed`. Si el estado es `indexed`, el modelo está guardado.
- **Qué habilita cada estado:** los votos y la traducción se habilitan en `curation_finished` (V1: el enunciado pide pausar votos hasta que el catálogo sea consistente, no hasta tener recomendador), mientras que las recomendaciones (`features.recommendations`) y el chat cinéfilo (`features.chat`) se habilitan recién en `indexed`. Antes, el backend responde `503 not_ready` con el estado actual. En un warm start el estado es `indexed` desde el primer instante; mientras el recomendador carga su modelo, el backend responde `503 dependency_unavailable` y el frontend muestra las recomendaciones como "cargando".
- Cada servicio reacciona al **estado actual** con acciones idempotentes, no a eventos sueltos. El `auditor` no depende del estado: consume y sirve `/audit` desde que arranca.
- **No hay estado de error (V2).** Toda llamada a una dependencia tiene timeout y se reintenta dentro del proceso con backoff exponencial con tope, configurable por variables de entorno. Mientras tanto el estado no cambia (por ejemplo, sigue en `curation_started` mientras el LLM no responda). Reintentar dentro del proceso, y no reiniciando el contenedor, evita perder el trabajo hecho y volver a curar desde el principio. `restart: on-failure` queda solo para errores inesperados.
- **Alcance:** compose entero (cold y warm start), reinicios de contenedores sin pérdida de volúmenes y cold start interrumpido después de la curación. Quedan fuera de alcance borrar un solo volumen y cortar el cold start mientras corre la curación; los dos se resuelven con `docker compose down -v`.

## Datos sucios durante el cold start

Durante el cold start, `catalog-api` sirve datos sucios, porque el enunciado exige poder navegar el catálogo mientras corre la curación. Se combinan cuatro cosas:

1. **Forma canónica siempre, `null` antes que error.** Las respuestas tienen siempre la forma del modelo canónico ([contratos/01-modelo-canonico.md](contratos/01-modelo-canonico.md) §5): lo que no se puede interpretar sale como `null`, nunca como un error 500. Solo se descartan, con un log, los documentos que no cumplen el contrato mínimo (sin `_id` o sin título). El frontend tolera las invariantes que todavía no valen: películas duplicadas, reseñas huérfanas, votos duplicados y `rating` en `null`.
2. **Las mismas reglas de normalización que el sanitizador, sin código compartido.** Las reglas determinísticas se escriben una sola vez en [contratos/06-reglas-de-curacion.md](contratos/06-reglas-de-curacion.md) §2 y se verifican con [contratos/normalization-test-cases.json](contratos/normalization-test-cases.json), que los dos servicios corren en sus tests. `catalog-api` aplica solo esas: no limpia comentarios basura, no deduplica y no imputa ratings (devuelve `rating: null`). Eso es exclusivo del sanitizador (06 §1).
3. **Índices únicos y validador `$jsonSchema`**, aplicados por el sanitizador como último paso de la curación, con los duplicados ya resueltos: índices únicos `reviews (user_id, movie_id)` y `movies (imdb.id)`, y validador con `collMod` y `validationLevel: "strict"` sobre `movies` y `reviews`. Desde ahí Mongo rechaza cualquier escritura que no cumpla el contrato, incluidas las de `catalog-api` ([contratos/01-modelo-canonico.md](contratos/01-modelo-canonico.md) §6). El esquema exacto está en [contratos/06-reglas-de-curacion.md](contratos/06-reglas-de-curacion.md) §3.1.
4. **Los campos ausentes no se materializan.** La curación no agrega a la base los campos que el dataset no trae (salvo `genres`, que pasa a `[]`): quien lee los completa con `[]` o `null` (06 §2.7). Así se evitan unas 70.000 escrituras que no corrigen ninguna anomalía y que, auditadas, taparían las métricas de `/audit`.

## Seguridad, redes y exposición

- **Solo el `frontend` se publica en el host** (`8080:8000`). Hace de proxy de `/api/*` hacia el backend sin reescribir la ruta: el navegador habla con un único origen, no hace falta CORS y el backend no queda expuesto. Todos los servicios HTTP escuchan en el 8000 y exponen `GET /health`, que no depende del estado del sistema ([contratos/03-convenciones.md](contratos/03-convenciones.md) §4).
- **Redes** ([contratos/03-convenciones.md](contratos/03-convenciones.md) §8):

| Red | Servicios | Interna |
|---|---|---|
| `frontend_net` | `frontend`, `backend` | No: Docker no permite publicar puertos desde una red interna. |
| `app_net` | `backend`, `catalog-api`, `recommender`, `auditor`, `translator`, `chatbot`, `sanitizer`, `llm-adapter`, `rabbitmq` | Sí |
| `data_net` | `mongo`, `catalog-api`, `sanitizer`, `auditor` | Sí |
| `llm_net` | `llm-adapter`, `ollama` | Sí |
| `egress_net` | `llm-adapter` | Opcional (`internal: ${LLM_EGRESS_INTERNAL:-false}`): salida a internet solo para llamadas opcionales de `llm-adapter` a Gemini si se configura `SANITIZER_GEMINI_API_KEY`; con `LLM_EGRESS_INTERNAL=true` queda totalmente interna. |

- El `frontend` solo está en `frontend_net`, así que no puede resolver `mongo` ni conectarse (requisito obligatorio del enunciado).
- Por defecto el stack funciona sin `.env` ni claves externas: `ollama` descarga el modelo durante el build y vive únicamente en `llm_net` (interna, sin salida a internet). Solo `llm-adapter` participa de `egress_net` para poder consultar Gemini cuando existe `SANITIZER_GEMINI_API_KEY`, y esa salida puede bloquearse sin editar el compose definiendo `LLM_EGRESS_INTERNAL=true`.

## Decisiones cerradas en los contratos

Índice para no volver a discutirlas; el detalle y los motivos están en cada contrato.

| # | Decisión | Dónde |
|---|---|---|
| D1 | Los `ObjectId` viajan como string hex de 24 caracteres, opaco. | [01](contratos/01-modelo-canonico.md) §2.1 |
| D2, D9 | El backend completa `user_name` y `user_email` desde una lista fija generada del dataset; el frontend envía solo `user_id`. | [01](contratos/01-modelo-canonico.md) §3.3 |
| D3 | Comentario basura con rating válido: se conserva la reseña con `comment = null`. | [01](contratos/01-modelo-canonico.md) §8 |
| D4 | Fecha irrecuperable: `date = null`, con el original en la auditoría. | [01](contratos/01-modelo-canonico.md) §8 |
| D5 | Las reseñas anónimas (`usr_0000` y `""`) y las de cualquier `user_id` fuera de `usr_0001`–`usr_2000` se eliminan. | [01](contratos/01-modelo-canonico.md) §8 |
| D6 | `rating_source`: `llm`, `user` o `null` (nota del dataset sin tocar). | [01](contratos/01-modelo-canonico.md) §3.2 |
| D7 | Campos, colecciones y valores en inglés `snake_case`. | [01](contratos/01-modelo-canonico.md) §1 |
| D8 | Los campos fuera del contrato se conservan en la base sin exponerse. | [01](contratos/01-modelo-canonico.md) §3.1 |
| D10 | `movies` no guarda resumen de reseñas y queda de solo lectura después de la curación. | [01](contratos/01-modelo-canonico.md) §8 |
| V1 | Los votos se habilitan en `curation_finished`. | [02](contratos/02-maquina-de-estados.md) §11 |
| V2 | No hay estado de error: timeout y reintentos con backoff dentro del proceso. | [02](contratos/02-maquina-de-estados.md) §11 |
| — | Reglas exclusivas del sanitizador: película canónica, comentarios basura, ratings fuera de rango, desempate de votos duplicados, fechas futuras, respuestas del LLM y esquema del validador. | [06](contratos/06-reglas-de-curacion.md) §3 |

**Pendiente:** los usuarios de Mongo con mínimo privilegio ([03](contratos/03-convenciones.md) §9).

## Cambios respecto del chat original

- La auditoría la escribe `auditor`, que consume `curation.change_applied` publicado por el sanitizador. En el chat la escribía el sanitizador directo en `audit_log`. La colección se llama `audit_records`.
- El estado vive en el stream `system.state` de RabbitMQ, no en una colección `system_state` de Mongo.
- `llm-adapter` quedó como servicio aparte; en el chat se recomendaba unirlo al sanitizador.
- Las APIs son HTTP con JSON, no GraphQL. La idea del esquema "nullable salvo la identidad" se mantiene como "`null` antes que error".
- El LLM por defecto es local (Ollama en `llm_net` sin necesidad de `.env`); opcionalmente `llm-adapter` admite Gemini con respaldo local vía `egress_net` si se define `SANITIZER_GEMINI_API_KEY`.
- Se usan los nombres técnicos de [contratos/03-convenciones.md](contratos/03-convenciones.md) §1 (`ms_backend` → `backend`, `ms_Sanitizador` → `sanitizer`, `IA_sanitizador` → `llm-adapter`, etc.) en vez de los del chat.
