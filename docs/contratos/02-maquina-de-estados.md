# 02 — Máquina de estados del sistema (cold start y warm start)

Define en qué estado está el sistema, quién lo cambia, cómo lo conoce cada servicio y qué habilita cada estado. Cubre RF-CIC-03, RF-CIC-04, RF-BE-05, RF-BE-06 y RF-SAN-01/12.

---

## 1. Alcance

El enunciado define dos escenarios, los dos con el compose entero: el **cold start** (primer `docker compose up`, volúmenes vacíos) y el **warm start** (`docker compose up` posterior, volúmenes persistidos). Esta máquina cubre:

- cold start y warm start;
- caídas y reinicios de contenedores **sin pérdida de volúmenes**, por ejemplo un servicio que se cae porque sus dependencias todavía no están listas;
- un cold start interrumpido (Ctrl+C) y vuelto a levantar.

**Fuera de alcance:** borrar o recrear **un solo volumen**, sobre todo el de Mongo. En ese caso la solución es `docker compose down -v`, y se documenta en el README como limitación conocida.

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
    curation_started --> curation_started : T1 (sanitizador reiniciado a mitad)
    curation_started --> curation_finished : T2
    curation_finished --> indexed : T3
    curation_finished --> curation_started : T1 (raro)
```

| # | De → A | Publica | Cuándo |
|---|---|---|---|
| T1 | `initializing`, `curation_started` o `curation_finished` → `curation_started` | sanitizador | Arranca y **no está la marca de curación** (§5). Desde `initializing` es el cold start. Desde `curation_started`, el sanitizador se cayó o se cortó el cold start a mitad. Desde `curation_finished`, el corte cayó justo entre publicar y guardar la marca (una ventana de milisegundos). |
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

Lo usa **solo el sanitizador** para decidir al arrancar si tiene que curar. Si no hay marca, los datos se acaban de cargar desde el dataset (los scripts de `initdb.d` solo corren con el volumen vacío) o la curación anterior no terminó; los dos casos se resuelven volviendo a curar.

---

## 6. Comportamiento de cada servicio

### Sanitizador

No lee el stream.

```text
si existe la marca: terminar sin publicar nada                 # warm start
si no:
    publicar curation_started                                  # T1
    curar (pasos idempotentes) + índices únicos + validador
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

### Reglas de orden

Estas dos reglas son las que permiten que nadie tenga que retroceder ni revisar el stream:

1. **Sanitizador: publicar `curation_finished` y recién después guardar la marca.** Si existe la marca, el anuncio ya salió. Por eso el sanitizador no necesita leer el stream.
2. **Recomendador: guardar el modelo en el volumen y recién después publicar `indexed`.** Si el estado es `indexed`, el modelo está guardado. Por eso el recomendador nunca necesita retroceder.

---

## 7. Qué habilita cada estado

| Funcionalidad | `initializing` / `curation_started` | `curation_finished` | `indexed` |
|---|---|---|---|
| Catálogo, fichas, reseñas previas, estado y `/audit` | ✅ (lectura tolerante) | ✅ | ✅ |
| Emitir voto y reseña | ❌ 503 | ✅ 202 | ✅ 202 |
| Recomendaciones | ❌ 503 | ❌ 503 | ✅ |

El 503 lleva en el cuerpo el estado actual, para que el frontend muestre el mensaje adecuado.

La tabla depende **solo del estado**, no de si el recomendador ya está listo. En un warm start el estado es `indexed` desde el primer instante, pero el recomendador puede tardar unos segundos en cargar el modelo desde su volumen, y mientras tanto responde `503 not_ready`. El backend no reenvía ese error: responde `503 dependency_unavailable`, igual que si el recomendador no respondiera, y el frontend muestra las recomendaciones como "cargando" ([05-apis.md](05-apis.md) §1).

---

## 8. Escenarios cubiertos

| Escenario | Qué pasa |
|---|---|
| Cold start | `initializing` → T1 → T2 → T3 |
| Warm start | El sanitizador ve la marca y no publica. El recomendador carga su modelo y no publica. El estado es `indexed` desde el primer instante. |
| Un servicio se cae al arrancar y se reinicia | Relee el stream y reacciona al estado actual. |
| Se corta el cold start durante la curación | Al volver a levantar, T1 otra vez, curación de nuevo (sin efectos dobles), T2, T3. |
| Se corta el cold start durante el entrenamiento | La marca existe, así que el sanitizador no hace nada. El recomendador no tiene modelo: entrena y hace T3. |
| El recomendador se cae y se reinicia (con su volumen) | Carga su modelo y el estado sigue en `indexed`. |
| Hay votos pendientes en la cola al apagar | Persisten en RabbitMQ y `catalog-api` los procesa al ver `curation_finished` o `indexed`. |

---

## 9. Mensaje de estado

Campo `state` (`curation_started` | `curation_finished` | `indexed`; `initializing` nunca se publica) más los campos comunes a todos los mensajes. Esquema completo en [04-mensajes.md](04-mensajes.md) §5.1.

---

## 10. Requisitos del compose

- Volúmenes para Mongo, RabbitMQ y el modelo del recomendador.
- `hostname: rabbitmq` fijo.
- El stream `system.state` declarado en el archivo de definiciones de RabbitMQ.
- `depends_on` con `condition: service_healthy` hacia Mongo y RabbitMQ, y `restart: on-failure` en los servicios.

---

## 11. Decisiones

| # | Pregunta | Decisión |
|---|---|---|
| **V1** | ¿En qué estado se habilitan los votos? | En **`curation_finished`**: el enunciado pide pausar las reseñas "hasta que el catálogo adquiera consistencia" (§4.A.3), y eso ocurre al terminar la curación, sin esperar al recomendador. |
| **V2** | ¿Qué pasa si una dependencia falla (el LLM, Mongo, RabbitMQ o `catalog-api`)? | **No hay estado de error.** Cada llamada tiene un **timeout** y, si falla, se **reintenta con backoff exponencial con tope**. Los valores se configuran por variable de entorno. Mientras tanto el estado no cambia: por ejemplo, queda en `curation_started` mientras el LLM no responda, y `/audit` y los logs muestran el progreso. Los reintentos se hacen dentro del proceso y no reiniciando el contenedor: así no se pierde el trabajo hecho y no se vuelve a curar desde el principio. Qué hacer con una reseña cuya respuesta del LLM sigue siendo inválida después de varios intentos se define en las reglas de curación. |
