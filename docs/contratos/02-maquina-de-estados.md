# 02 — Máquina de estados del sistema (cold start y warm start)

Define en qué estado está el sistema, quién lo cambia, cómo lo conoce cada servicio y qué habilita cada estado. Cubre RF-CIC-03, RF-CIC-04, RF-BE-05, RF-BE-06 y RF-SAN-01/12.

---

## 1. Alcance

El enunciado define dos escenarios, los dos con el compose entero: el **cold start** (primer `docker compose up`, volúmenes vacíos) y el **warm start** (`docker compose up` posterior, volúmenes persistidos). Esta máquina cubre:

- cold start y warm start;
- caídas y reinicios de contenedores **sin pérdida de volúmenes**, por ejemplo un servicio que se cae porque sus dependencias todavía no están listas;
- un cold start interrumpido (Ctrl+C) **después** de que terminó la curación, por ejemplo durante el entrenamiento del recomendador.

**Fuera de alcance**, en los dos casos la solución es `docker compose down -v` y se documenta en el README como limitación conocida:
- borrar o recrear **un solo volumen**, sobre todo el de Mongo;
- cortar el cold start **mientras corre la curación** (Ctrl+C, un error inesperado del sanitizador o un contenedor que se cae): no se garantiza que volver a levantar retome la curación.

---

## 2. Estados

| Estado | Significado |
|---|---|
| `initializing` | Stream vacío: nadie publicó todavía (primer arranque). **No es un mensaje**: ningún servicio lo publica; es el valor del estado mientras el stream no tiene mensajes. |
| `curation_started` | Curación en curso; los datos pueden estar sucios. |
| `curation_finished` | Datos curados; el recomendador todavía no tiene modelo. |
| `indexed` | Datos curados y modelo de recomendación listo. |

---

## 3. Transiciones

```mermaid
stateDiagram-v2
    [*] --> initializing
    initializing --> curation_started : T1
    curation_started --> curation_finished : T2
    curation_finished --> indexed : T3
```

| # | De → A | Publica | Cuándo |
|---|---|---|---|
| T1 | `initializing` → `curation_started` | sanitizador | Arranca y **no está la marca de curación** (§5): es el cold start. Si la curación se corta a mitad y el sanitizador vuelve a arrancar, publica `curation_started` otra vez, pero ese caso está fuera de alcance (§1). |
| T2 | `curation_started` → `curation_finished` | sanitizador | Terminó la curación. |
| T3 | `curation_finished` → `indexed` | recomendador | Guardó el modelo en su volumen y lo tiene cargado en memoria. |

**Nunca se retrocede desde `indexed`.** Para eso habría que perder el volumen de Mongo, que está fuera de alcance.

**El warm start no publica ningún mensaje:** el stream ya termina en `indexed`.

---

## 4. Dónde vive el estado: stream `system.state` en RabbitMQ

Una cola común no sirve, porque **consumir un mensaje lo borra**, y si hay varios lectores se reparten los mensajes. Un **stream** de RabbitMQ (en la imagen oficial desde la versión 3.9, por AMQP y sin plugins) es un log de solo escritura al final: **leer no borra**, y quien se suscribe desde `first` recibe el historial y después, en la misma suscripción, los mensajes nuevos en vivo. No hay carrera entre leer el estado y suscribirse a los cambios.

| Aspecto | Definición |
|---|---|
| Declaración | En el archivo de definiciones de RabbitMQ (`load_definitions`), que el broker carga al arrancar. Existe antes de que se conecte cualquier servicio y no hay pasos manuales (RF-CIC-01). |
| Estado inicial | El archivo de definiciones no puede precargar mensajes: `initializing` es el stream vacío. |
| Cálculo del estado | Cada servicio lee desde `first` y sigue escuchando. **El estado es el último mensaje**, o `initializing` si no hay ninguno. |
| Persistencia | Volumen para `/var/lib/rabbitmq` **y `hostname: rabbitmq` fijo**. Sin el hostname fijo, cada contenedor nuevo arranca con el stream vacío y **hasta un warm start normal pierde el estado**. |
| Publicación | Mensajes persistentes con *publisher confirms*. |
| Consumo (AMQP 0.9.1) | `basic.qos` con prefetch > 0, ack manual y el argumento `x-stream-offset: first`. |

Cada servicio **reacciona al estado actual con acciones idempotentes**, no a eventos sueltos. Así no importa en qué orden arranquen los servicios, ni si releen el historial después de un reinicio.

---

## 5. Marca de curación en Mongo

El sanitizador guarda en la colección `curation` un documento que **solo existe cuando la curación terminó y ya se anunció**:

```json
{ "_id": "current", "finished_at": "2026-12-01T14:03:20Z" }
```

Lo usa **solo el sanitizador** para decidir al arrancar si tiene que curar. Si no hay marca, los datos se acaban de cargar desde el dataset (los scripts de `initdb.d` solo corren con el volumen vacío) y hay que curar. Si en cambio la curación anterior se cortó a mitad, está fuera de alcance (§1).

---

## 6. Comportamiento de cada servicio

### Sanitizador

No lee el stream.

```text
si existe la marca: terminar sin publicar nada                 # warm start
si no:
    publicar curation_started                                  # T1
    curar + índices únicos + validador
    publicar curation_finished y esperar la confirmación       # T2
    guardar la marca
```

### Recomendador

```text
si el estado es initializing o curation_started: esperar
si es curation_finished o indexed:
    si hay modelo en el volumen: cargarlo
    si no: pedir la exportación a catalog-api, entrenar y guardar en el volumen
    si el estado es curation_finished: publicar indexed        # T3
```

### `catalog-api`

| Estado | Acción |
|---|---|
| `initializing` o `curation_started` | Lectura tolerante (modelo canónico §5). Consumidor de reseñas detenido: los mensajes esperan en la cola. |
| `curation_finished` o `indexed` | Arranca el consumidor de reseñas. Así el sanitizador y `catalog-api` nunca escriben a la vez. |

### `backend`

Calcula el estado (§4), habilita las funcionalidades según la §7 y se lo informa al frontend.

### `auditor`

No depende del estado: consume los registros de auditoría desde que arranca y sirve `/audit` siempre.

### `translator`

No lee el stream: responde bajo demanda desde su caché SQLite en volumen local y delega las traducciones nuevas (`es`) en `llm-adapter`. `backend` lo invoca recién desde `curation_finished`.

### `chatbot`

No lee el stream ni persiste estado: resuelve `POST /v1/chat` combinando datos reales de `catalog-api` y `recommender` con inferencia en `llm-adapter`. `backend` habilita el chat (`features.chat`) recién desde `indexed`.

### Reglas de orden

Estas dos reglas son las que permiten que nadie tenga que retroceder ni revisar el stream:

1. **Sanitizador: publicar `curation_finished` y recién después guardar la marca.** Si existe la marca, el anuncio ya salió. Por eso el sanitizador no necesita leer el stream.
2. **Recomendador: guardar el modelo en el volumen y recién después publicar `indexed`.** Si el estado es `indexed`, el modelo está guardado. Por eso el recomendador nunca necesita retroceder.

---

## 7. Qué habilita cada estado

| Funcionalidad | `initializing` / `curation_started` | `curation_finished` | `indexed` |
|---|---|---|---|
| Catálogo, fichas, reseñas previas, estado y `/audit` | ✅ (lectura tolerante) | ✅ | ✅ |
| Traducción dinámica (cookie `lang=es`) | ⚠ `200` `Content-Language: en` | ✅ `200` `Content-Language: es` (`es, en` si algún texto no se pudo traducir) | ✅ `200` `Content-Language: es` (`es, en` si algún texto no se pudo traducir) |
| Emitir voto y reseña | ❌ 503 | ✅ 202 | ✅ 202 |
| Recomendaciones (`features.recommendations`) | ❌ 503 | ❌ 503 | ✅ |
| Asistente cinéfilo (`POST /api/chat`, `features.chat`) | ❌ 503 | ❌ 503 | ✅ |

El 503 lleva en el cuerpo el estado actual, para que el frontend muestre el mensaje adecuado.

La tabla depende **solo del estado**, no de si el recomendador ya está listo. En un warm start el estado es `indexed` desde el primer instante, pero el recomendador puede tardar unos segundos en cargar el modelo desde su volumen, y mientras tanto responde `503 not_ready`. El backend no reenvía ese error: responde `503 dependency_unavailable`, igual que si el recomendador no respondiera, y el frontend muestra las recomendaciones como "cargando" ([05-apis.md](05-apis.md) §1).

---

## 8. Escenarios cubiertos

| Escenario | Qué pasa |
|---|---|
| Cold start | `initializing` → T1 → T2 → T3 |
| Warm start | El sanitizador ve la marca y no publica. El recomendador carga su modelo y no publica. El estado es `indexed` desde el primer instante. |
| Un servicio se cae al arrancar y se reinicia | Relee el stream y reacciona al estado actual. |
| Se corta el cold start durante el entrenamiento | La marca existe, así que el sanitizador no hace nada. El recomendador no tiene modelo: entrena y hace T3. |
| El recomendador se cae y se reinicia (con su volumen) | Carga su modelo y el estado sigue en `indexed`. |
| Hay votos pendientes en la cola al apagar | Persisten en RabbitMQ y `catalog-api` los procesa al ver `curation_finished` o `indexed`. |

---

## 9. Mensaje de estado

Campo `state` (`curation_started` | `curation_finished` | `indexed`; `initializing` nunca se publica) más los campos comunes a todos los mensajes. Esquema completo en [04-mensajes.md](04-mensajes.md) §5.1.

---

## 10. Requisitos del compose

- Volúmenes para Mongo, RabbitMQ, el modelo del recomendador y la caché del traductor.
- `hostname: rabbitmq` fijo.
- El stream `system.state` declarado en el archivo de definiciones de RabbitMQ.
- `depends_on` con `condition: service_healthy` hacia Mongo y RabbitMQ, y `restart: on-failure` en los servicios.

---

## 11. Decisiones

| # | Pregunta | Decisión |
|---|---|---|
| **V1** | ¿En qué estado se habilitan los votos? | En **`curation_finished`**: el enunciado pide pausar las reseñas "hasta que el catálogo adquiera consistencia" (§4.A.3), y eso ocurre al terminar la curación, sin esperar al recomendador. |
| **V2** | ¿Qué pasa si una dependencia falla (el LLM, Mongo, RabbitMQ o `catalog-api`)? | **No hay estado de error.** Cada llamada tiene un **timeout** y, si falla, se **reintenta con backoff exponencial con tope**. Los valores se configuran por variable de entorno. La excepción es el `503` de `llm-adapter` al sanitizador, que se reintenta con una espera fija de 5 s ([03-convenciones.md](03-convenciones.md) §6). Mientras tanto el estado no cambia: por ejemplo, queda en `curation_started` mientras el LLM no responda, y `/audit` y los logs muestran el progreso. Los reintentos se hacen dentro del proceso y no reiniciando el contenedor: así no se pierde el trabajo hecho y no se vuelve a curar desde el principio. Que el LLM no pueda resolver una reseña no es una falla de dependencia: el sanitizador hace un solo intento y elimina esa reseña ([06-reglas-de-curacion.md](06-reglas-de-curacion.md) §3). |
