# Spec Delta

## Purpose

Define el contrato observable de la capacidad `chatbot` (`RF-LLM-02`) en DCIC-Flix26, abarcando la búsqueda temática rápida en `recommender` (`GET /v1/search`), el endpoint de chat con Gemini primario y respaldo Ollama en `llm-adapter` (`POST /v1/chat`), el microservicio orquestador RAG `chatbot` (`POST /v1/chat` sin alucinaciones) y el endpoint público `POST /api/chat` en `backend`.

## ADDED Requirements

### Requirement: Búsqueda temática en memoria en recommender (GET /v1/search)
El servicio `recommender` SHALL exponer `GET /v1/search?q=&genre=&year_from=&year_to=&limit=` resuelto exclusivamente sobre su índice TF-IDF en memoria sin consultar a MongoDB ni a `catalog-api` en tiempo de petición. El parámetro `q` MUST ser obligatorio y no vacío tras recortar espacios (`1..300` caracteres); en caso contrario MUST responder `400 invalid_request` con `details.field: "q"`. El parámetro `genre` (opcional) MUST validarse contra el catálogo cerrado de 25 géneros cuando esté presente y no vacío (`400` si es inválido). Los parámetros opcionales `year_from` y `year_to` MUST ser enteros válidos y cumplir `year_from <= year_to` cuando ambos estén presentes (`400` si no se cumple). El parámetro `limit` MUST ser un entero entre `1` y `50` (por defecto `10`). Mientras el modelo no esté cargado, MUST responder `503 not_ready` con cabecera `Retry-After`. En estado listo, MUST responder `200 OK` en `< 50 ms` con `{"items": [{"movie_id": "...", "score": <float>}]}` combinando similitud coseno TF-IDF con la calidad ponderada y aplicando los filtros de género y rango de años. La persistencia del índice de búsqueda en disco MUST realizarse sin `pickle` (`allow_pickle=False`); si un volumen existente contiene artefactos de una versión de esquema anterior (`schema_version: 1`), `recommender` MUST regenerar su modelo automáticamente en *Warm Start* sin requerir re-curación ni borrar otros volúmenes.

#### Scenario: Búsqueda temática con filtros de género y década en menos de 50 ms
- **WHEN** el modelo está cargado y se invoca `GET /v1/search?q=space+time+travel&genre=Sci-Fi&year_from=1990&year_to=1999&limit=5`
- **THEN** `recommender` responde `200 OK` en `< 50 ms` con hasta 5 ítems ordenados por relevancia descendente cuya película cumple género `Sci-Fi` y año entre `1990` y `1999`

#### Scenario: Parámetros inválidos o modelo no listo en GET /v1/search
- **WHEN** se invoca `GET /v1/search?q=` o con `year_from=2005&year_to=1990`, o el modelo aún no está cargado
- **THEN** responde `400 invalid_request` ante parámetros inválidos, o `503 not_ready` con cabecera `Retry-After` mientras el modelo no esté cargado

#### Scenario: Actualización automática de artefacto de esquema v1 a v2
- **WHEN** `recommender` inicia con un volumen persistido en `schema_version: 1` y el estado del stream es `indexed`
- **THEN** detecta la versión anterior del artefacto, re-exporta desde `catalog-api`, entrena y persiste el nuevo artefacto `schema_version: 2` con el índice TF-IDF y queda listo sin disparar `sanitizer`

### Requirement: Generación de chat en llm-adapter (POST /v1/chat) con Gemini primario y respaldo Ollama
El servicio `llm-adapter` SHALL exponer `POST /v1/chat` recibiendo `{"system": "...", "messages": [{"role": "user"|"assistant", "content": "..."}], "json_schema": <object|null>, "max_tokens": <int|null>}`. MUST validar que `messages` tenga entre `1` y `20` elementos, que cada mensaje tenga `role` en `{"user", "assistant"}` y `content` no vacío tras recortar espacios, y que `max_tokens` (si se especifica) sea entero positivo acotado por el máximo del adaptador; ante incumplimiento MUST responder `400 invalid_request`. Cuando `LLM_PROVIDER` es `openai_compatible` y `LLM_REMOTE_API_KEY` está configurada, MUST intentar primero con el proveedor remoto Gemini (`generateContent`, omitiendo `systemInstruction` cuando `system` está vacío, aplicando piso `minGeminiChatTokens = 1024` para *thinking tokens*, mapeando `assistant` a `model`, y `responseJsonSchema` cuando se envíe `json_schema`) respetando el mismo control compartido de cuota diaria, RPM y pausas tras `429`/error que `/v1/rating-inference`. Si no hay clave remota, la cuota está agotada/pausada o la llamada remota falla, MUST caer automáticamente al modelo local servido por Ollama compartiendo el semáforo global de concurrencia. Cuando `LLM_PROVIDER` es `fake`, MUST devolver una respuesta determinista (respetando el formato requerido por `json_schema` cuando esté presente) sin invocar red ni a Ollama. Ante éxito MUST responder `200 OK` con `{"content": "...", "provider": "remote"|"local"|"fake"}`; si tanto el proveedor remoto como el local fallan, devuelven salida ilegible (`ErrUnreadable`) o agotan sus timeouts, MUST responder `503 dependency_unavailable` con cabecera `Retry-After`.

#### Scenario: Chat con Gemini primario y fallback automático a Ollama ante 429 o ausencia de clave
- **WHEN** `llm-adapter` recibe `POST /v1/chat` válido y Gemini responde `429` o no hay `LLM_REMOTE_API_KEY` configurada
- **THEN** `llm-adapter` enruta la petición al modelo local en Ollama compartiendo el semáforo global y responde `200 OK` con `provider: "local"` y el contenido generado

#### Scenario: Modo fake determinista en POST /v1/chat
- **WHEN** `LLM_PROVIDER=fake` y se envía `POST /v1/chat` válido (con o sin `json_schema`)
- **THEN** `llm-adapter` responde `200 OK` con `provider: "fake"` y un contenido válido determinista acorde al esquema solicitado

### Requirement: Microservicio interno chatbot y pipeline RAG anti-alucinación
El servicio `chatbot` SHALL escuchar en `:8000` (configurable con `PORT`), exponer `GET /health` respondiendo siempre `200 {"status": "ok"}` con independencia de dependencias, emitir logs JSON por `stdout` (`ts` en formato `RFC3339`, `level`, `service: "chatbot"`, `msg`), responder errores HTTP en el sobre estándar JSON (incluidos `404 not_found`, `405` con `Allow` e `invalid_request`, y `Retry-After` en todo `503`) y operar exclusivamente en `app_net` sin acceso a MongoDB ni a internet. Debe exponer `POST /v1/chat` aceptando `{"message": "...", "history": [{"role": "user"|"assistant", "content": "..."}], "user_id": "..." (opcional), "lang": "es"|"en"}`. MUST validar `message` no vacío tras recortar espacios (`1..1000` caracteres), `history` de hasta `20` turnos con roles válidos y contenido no vacío (acotando internamente la ventana enviada al LLM a los últimos `2` mensajes en Paso 1 y `6` mensajes en generación), y `lang` en `{"es", "en"}` (por defecto `"es"`). Para responder, MUST ejecutar un flujo fundamentado sobre datos reales: (1) extraer intención y filtros estructurados (`intent`, `people`, `titles`, `genre` dentro de los `25` géneros canónicos sin `Reality-TV`, `year_from`, `year_to`, `search_query_en`, `use_user_recs`) vía `llm-adapter` (`defaultStep1Timeout = 10 s`), degradando a heurística determinista local si la extracción falla o no devuelve JSON válido, distinguiendo actores/directores en `people` respecto de títulos explícitos en `titles`, aplicando detección de géneros con límites de palabra y guards deterministas para `off_topic`, `compare` y `similar` (y limpiando bajo `provider: "local"` filtros, años, personas o títulos inventados que no figuren en los turnos recientes del usuario); (2) si `intent == "off_topic"`, omitir recuperación y responder redirigiendo amablemente al catálogo de películas sin sugerir títulos; en caso contrario, ejecutar recuperación concurrente con escalera progresiva (títulos en `catalog-api`, `/v1/search` con relajación por persona manteniendo filtros o `q=""` manteniendo `genre`/`year_from`/`year_to`, respaldo `__popular__` para pedidos abiertos anónimos, y conversión de palabras clave al inglés ante `0` resultados sin filtros estructurados), aplicando filtrado post-recuperación por persona/años y reuniendo un contexto compacto de hasta `5` películas reales numeradas `[1]..[5]` (sinopsis `<= 100` runas); y (3) generar una respuesta conversacional en `lang` solicitando `movie_indices` (`1..5`) y `reply`. El servicio MUST aplicar el verificador determinista `verifyAndGroundReply` (garantizando paridad 1-a-1 entre texto y tarjetas y rechazando selecciones vacías con contexto disponible, respuestas truncadas sin cierre, años `(YYYY)` o títulos ausentes del contexto, negaciones falsas, fugas al inglés bajo `lang == "es"`, géneros contradictorios y comparaciones incompletas) con compositores fundamentados por intención en `es`/`en`, para responder `200 OK` con `{"reply": "...", "movies": [MovieSummary]}` (siendo `movies` siempre `[]`, nunca `null`). Ante indisponibilidad total de `llm-adapter` (o cuando todas las dependencias críticas impiden generar respuesta), MUST responder `503 dependency_unavailable` con cabecera `Retry-After`.

#### Scenario: Consulta por director en respaldo local sin falsos positivos de título
- **WHEN** `chatbot` recibe `POST /v1/chat` con `{"message": "hay peliculas de Christopher Nolan?", "lang": "es"}` y el Paso 1 cae en heurística o en el modelo local con `titles: ["Christopher"]`
- **THEN** detecta consulta por persona/tema (`IsFilteredTopicQuery`), limpia el `titles` espurio, consulta `recommender /v1/search?q=christopher+nolan`, garantiza una respuesta conversacional en español (sin pegar sinopsis crudas en inglés) y devuelve películas reales de Christopher Nolan (p. ej. `Inception`, `Interstellar`, `The Dark Knight`) en `movies`

#### Scenario: Recomendación temática fundamentada sin IDs inventados
- **WHEN** `chatbot` recibe `POST /v1/chat` con `{"message": "Recomiéndame ciencia ficción de los 90 con un giro inesperado", "lang": "es"}`, recupera 3 películas reales desde `recommender` y `catalog-api`, y el LLM responde con 2 IDs reales más 1 ID inventado
- **THEN** `chatbot` descarta el ID inventado, devuelve `200 OK` con `reply` en español y `movies` conteniendo únicamente las 2 películas reales hidratadas con `MovieSummary`

#### Scenario: Consulta fuera de dominio (off-topic)
- **WHEN** `chatbot` recibe `POST /v1/chat` con `{"message": "¿Cómo ordeno un slice en Go?"}`
- **THEN** identifica `intent: "off_topic"`, responde `200 OK` redirigiendo amablemente a consultas cinéfilas sobre DCIC-Flix26 y devuelve `movies: []`

#### Scenario: Comparación entre películas mencionadas explícitamente
- **WHEN** `chatbot` recibe `POST /v1/chat` con `{"message": "¿Qué tienen en común Inception e Interstellar?"}`
- **THEN** recupera las fichas reales de `Inception` e `Interstellar` desde `catalog-api`, pasa sus datos al LLM y responde `200 OK` con una explicación fundamentada y las tarjetas `movies` de las películas encontradas

#### Scenario: Degradación segura si el paso de extracción JSON falla
- **WHEN** `llm-adapter` devuelve texto no JSON en la extracción de intención (Paso 1) pero funciona en la generación final (Paso 3)
- **THEN** `chatbot` aplica su heurística local de respaldo para consultar `recommender` / `catalog-api` y completa la respuesta `200 OK` sin fallar la petición

### Requirement: Endpoint público POST /api/chat en backend
El servicio `backend` SHALL exponer `POST /api/chat`. Mientras el estado del sistema sea `initializing`, `curation_started` o `curation_finished`, MUST rechazar la petición con `503 Service Unavailable`, cabecera `Retry-After`, `error.code: "not_ready"` y `error.details.state` con el estado actual. En estado `indexed`, MUST validar cuerpo JSON estricto sin datos sobrantes (`message` cadena de `1..1000` caracteres tras recortar espacios, `history` arreglo opcional de hasta `20` elementos con `role` en `{"user", "assistant"}` y `content` no vacío de hasta `2000` caracteres, `user_id` opcional que si está presente y no vacío debe existir en la lista fija de `2.000` usuarios; en caso contrario responder `400 invalid_request` indicando el campo en `details`). MUST resolver el idioma desde la cookie `lang` (`"es"` si `lang=es`, de lo contrario `"en"`), emitir `Vary: Cookie` y `Content-Language` acorde, y delegar en `chatbot POST /v1/chat` con timeout `CHATBOT_TIMEOUT_S` (por defecto `25s`). Si `chatbot` responde `200 OK`, MUST reenviar `{"reply": "...", "movies": [...]}`; si `chatbot` falla, agota el timeout o devuelve `503`, MUST responder `503 dependency_unavailable` con cabecera `Retry-After` sin reenviar `503 not_ready`. El endpoint `GET /api/status` MUST conservar intacto su esquema `{"state", "features": {"vote", "recommendations"}}`.

#### Scenario: Chat bloqueado hasta alcanzar estado indexed
- **WHEN** el estado del sistema es `curation_finished` y un cliente envía `POST /api/chat`
- **THEN** `backend` responde `503 Service Unavailable` con cabecera `Retry-After`, `error.code: "not_ready"` y `error.details.state: "curation_finished"`

#### Scenario: Validación de user_id en cuerpo y selección de idioma por cookie
- **WHEN** el estado es `indexed` y se envía `POST /api/chat` con `user_id: "usr_0000"`, o con `user_id: "usr_0001"` y cookie `lang=es`
- **THEN** con `usr_0000` responde `400 invalid_request` (`details.field: "user_id"`), y con `usr_0001` y `lang=es` delega a `chatbot` con `lang: "es"` respondiendo `200 OK` con `Vary: Cookie` y `Content-Language: es`

#### Scenario: Indisponibilidad o timeout de chatbot
- **WHEN** el estado es `indexed` y `chatbot` no responde dentro de `CHATBOT_TIMEOUT_S` o devuelve `503`
- **THEN** `backend` responde `503 Service Unavailable` con cabecera `Retry-After` y `error.code: "dependency_unavailable"`

### Requirement: Orquestación en docker-compose.yml y aislamiento de redes
El archivo `docker-compose.yml` SHALL declarar el servicio `chatbot` conectado exclusivamente a `app_net`, sin puertos publicados en el host, sin acceso a `data_net`/`mongo` ni a `egress_net`, con las variables de entorno `CATALOG_API_URL`, `CATALOG_API_TIMEOUT_S`, `RECOMMENDER_URL`, `RECOMMENDER_TIMEOUT_S`, `LLM_ADAPTER_URL`, `LLM_ADAPTER_TIMEOUT_S` y `RETRY_MAX_BACKOFF_S` con valores por defecto sin requerir `.env`, y `backend` SHALL recibir `CHATBOT_URL=http://chatbot:8000` y `CHATBOT_TIMEOUT_S="25"`.

#### Scenario: Aislamiento de chatbot respecto a MongoDB y red externa
- **WHEN** se inspecciona la configuración de redes en `docker-compose.yml`
- **THEN** `chatbot` pertenece únicamente a `app_net` (`internal: true`) sin acceso a `data_net`, `frontend_net`, `llm_net` ni `egress_net`

### Requirement: Interfaz conversacional en frontend (Opción A: botón en Header y panel lateral ChatDrawer)
La aplicación web `frontend/` SHALL exponer el asistente cinéfilo sin crear rutas nuevas ni interferir con `ToastViewport`, mediante un botón **Asistente** / **Assistant** en `Header` (identificado con tokens `proyector` reservados a IA) que abre un panel lateral derecho (`ChatDrawer`, `role="dialog"`) montado persistentemente en `Layout`. El panel MUST permanecer deshabilitado con un aviso traducido mientras `features.recommendations` sea `false` (antes de alcanzar el estado `indexed`), enviar automáticamente el `user_id` activo (si existe) y el idioma actual (`lang` vía cookie), mostrar 3 sugerencias iniciales, renderizar las películas devueltas como tarjetas compactas clickeables hacia `/movies/:id` conservando la conversación abierta en desktop al navegar, soportar cierre con `Escape` y reinicio de charla, y traducir errores HTTP (`not_ready`, `dependency_unavailable`, `invalid_request`) mostrando un botón **Reintentar** sin exponer mensajes crudos del servidor.

#### Scenario: Apertura desde Header y persistencia al navegar a una ficha
- **WHEN** el usuario en estado `indexed` abre el panel desde el botón `Asistente`, envía una consulta (o elige una sugerencia) y hace clic en la tarjeta de película recomendada
- **THEN** `frontend` envía `POST /api/chat` con `message`, `history`, `user_id` opcional y cookie `lang`, muestra la respuesta con tarjetas enlazadas a `/movies/:movieId`, y al navegar a la ficha en escritorio el `ChatDrawer` conserva la conversación abierta

#### Scenario: Estado previo a indexed y manejo de errores traducidos
- **WHEN** el sistema está en `curation_finished` o `POST /api/chat` responde `503 dependency_unavailable`
- **THEN** antes de `indexed` el campo de entrada está deshabilitado con el aviso de indexación sin emitir peticiones; ante `503` se muestra el mensaje traducido con botón **Reintentar** sin filtrar el texto interno del error
