# Especificación de Requerimientos Funcionales — DCIC-Flix26

**Proyecto:** Plataforma de Catálogo Cinematográfico con Microservicios, Agentes de Calidad de Datos con LLM y Motor de Recomendaciones (**DCIC-Flix26**)  
**Cátedra:** Tópicos Avanzados de Desarrollo Web — Edición 2026 (DCIC - UNS)  
**Fuentes base:**
- Enunciado oficial: [ENUNCIADO_PROYECTO_FINAL_TADW_2026.md](ENUNCIADO_PROYECTO_FINAL_TADW_2026.md)
- Arquitectura y microservicios definidos: [Diagrama TADW.drawio](https://drive.google.com/file/d/15rnB0FvwGGQBK9Aoipsnz2Hxuurrs3Va/view) (Google Drive)
- Contratos entre servicios: [contratos/](contratos/): modelo canónico, máquina de estados, convenciones, mensajes y APIs

---

## 1. Alcance y Mapa de Componentes del Sistema

Este documento formaliza **todos los requerimientos funcionales (RF)** de **DCIC-Flix26**, respetando los microservicios, componentes de infraestructura y mensajes definidos en el diagrama de arquitectura y en los [contratos](contratos/), y las exigencias funcionales y de evaluación del [enunciado](ENUNCIADO_PROYECTO_FINAL_TADW_2026.md).

### 1.1 Componentes y Microservicios

Los nombres técnicos (servicio de Compose, hostname y carpeta del repositorio) siguen [contratos/03-convenciones.md](contratos/03-convenciones.md) §1. La columna "Nombre anterior" indica cómo figuraba cada componente en las primeras versiones del diagrama, que ahora usa los nombres técnicos.

| Componente | Nombre anterior | Tipo | Responsabilidad Funcional Principal | Prioridad |
| :--- | :--- | :--- | :--- | :--- |
| **`frontend`** | `frontend` | Aplicación Web | Interfaz de exploración del catálogo, selector de perfil (`usr_0001`–`usr_2000`), lectura/emisión de reseñas, visualización de recomendaciones, manejo visual de *Cold Start*, ruta oculta `/audit` y capacidades LLM de interfaz. Es el único componente publicado en el host; redirige `/api/*` al `backend`. | Alta / Obligatorio (con funciones LLM deseables) |
| **`backend`** | `ms_backend` | Microservicio Gateway / BFF | Punto único de entrada para el `frontend`; media consultas hacia `catalog-api`, `recommender`, `auditor`, `translator` y `chatbot`; sirve la lista de usuarios; valida y publica votos/reseñas en `RabbitMQ`; sigue el estado del sistema y habilita funcionalidades según ese estado. | Alta / Obligatorio |
| **`catalog-api`** | `catalog_api` | Microservicio de Catálogo e Ingesta | Expone consultas sobre películas y reseñas desde `MongoDB`, provee la exportación de datos curados al `recommender` y consume de forma asincrónica `review.submitted` desde `RabbitMQ` para persistir las reseñas nuevas. | Alta / Obligatorio |
| **`sanitizer`** | `ms_Sanitizador` | Agente Worker de Curación | Detecta el estado crudo del dataset al arranque, ejecuta reglas determinísticas de limpieza en `MongoDB`, resuelve ambigüedades semánticas a través de `llm-adapter`, publica `curation.change_applied` por cada cambio y publica los estados `curation_started` y `curation_finished`. | Alta / Obligatorio |
| **`llm-adapter`** | `IA_sanitizador` | Servicio / Adaptador LLM | Único componente que conoce el LLM (un modelo local servido por Ollama dentro del compose, más Gemini opcional). Expone la inferencia de rating 1–5 (`POST /v1/rating-inference`) para el `sanitizer`, la traducción solicitada por `translator` (`POST /v1/translate`) y las consultas conversacionales solicitadas por `chatbot` (`POST /v1/chat`). | Alta / Obligatorio |
| **`translator`** | — | Microservicio de Traducción Dinámica | Implementa la traducción dinámica multilingüe (`RF-LLM-01`) sobre sinopsis y reseñas entre `{en, es}` con caché persistente SQLite WAL (`translator_cache`), deduplicación intra-lote y `singleflight`, delegando las traducciones nuevas en `llm-adapter`. | Deseable / Valor Agregado |
| **`chatbot`** | — | Asistente Cinéfilo Conversacional (RAG) | Resuelve consultas conversacionales en lenguaje natural (`RF-LLM-02`) recuperando contexto real desde `catalog-api` y `recommender` y generando respuestas fundamentadas a través de `llm-adapter` (`POST /v1/chat`). | Deseable / Valor Agregado |
| **`auditor`** | `ms_auditor` | Microservicio de Auditoría | Consume `curation.change_applied` desde `RabbitMQ`, persiste la trazabilidad en `audit_records` (`MongoDB`) y expone métricas macro y detalle antes/después para `/audit`. | Alta / Obligatorio |
| **`recommender`** | `ms_Recomendador` | Motor de Recomendaciones | Al ver el estado `curation_finished`, obtiene los datos curados desde `catalog-api`, entrena, persiste su modelo y publica el estado `indexed`; en *Warm Start* carga el modelo persistido. Resuelve recomendaciones en `< 100 ms`. | Alta / Obligatorio |
| **`mongo`** | `MongoDB` | Base de Datos Documental | Imagen oficial Docker Hub. Aloja la BD `peliculas-proyectos` con `movies` (~20.000), `reviews` (~61.000), `audit_records` y `curation` (marca de curación terminada). | Alta / Obligatorio |
| **`rabbitmq`** | `RabbitMQ` | Message Broker | Imagen oficial Docker Hub. Aloja el stream de estado del sistema (`system.state`), la ingesta de reseñas (`review.submitted`) y los registros de auditoría (`curation.change_applied`). Topología en [contratos/04-mensajes.md](contratos/04-mensajes.md). | Alta / Obligatorio |

---

## 2. Requerimientos Funcionales por Subsistema y Microservicio

### 2.1 Orquestación, Infraestructura y Ciclo de Vida (`RF-CIC`)

El ciclo de vida del sistema se rige por la máquina de estados de [contratos/02-maquina-de-estados.md](contratos/02-maquina-de-estados.md): `initializing` → `curation_started` → `curation_finished` → `indexed`.

| ID | Requerimiento | Prioridad | Microservicios / Actores |
| :--- | :--- | :--- | :--- |
| **RF-CIC-01** | **Arranque automatizado integral sin intervención manual:** El sistema completo debe levantarse, inicializar la base de datos con el dataset semilla, declarar exchanges/colas/stream en `rabbitmq` mediante su archivo de definiciones, ejecutar la curación e indexación inicial y quedar operativo ejecutando únicamente `docker compose up --build`, sin migraciones, archivos `.env` ni pasos manuales posteriores. | Alta / Obligatorio | Todos los servicios (`docker-compose.yml`), `mongo`, `rabbitmq` |
| **RF-CIC-02** | **Inicialización automática de datos semilla en `mongo`:** En el primer arranque con volúmenes vacíos, el contenedor oficial de MongoDB debe ejecutar automáticamente los scripts en `/docker-entrypoint-initdb.d/` (carpeta `dataset/`) para importar las colecciones iniciales `movies` (~20.000 documentos) y `reviews` (~61.000 documentos sobre `usr_0001` a `usr_2000`) en la base de datos `peliculas-proyectos`. Por ahora `mongo` corre sin autenticación; los usuarios con permisos mínimos quedan pendientes ([contratos/03-convenciones.md](contratos/03-convenciones.md) §9). | Alta / Obligatorio | `mongo`, `dataset/` |
| **RF-CIC-03** | **Orquestación de Arranque en Frío (*Cold Start*):** Ante una base recién inicializada con datos crudos, el sistema debe ejecutar automáticamente la secuencia coordinada: (1) `sanitizer` publica `curation_started`, inicia la limpieza determinística + inferencia vía `llm-adapter` y reporta cada cambio con `curation.change_applied` al `auditor`; (2) `frontend` y `backend` permiten explorar el catálogo pero restringen recomendaciones y nuevas reseñas informando el estado transitorio; (3) al finalizar, `sanitizer` publica `curation_finished`, y `backend` y `frontend` desbloquean automáticamente la emisión de nuevas reseñas; (4) `recommender` obtiene los datos curados desde `catalog-api`, entrena, persiste su modelo y publica `indexed`; (5) `backend` y `frontend` desbloquean automáticamente las recomendaciones. | Alta / Obligatorio | `mongo`, `sanitizer`, `llm-adapter`, `auditor`, `recommender`, `catalog-api`, `backend`, `frontend`, `rabbitmq` |
| **RF-CIC-04** | **Orquestación de Segundo Arranque (*Warm Start*):** Al reiniciar la plataforma (`docker compose up`) con volúmenes Docker persistidos y datos previamente saneados, todos los microservicios deben detectar el estado saneado previo (el `sanitizer` encuentra la marca de curación y no publica nada; el `recommender` carga su modelo persistido; el estado `indexed` se conserva en el stream), omitir la re-ejecución del proceso pesado de limpieza y la barrida inicial del recomendador, y quedar plenamente operativos en pocos segundos con el `frontend` desbloqueado desde el primer instante. | Alta / Obligatorio | `mongo`, `rabbitmq`, `sanitizer`, `recommender`, `backend`, `frontend` |
| **RF-CIC-05** | **Aislamiento de red y mediación obligatoria de acceso a datos:** El contenedor `frontend` debe operar aislado de la red de datos: no debe tener conectividad de red hacia `mongo` ni capacidad de resolver su nombre de host. Toda consulta o mutación originada en `frontend` debe ser mediada por `backend` (y a través de `catalog-api` / `rabbitmq` / `auditor`). Redes según [contratos/03-convenciones.md](contratos/03-convenciones.md) §8. | Alta / Obligatorio | `frontend`, `backend`, `mongo` |
| **RF-CIC-06** | **Infraestructura base contenerizada oficial:** Tanto MongoDB como RabbitMQ deben desplegarse obligatoriamente mediante sus imágenes oficiales de Docker Hub dentro de `docker-compose.yml`, utilizando volúmenes persistentes para garantizar durabilidad entre reinicios (en `rabbitmq`, con `hostname` fijo para que el volumen se reutilice). | Alta / Obligatorio | `mongo`, `rabbitmq` |

**Criterios de aceptación clave (`RF-CIC`):**
- Ejecutar `docker compose down -v && docker compose up --build` deja el sistema 100 % funcional sin intervención humana.
- Un `docker compose restart` o `docker compose down && docker compose up` posterior (conservando volúmenes) habilita recomendaciones y votos en pocos segundos sin re-sanear ni re-entrenar todo el catálogo.
- Desde el contenedor `frontend`, cualquier intento de resolución DNS o conexión TCP al puerto de `mongo` falla a nivel de red.
- Fuera de alcance: borrar o recrear un solo volumen, y cortar el cold start mientras corre la curación. En los dos casos se reinicia con `docker compose down -v`.

---

### 2.2 `frontend` — Interfaz Web de Usuario y Ruta `/audit` (`RF-FE`)

| ID | Requerimiento | Prioridad | Microservicios / Actores |
| :--- | :--- | :--- | :--- |
| **RF-FE-01** | **Exploración del catálogo cinematográfico:** La interfaz web debe presentar un catálogo navegable/paginado de películas con carátulas (posters), filtros por género y barra de búsqueda por título, funcionando de manera responsiva y fluida. | Alta / Obligatorio | Usuario, `frontend`, `backend`, `catalog-api` |
| **RF-FE-02** | **Ficha de detalle de película y lectura de críticas previas:** Al seleccionar una película, el `frontend` debe mostrar su ficha completa: título, año, duración, géneros, rating de IMDb, director, reparto, sinopsis (`plot` / `fullplot`) y el listado navegable de reseñas y calificaciones históricas de la comunidad almacenadas en la base. | Alta / Obligatorio | Usuario, `frontend`, `backend`, `catalog-api` |
| **RF-FE-03** | **Selector de identidad de usuario (`usr_0001` a `usr_2000`):** La interfaz debe ofrecer un selector simple (dropdown o buscador) que permita elegir el usuario activo del catálogo con el cual se interactúa, actualizando en consecuencia las recomendaciones personalizadas y asociando los nuevos votos/reseñas a dicho perfil. | Alta / Obligatorio | Usuario, `frontend`, `backend` |
| **RF-FE-04** | **Interacción unificada de voto y comentario:** Dentro de la ficha de película, el usuario activo debe poder emitir una calificación entera en escala de 1 a 5 estrellas junto con un texto de reseña en una única acción/envío hacia `backend`, recibiendo confirmación visual de recepción asincrónica sin bloquear la navegación. | Alta / Obligatorio | Usuario, `frontend`, `backend` |
| **RF-FE-05** | **Sección de recomendaciones personalizadas ("Recomendadas para vos"):** En la página principal, una vez que el sistema esté operativo, el `frontend` debe mostrar una sección de películas recomendadas específicamente para el usuario seleccionado en el selector de identidad en función de su historial. | Alta / Obligatorio | Usuario, `frontend`, `backend`, `recommender` |
| **RF-FE-06** | **Sección de películas similares ("Películas similares"):** En la vista de detalle de cada película, una vez operativo el sistema, el `frontend` debe desplegar sugerencias de títulos afines por contenido temático o co-visualización. | Alta / Obligatorio | Usuario, `frontend`, `backend`, `recommender` |
| **RF-FE-07** | **Gestión visual del estado transitorio (*Cold Start*) y desbloqueo automático:** Mientras `sanitizer` y `recommender` no hayan completado su proceso inicial: (a) el `frontend` debe permitir explorar el catálogo, ver posters, leer sinopsis y consultar reseñas previas; (b) debe mostrar indicadores visuales claros informando que la curación e indexación están en curso; (c) debe mantener pausada/restringida la emisión de nuevas valoraciones hasta que finalice la sanitización (`curation_finished`), y deshabilitado o en espera el módulo de recomendaciones hasta que el recomendador esté listo (`indexed`); (d) debe desbloquear automáticamente cada función en cuanto el `backend` informe el estado correspondiente. | Alta / Obligatorio | `frontend`, `backend` |
| **RF-FE-08** | **Ruta oculta de auditoría (`/audit`):** El `frontend` debe implementar la ruta `/audit`, accesible únicamente por URL directa (sin enlaces visibles en menús o barras de navegación públicas), donde el evaluador pueda consultar: (1) tablero con métricas macro consolidadas de anomalías detectadas y saneadas; y (2) explorador de detalles de registros modificados/depurados (tablas, acordeones o paneles con comparativa antes/después y justificaciones de inferencia emitidas por el LLM). | Alta / Obligatorio | Evaluador, `frontend`, `backend`, `auditor` |

**Criterios de aceptación clave (`RF-FE`):**
- Durante el *Cold Start*, navegar el catálogo y abrir fichas funciona sin errores; las recomendaciones y el formulario de voto muestran estado de espera claro y se habilitan automáticamente sin requerir intervención manual: el formulario de voto al finalizar el saneamiento y las recomendaciones al finalizar la indexación.
- No existe ningún enlace visible hacia `/audit` en la navegación pública, pero ingresar manualmente `/audit` muestra métricas macro y detalles antes/después incluyendo casos imputados por el LLM.

---

### 2.3 `backend` — Gateway / BFF y Coordinación hacia el Cliente (`RF-BE`)

Endpoints en [contratos/05-apis.md](contratos/05-apis.md) §1.

| ID | Requerimiento | Prioridad | Microservicios / Actores |
| :--- | :--- | :--- | :--- |
| **RF-BE-01** | **Mediación de consultas de catálogo y reseñas:** `backend` debe exponer los endpoints REST consumidos por `frontend` para listar, buscar y filtrar películas, obtener fichas de detalle, consultar las reseñas de una película y el historial de reseñas de un usuario, delegando las lecturas en `catalog-api`. También sirve la lista de usuarios para el selector, desde su lista fija `user_id → {user_name, user_email}` generada a partir del dataset (sin exponer el email). | Alta / Obligatorio | `frontend`, `backend`, `catalog-api` |
| **RF-BE-02** | **Orquestación de consultas de recomendación:** `backend` debe exponer hacia el `frontend` los endpoints de *"Recomendadas para vos"* (por `user_id`) y *"Películas similares"* (por `movie_id`), consultando a `recommender` (que responde en `< 100 ms`) y completando los datos de cada película con `catalog-api`. | Alta / Obligatorio | `frontend`, `backend`, `recommender`, `catalog-api` |
| **RF-BE-03** | **Exposición del módulo de auditoría (`/audit`):** `backend` debe proveer endpoints dedicados para servir al `frontend` las métricas macro consolidadas y el listado paginado/filtrable de registros detallados de auditoría consultando a `auditor`. | Alta / Obligatorio | `frontend`, `backend`, `auditor` |
| **RF-BE-04** | **Publicación asincrónica de interacciones (voto + reseña):** Al recibir una nueva valoración unificada desde `frontend`, `backend` debe validar la entrada (`user_id` presente en su lista, `movie_id` existente en `catalog-api`, `rating` entero 1–5, comentario de 1 a 2000 caracteres), completar `user_name` y `user_email` desde su lista de usuarios y publicar el mensaje **`review.submitted`** en `rabbitmq`. Responde `202 Accepted` en cuanto el broker confirma la publicación, sin realizar escrituras directas ni síncronas en `mongo`. | Alta / Obligatorio | `frontend`, `backend`, `rabbitmq` |
| **RF-BE-05** | **Seguimiento de estado del ciclo de vida y desbloqueo:** `backend` debe leer el stream `system.state` desde el inicio y seguir escuchándolo (el mismo mecanismo sirve en *Cold Start* y en *Warm Start*), exponiendo el endpoint `GET /api/status`, que el `frontend` consulta periódicamente, para conocer en todo momento si el sistema está saneando, indexando o completamente listo. | Alta / Obligatorio | `backend`, `rabbitmq`, `frontend` |
| **RF-BE-06** | **Control de acceso en servidor durante el *Cold Start*:** Mientras la sanitización no haya finalizado (estados `initializing` y `curation_started`), `backend` debe rechazar con un código HTTP controlado (`503 Service Unavailable`) cualquier petición de emisión de nuevas reseñas, permitiendo únicamente la lectura del catálogo, reseñas previas y estado del sistema. Una vez finalizada la sanitización (estado `curation_finished`), debe aceptar la emisión de reseñas, aunque el recomendador todavía no esté listo. Las solicitudes de recomendaciones se rechazan del mismo modo hasta que el recomendador esté listo (estado `indexed`). | Alta / Obligatorio | `backend`, `frontend` |

**Criterios de aceptación clave (`RF-BE`):**
- `backend` nunca abre conexiones directas hacia `mongo`.
- Enviar un `POST` de reseña mientras la sanitización está en curso es rechazado en el servidor; una vez finalizada la sanitización (aunque el recomendador siga indexando), encola en `rabbitmq` y retorna respuesta de aceptación inmediata.

---

### 2.4 `catalog-api` — Servicio de Catálogo, Reseñas e Ingesta Asincrónica (`RF-CAT`)

Endpoints en [contratos/05-apis.md](contratos/05-apis.md) §2.

| ID | Requerimiento | Prioridad | Microservicios / Actores |
| :--- | :--- | :--- | :--- |
| **RF-CAT-01** | **Consultas del catálogo de películas:** `catalog-api` debe consultar la colección `movies` en `mongo` para ofrecer listado paginado, filtrado por géneros, búsqueda por título y obtención de ficha individual completa, garantizando respuestas consistentes incluso durante el *Cold Start* mediante lectura tolerante de campos aún no saneados (ej. años o duraciones como strings), con las mismas reglas de normalización que el `sanitizer`. | Alta / Obligatorio | `backend`, `catalog-api`, `mongo` |
| **RF-CAT-02** | **Consultas de reseñas e historial de usuarios:** `catalog-api` debe consultar la colección `reviews` en `mongo` para devolver de forma paginada las reseñas de una película determinada y las interacciones previas de un usuario (`usr_0001`–`usr_2000`), excluyendo/tolerando registros corruptos durante la etapa transitoria y sin exponer nunca `user_email`. | Alta / Obligatorio | `backend`, `catalog-api`, `mongo` |
| **RF-CAT-03** | **Provisión de datos curados a `recommender`:** `catalog-api` debe exponer la exportación en streaming (NDJSON) de las calificaciones (`/v1/export/ratings`) y del catálogo de películas (`/v1/export/movies`), disponible desde el estado `curation_finished`, para que `recommender` entrene su modelo. | Alta / Obligatorio | `recommender`, `catalog-api`, `mongo` |
| **RF-CAT-04** | **Consumo asincrónico de `review.submitted` e ingesta en `mongo`:** `catalog-api` debe operar un consumidor de la cola `catalog-api.review-ingest`, activo solo en los estados `curation_finished` e `indexed`, que tome cada reseña emitida por `backend`, verifique la existencia de la película (`movie_id`), guarde `submitted_at` como `date` y persista la reseña en `reviews` con un *upsert* por `(user_id, movie_id)` que conserva la de `submitted_at` más reciente (idempotente ante duplicados y desorden). No escribe en `movies`. | Alta / Obligatorio | `rabbitmq`, `catalog-api`, `mongo` |
| **RF-CAT-05** | **Confiabilidad sin pérdida de mensajes:** El consumidor de `review.submitted` en `catalog-api` debe confirmar (`ACK`) únicamente tras persistir exitosamente en `mongo`, reintentando dentro del proceso ante errores transitorios y enviando a la cola de mensajes muertos (DLQ) los mensajes inválidos, para evitar pérdida silenciosa de votos ante ráfagas o caídas temporales. | Alta / Obligatorio | `rabbitmq`, `catalog-api`, `mongo` |

**Criterios de aceptación clave (`RF-CAT`):**
- Al enviar múltiples reseñas en ráfaga desde el `frontend`, todas se encolan en `rabbitmq` y terminan persistidas en `mongo` sin bloqueos ni duplicación errónea.
- Durante el *Cold Start*, listar películas con datos sucios (ej. año `"2015è"` o género `"Action, Drama"`) no produce errores `500` en `catalog-api`.

---

### 2.5 `sanitizer` y `llm-adapter` — Calidad de Datos y Resolución Semántica (`RF-SAN`)

Forma objetivo de los datos en [contratos/01-modelo-canonico.md](contratos/01-modelo-canonico.md); anomalías medidas en su anexo A.

| ID | Requerimiento | Prioridad | Microservicios / Actores |
| :--- | :--- | :--- | :--- |
| **RF-SAN-01** | **Detección de estado crudo vs. saneado (*Cold* vs. *Warm Start*):** Al iniciar, `sanitizer` debe verificar en `mongo` si existe la marca de curación terminada (colección `curation`). Si existe, debe omitir toda limpieza y llamadas a `llm-adapter` sin publicar nada, asegurando un arranque rápido e idempotente; si no existe, debe ejecutar el flujo completo de curación. | Alta / Obligatorio | `sanitizer`, `mongo` |
| **RF-SAN-02** | **Deduplicación de películas redundantes:** `sanitizer` debe detectar películas duplicadas en la colección `movies` (agrupándolas por `imdb.id`), consolidar el registro canónico preservando la información más completa y reasignar las referencias de `reviews` (`movie_id`) para no romper la integridad referencial antes de eliminar los duplicados. | Alta / Obligatorio | `sanitizer`, `mongo` |
| **RF-SAN-03** | **Normalización de tipos corruptos (años y duraciones):** Debe convertir años almacenados como cadenas corruptas (ej. `"1994"` o `"2015è"`) o negativos a valores numéricos enteros válidos, y normalizar duraciones en formato texto (ej. `"120 min"`, `"1h 30m"`) o inválidas/negativas a enteros positivos consistentes (o `null` cuando no sea recuperable). | Alta / Obligatorio | `sanitizer`, `mongo` |
| **RF-SAN-04** | **Homogeneización de géneros:** Debe transformar géneros almacenados como strings delimitados (ej. `"Action, Drama"`, `"Comedy\|Drama"`) u otros formatos heterogéneos en arreglos de cadenas normalizados (`list[str]`) pertenecientes al catálogo cerrado de 25 géneros, limpiando espacios y duplicados por película. | Alta / Obligatorio | `sanitizer`, `mongo` |
| **RF-SAN-05** | **Normalización de ratings IMDb y limpieza de títulos:** Debe normalizar los puntajes de IMDb a formato numérico homogéneo dentro del rango válido (`0..10`) y eliminar espacios en blanco espurios (al inicio, fin o múltiples intermedios) en los títulos de `movies`. | Alta / Obligatorio | `sanitizer`, `mongo` |
| **RF-SAN-06** | **Clasificación de comentarios spam/basura:** Debe detectar reseñas cuyo texto corresponda a ruido o basura (ej. `"..."`, `""`, `"none"`, `"test"`, caracteres sin contenido semántico) y descartar el texto (`comment = null`) conservando el voto válido, registrando cada acción para auditoría. | Alta / Obligatorio | `sanitizer`, `mongo` |
| **RF-SAN-07** | **Estandarización de fechas a `ISODate`:** Debe parsear fechas almacenadas en `reviews` bajo formatos dispares (strings en distintos formatos, epoch en milisegundos) y convertirlas a tipo fecha estándar `ISODate` de MongoDB, o a `null` cuando no sean recuperables (ej. `"yesterday"`). | Alta / Obligatorio | `sanitizer`, `mongo` |
| **RF-SAN-08** | **Eliminación de reseñas huérfanas:** Debe identificar y eliminar de `reviews` todos los documentos cuyo `movie_id` no corresponda a ninguna película existente en `movies` (tras resolver deduplicaciones), garantizando 100 % de integridad referencial. | Alta / Obligatorio | `sanitizer`, `mongo` |
| **RF-SAN-09** | **Resolución de colisiones de votos duplicados:** Debe detectar múltiples reseñas emitidas por un mismo `user_id` sobre una misma `movie_id` y resolver la colisión bajo un criterio determinístico y auditable (ej. conservar la más reciente o la más informativa/completa, descartando el duplicado). | Alta / Obligatorio | `sanitizer`, `mongo` |
| **RF-SAN-10** | **Resolución semántica obligatoria con LLM (imputación de `rating: null`):** Para reseñas válidas que posean comentario en inglés pero `rating: null` (o faltante), `sanitizer` debe invocar a `llm-adapter`, que encapsula el modelo LLM (un modelo local servido por Ollama), para deducir: (1) una calificación entera obligatoria entre `1` y `5` estrellas; y (2) una breve justificación textual del criterio inferido. `llm-adapter` valida estrictamente el rango `1..5`; `sanitizer` reintenta ante falta de respuesta y, si el adaptador informa que no pudo resolver una reseña, la elimina ([contratos/06-reglas-de-curacion.md](contratos/06-reglas-de-curacion.md) §3). Las reseñas imputadas quedan con `rating_source = llm`. | Alta / Obligatorio | `sanitizer`, `llm-adapter`, `mongo` |
| **RF-SAN-11** | **Emisión de trazabilidad hacia auditoría (`curation.change_applied`):** Por cada anomalía corregida, descartada o imputada, `sanitizer` debe publicar un mensaje `curation.change_applied` en `rabbitmq` (uno por registro, antes de aplicar el cambio en `mongo`) con los campos del registro de auditoría: `record_id` determinista, categoría de anomalía, acción, colección e ID afectado, campo, estado anterior (`before`), estado corregido (`after`), fuente (`rule` / `llm`), justificación del LLM cuando corresponda y fecha. | Alta / Obligatorio | `sanitizer`, `rabbitmq` |
| **RF-SAN-12** | **Emisión de `curation_finished` y persistencia de estado saneado:** Al concluir todas las fases de curación y garantizar la consistencia de `movies` y `reviews` (índices únicos y validador aplicados), `sanitizer` debe publicar el estado `curation_finished` en el stream `system.state` y, una vez confirmado por el broker, registrar la marca de curación terminada en `mongo`. | Alta / Obligatorio | `sanitizer`, `mongo`, `rabbitmq` |
| **RF-SAN-13** | **Anomalías adicionales detectadas en el dataset:** Además de las anteriores, `sanitizer` debe resolver las anomalías medidas que no figuran en el enunciado ([contratos/01-modelo-canonico.md](contratos/01-modelo-canonico.md), anexo A): eliminar las reseñas anónimas o de usuarios inexistentes (`usr_0000`, `user_id` vacío o fuera de `usr_0001`–`usr_2000`), eliminar las películas sin título recuperable, normalizar ratings de reseñas guardados como string, resolver ratings de reseñas fuera de rango y convertir `imdb.votes` guardados como string. | Alta / Obligatorio | `sanitizer`, `mongo` |

**Criterios de aceptación clave (`RF-SAN`):**
- Tras finalizar el agente, cero documentos de `reviews` quedan con `rating` fuera de `1..5` (o `null`) o `movie_id` inexistente, y no existen pares `(user_id, movie_id)` duplicados.
- Todos los campos `year`, `runtime`, `genres` y fechas cumplen su tipo objetivo en `mongo`.
- Los registros imputados por el LLM contienen calificación entera `1..5` y justificación trazable en auditoría.

---

### 2.6 `auditor` — Servicio de Registro y Consulta de Auditoría (`RF-AUD`)

Endpoints en [contratos/05-apis.md](contratos/05-apis.md) §4.

| ID | Requerimiento | Prioridad | Microservicios / Actores |
| :--- | :--- | :--- | :--- |
| **RF-AUD-01** | **Consumo asincrónico de `curation.change_applied`:** `auditor` debe consumir la cola `auditor.curation-changes` en `rabbitmq` para recibir de forma desacoplada y sin pérdida de mensajes todos los cambios aplicados por `sanitizer`. | Alta / Obligatorio | `rabbitmq`, `auditor` |
| **RF-AUD-02** | **Persistencia en `audit_records` (`mongo`):** `auditor` debe almacenar en `mongo` (colección `audit_records`) cada registro recibido, usando `record_id` como identificador para que la inserción sea idempotente, con el esquema de [contratos/01-modelo-canonico.md](contratos/01-modelo-canonico.md) §3.4: categoría de anomalía, acción, colección (`movies` / `reviews`), identificador de documento, campo, valor anterior, valor posterior, fuente (`rule` / `llm`), justificación semántica (si aplica) y fecha. | Alta / Obligatorio | `auditor`, `mongo` |
| **RF-AUD-03** | **Consolidación y consulta de métricas macro:** `auditor` debe calcular y exponer un resumen consolidado con los contadores totales por categoría de anomalía y acción, para todas las categorías de la taxonomía de [contratos/01-modelo-canonico.md](contratos/01-modelo-canonico.md) §3.4.1 (por ejemplo: películas deduplicadas, años normalizados, géneros homogeneizados, ratings IMDb ajustados, comentarios spam descartados, reseñas huérfanas eliminadas, votos duplicados resueltos y notas imputadas por el LLM). | Alta / Obligatorio | `auditor`, `backend`, `mongo` |
| **RF-AUD-04** | **Consulta detallada e inspeccionable para `/audit`:** `auditor` debe exponer endpoints de consulta paginada y filtrable por categoría, colección, acción, fuente o documento que permitan al evaluador inspeccionar en `/audit` casos individuales con comparativa antes/después y las justificaciones generadas por el LLM. | Alta / Obligatorio | `auditor`, `backend`, `frontend` |

**Criterios de aceptación clave (`RF-AUD`):**
- Los contadores del tablero macro en `/audit` coinciden exactamente con los registros almacenados en `audit_records`.
- En *Warm Start*, las métricas y detalles de auditoría siguen disponibles de inmediato desde `mongo`.

---

### 2.7 `recommender` — Motor de Recomendaciones de Baja Latencia (`RF-REC`)

Endpoints en [contratos/05-apis.md](contratos/05-apis.md) §3.

| ID | Requerimiento | Prioridad | Microservicios / Actores |
| :--- | :--- | :--- | :--- |
| **RF-REC-01** | **Activación por `curation_finished` y carga desde `catalog-api`:** En *Cold Start*, `recommender` debe esperar a que el stream `system.state` indique `curation_finished`; entonces debe obtener el catálogo limpio y las calificaciones saneadas desde la exportación de `catalog-api` para ejecutar su fase inicial de entrenamiento/indexación. | Alta / Obligatorio | `rabbitmq`, `recommender`, `catalog-api` |
| **RF-REC-02** | **Precomputación de modelos y publicación de `indexed`:** Durante su fase de inicialización, `recommender` debe precomputar las matrices de afinidad, embeddings/vectores de similitud o modelos en memoria RAM, persistir los artefactos en su volumen y, recién después, publicar el estado `indexed` en el stream `system.state`. | Alta / Obligatorio | `recommender`, `rabbitmq` |
| **RF-REC-03** | **Inicialización acelerada en *Warm Start*:** Ante reinicios posteriores con artefactos persistidos y estado `indexed`, `recommender` debe recargar sus estructuras precomputadas en memoria en pocos segundos, sin volver a ejecutar la barrida completa inicial y sin publicar nada. | Alta / Obligatorio | `recommender`, `backend` |
| **RF-REC-04** | **Generación de recomendaciones personalizadas y por similitud:** Debe exponer consultas diferenciadas para: (a) **Recomendadas para un usuario** (`usr_0001`–`usr_2000`) en base a su historial de calificaciones/preferencias, contemplando estrategia de respaldo (*fallback* por popularidad ponderada o contenido) si el usuario tiene pocas o nulas interacciones; y (b) **Películas similares** dada una película de referencia, basadas en afinidad temática o patrones de co-visualización. | Alta / Obligatorio | `backend`, `recommender` |
| **RF-REC-05** | **Garantía de baja latencia (`< 100 ms`):** Todas las peticiones HTTP de recomendación deben resolverse directamente sobre índices, matrices o listas precomputadas en memoria con tiempo de respuesta objetivo **`< 100 ms`**. Queda estrictamente prohibido reentrenar modelos o calcular similitudes completas contra todo el catálogo durante el ciclo de una petición HTTP. | Alta / Obligatorio | `recommender`, `backend` |

**Criterios de aceptación clave (`RF-REC`):**
- Los endpoints de recomendación personalizada y películas similares responden en `< 100 ms` tras la inicialización.
- Cuando un usuario emite una nueva reseña, el recomendador puede incorporar progresivamente la señal en segundo plano (mensaje opcional `review.stored`, sin bloquear peticiones HTTP), o mantener coherencia de recomendaciones sin degradar latencia.

---

### 2.8 Funcionalidades Deseables con LLM en la Experiencia de Usuario (`RF-LLM`)

*(Categoría: Valor Agregado / Ideal según Sección 8 y Rúbrica de Evaluación del Enunciado)*

Funciones de valor agregado implementadas mediante servicios dedicados (`translator` y `chatbot`) y endpoints en `llm-adapter`, consumidos a través de `backend`.

| ID | Requerimiento | Prioridad | Microservicios / Actores |
| :--- | :--- | :--- | :--- |
| **RF-LLM-01** | **Traducción dinámica multilingüe de contenidos:** El sistema debe integrar un LLM que permita traducir dinámicamente al español (u otro idioma seleccionable desde la interfaz) los textos recuperados en inglés de la base de datos —específicamente descripciones, sinopsis (`plot` / `fullplot`) y reseñas de la comunidad—, preservando preferentemente los títulos originales de las películas y nombres propios. | Deseable / Valor Agregado | Usuario, `frontend`, `backend`, `translator`, `llm-adapter` |
| **RF-LLM-02** | **Asistente cinéfilo conversacional (chat interactivo):** El `frontend` debe incorporar una interfaz de chat donde el usuario pueda realizar consultas en lenguaje natural (ej. *"Recomiéndame una película de ciencia ficción de los años 90 con un giro inesperado"*, *"¿Qué tienen en común Inception e Interstellar?"*) y recibir respuestas fundamentadas con conocimiento del catálogo real de DCIC-Flix26 y justificación de las sugerencias. | Deseable / Valor Agregado | Usuario, `frontend`, `backend`, `chatbot`, `catalog-api`, `recommender`, `llm-adapter` |

---

## 3. Matriz de Trazabilidad (Requerimientos ↔ Microservicios ↔ Mensajes ↔ Rúbrica)

| Grupo de RF | Microservicios / Componentes Involucrados | Mensajes / Colas `rabbitmq` | Criterio de Rúbrica Asociado (Peso) |
| :--- | :--- | :--- | :--- |
| **`RF-CIC-01` .. `RF-CIC-06`** | `docker-compose`, `mongo`, `rabbitmq`, `frontend`, `backend`, `sanitizer`, `recommender` | `system.state` | **Orquestación y redes en Docker (20%)** |
| **`RF-SAN-01` .. `RF-SAN-13`** | `sanitizer`, `llm-adapter`, `mongo` | `curation.change_applied`, `system.state` | **Agente de limpieza e integración LLM (25%)** |
| **`RF-AUD-01` .. `RF-AUD-04`** | `auditor`, `mongo`, `backend`, `frontend` (`/audit`) | `curation.change_applied` | **Agente de limpieza e integración LLM (25%)** *(auditoría `/audit`)* |
| **`RF-REC-01` .. `RF-REC-05`** | `recommender`, `catalog-api`, `backend` | `system.state`, `review.stored` (opcional) | **Motor de recomendaciones (25%)** |
| **`RF-FE-01` .. `RF-FE-08`** | `frontend`, `backend`, `catalog-api`, `recommender`, `auditor` | `system.state` (a través de `backend`) | **Frontend, UX y funciones LLM (20%)** |
| **`RF-LLM-01`** | `frontend`, `backend`, `translator`, `llm-adapter` | — | **Frontend, UX y funciones LLM (20%)** *(nivel excelente 9–10)* |
| **`RF-LLM-02`** | `frontend`, `backend`, `chatbot`, `catalog-api`, `recommender`, `llm-adapter` | — | **Frontend, UX y funciones LLM (20%)** *(nivel excelente 9–10)* |
| **`RF-BE-04`, `RF-CAT-04` .. `RF-CAT-05`** | `backend`, `rabbitmq`, `catalog-api`, `mongo` | `review.submitted` | **Mensajería asincrónica RabbitMQ (5%)** |

---

## 4. Diagrama

El [diagrama](https://drive.google.com/file/d/15rnB0FvwGGQBK9Aoipsnz2Hxuurrs3Va/view) refleja estos RF y los contratos:

- Nombres técnicos de la §1.1.
- Mensajes de RabbitMQ con sus nombres de [contratos/04-mensajes.md](contratos/04-mensajes.md), y el stream `system.state` en lugar de los eventos sueltos.
- Conexiones HTTP, incluida `backend` → `auditor` para `/audit` (`RF-FE-08`, `RF-BE-03`, `RF-AUD-03/04`), `backend` → `translator` → `llm-adapter` para traducción dinámica (`RF-LLM-01`), `backend` → `chatbot` → `catalog-api` / `recommender` / `llm-adapter` para el chat cinéfilo (`RF-LLM-02`), y el LLM detrás de `llm-adapter`.
- Una leyenda con las redes Docker ([contratos/03-convenciones.md](contratos/03-convenciones.md) §8), que muestra que `frontend` no alcanza a `mongo` (`RF-CIC-05`).

Implementado en código para `RF-LLM-01` (`backend` → `translator` → `llm-adapter`) y `RF-LLM-02` (`backend` → `chatbot` → `catalog-api` / `recommender` / `llm-adapter`). Queda pendiente exportar e incluir esa actualización en el diagrama visual.
