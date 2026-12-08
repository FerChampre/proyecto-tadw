# 04 — Mensajes (RabbitMQ)

Define la topología de RabbitMQ, el formato de cada mensaje y las garantías de entrega. La semántica del estado del sistema está en [02-maquina-de-estados.md](02-maquina-de-estados.md).

---

## 1. Nombres

| Elemento | Convención | Ejemplo |
|---|---|---|
| Exchange | Sustantivo del dominio | `reviews`, `curation` |
| Routing key | `<entidad>.<hecho_en_pasado>` | `review.submitted` |
| Cola | `<servicio-consumidor>.<propósito>` | `catalog-api.review-ingest` |
| Cola de mensajes muertos | `<cola>.dlq` | `catalog-api.review-ingest.dlq` |

Correspondencia con los nombres que usaba antes el diagrama:

| Antes (diagrama) | Ahora |
|---|---|
| `reseña` | `review.submitted` |
| `evento-reg-audit` | `curation.change_applied`. No es un evento de estado: es un hecho de la curación ("se aplicó este cambio") que el auditor consume de forma desacoplada. El sanitizador no sabe quién lo lee. |
| `evento_sanitizacion_lista`, `evento_recomendador_listo` | Mensajes del stream `system.state` (estados `curation_finished` e `indexed`). |

## 2. Topología

**Todo se declara en el archivo de definiciones de RabbitMQ**, que el broker carga al arrancar: exchanges, colas, bindings y el usuario de la aplicación. Ningún servicio declara ni modifica la topología, y no hay pasos manuales (RF-CIC-01).

| Exchange (tipo) | Routing key | Cola (tipo) | Productor → consumidor |
|---|---|---|---|
| *(default)* | `system.state` | `system.state` (**stream**) | `sanitizer`, `recommender` → `backend`, `catalog-api`, `recommender` |
| `reviews` (topic) | `review.submitted` | `catalog-api.review-ingest` (quorum) | `backend` → `catalog-api` |
| `reviews` (topic) | `review.stored` | `recommender.review-updates` (quorum) | `catalog-api` → `recommender` (**opcional**, §5.4) |
| `curation` (topic) | `curation.change_applied` | `auditor.curation-changes` (quorum) | `sanitizer` → `auditor` |
| `dlx` (direct) | `<cola>` | `<cola>.dlq` (quorum) | Recibe los mensajes muertos de las colas quorum de trabajo (§2.2). |

### 2.1 Tipos de cola

| Tipo | Qué es | Para qué lo usamos |
|---|---|---|
| quorum | Cola durable que guarda los mensajes en disco. Cada mensaje lo recibe **un** consumidor y se borra cuando este hace el ack. | Trabajo que hay que procesar una sola vez: reseñas (`review.*`) y registros de auditoría. |
| stream | Log al que solo se agregan mensajes al final. Leer **no borra**: cada lector lleva su propia posición y puede releer desde el principio. | El estado del sistema (`system.state`), que leen varios servicios y que releen al reiniciarse. |

### 2.2 Mensajes muertos: DLX y DLQ

Un mensaje **muerto** (*dead letter*) es uno que la cola no puede entregar con éxito: el consumidor lo rechazó sin reencolarlo (por ejemplo, porque el JSON es inválido, §4) o superó el límite de reentregas. Si no se configura nada, RabbitMQ lo descarta y se pierde.

- **Dead-letter exchange (DLX):** el exchange al que RabbitMQ reenvía los mensajes muertos de una cola. Se configura en cada cola con el argumento `x-dead-letter-exchange`. El nuestro se llama `dlx`.
- **`x-dead-letter-routing-key`:** la routing key con la que se reenvía el mensaje. Usamos el nombre de la cola de origen, para que `dlx` lo mande a la DLQ que le corresponde.
- **Dead-letter queue (DLQ):** la cola donde terminan esos mensajes, `<cola>.dlq`. Ningún servicio la consume: sirve para revisar a mano qué falló, sin perder el mensaje y sin trabar la cola original.

Recorrido de una reseña inválida: `catalog-api` la rechaza en `catalog-api.review-ingest` → RabbitMQ la reenvía al exchange `dlx` con la routing key `catalog-api.review-ingest` → queda en la cola `catalog-api.review-ingest.dlq`.

Las colas quorum tienen además un **límite de reentregas** (`x-delivery-limit`, fijado en 5): un mensaje que hace caer al consumidor una y otra vez también termina en la DLQ en vez de trabar la cola.

**Solo las colas quorum de trabajo** (`catalog-api.review-ingest`, `recommender.review-updates` y `auditor.curation-changes`) declaran `x-dead-letter-exchange: dlx` y `x-dead-letter-routing-key: <cola>`. Las DLQ no lo declaran, porque no tienen a dónde reenviar. El stream `system.state` tampoco: los streams **no admiten mensajes muertos**, porque leerlos no consume ni rechaza nada.

## 3. Formato común

Todos los mensajes son JSON (`content_type: application/json`), persistentes (`delivery_mode: 2`) y siguen las reglas de JSON de [03-convenciones.md](03-convenciones.md) §3. Todos comparten estos campos:

| Campo | Tipo | Descripción |
|---|---|---|
| `message_id` | string (UUID) | Identifica el mensaje en logs y trazas. |
| `schema_version` | int | Empieza en `1`. Un consumidor rechaza (a la DLQ) una versión que no conoce. |
| `emitted_by` | string | Nombre técnico del servicio que publica. |
| `emitted_at` | string (fecha) | Momento de publicación. |

## 4. Garantías de entrega

| Lado | Regla |
|---|---|
| Productor | Usa *publisher confirms*. Un mensaje se considera enviado **cuando el broker lo confirma**, no antes. |
| Consumidor | **Ack manual después** de completar el efecto (escribir en Mongo, actualizar su estado en memoria). |
| Error transitorio (Mongo o una dependencia que no responde) | No hace ack; reintenta dentro del proceso con backoff ([03-convenciones.md](03-convenciones.md) §6). |
| Error permanente (JSON inválido, `schema_version` desconocida, regla de negocio violada) | `reject` sin reencolar: el mensaje va a la DLQ y se registra en el log. |
| Duplicados | RabbitMQ garantiza entrega **al menos una vez**: todo consumidor es **idempotente** (§5). |

## 5. Mensajes

### 5.1 Estado del sistema — stream `system.state`

Lo publican `sanitizer` y `recommender`; lo leen `backend`, `catalog-api` y `recommender` desde `first`. El `sanitizer` no lo lee y el `auditor` no depende de él. Semántica completa en [02-maquina-de-estados.md](02-maquina-de-estados.md).

| Campo | Tipo | Descripción |
|---|---|---|
| *(comunes)* | | `emitted_by`: `sanitizer` o `recommender`. |
| `state` | string | `curation_started` \| `curation_finished` \| `indexed`. `initializing` nunca se publica: es el estado mientras el stream está vacío. |

```json
{ "message_id": "…", "schema_version": 1, "emitted_by": "sanitizer",
  "emitted_at": "2026-12-01T14:03:22Z", "state": "curation_finished" }
```

### 5.2 Reseña emitida — `review.submitted`

`backend` → `catalog-api`. El backend valida el pedido, completa nombre y email desde su lista de usuarios (D2/D9) y publica. **Responde `202` al frontend recién cuando el broker confirma**; si el broker no confirma dentro del timeout, responde `503 dependency_unavailable`.

| Campo | Tipo | Regla |
|---|---|---|
| *(comunes)* | | `emitted_by`: `backend`. |
| `movie_id` | string (hex) | Película existente (el backend lo verifica contra `catalog-api` antes de publicar). |
| `user_id` | string | `usr_0001` a `usr_2000`, presente en la lista del backend. |
| `user_name` | string | Lo completa el backend. |
| `user_email` | string | Lo completa el backend. |
| `rating` | int | `1..5`. |
| `comment` | string | Entre 1 y 2000 caracteres, sin contar espacios al inicio y al final. |
| `submitted_at` | string (fecha) | Momento en que el backend aceptó la reseña. Pasa a ser `date` en `reviews`. |

**Consumidor (`catalog-api`):** consume solo con el estado en `curation_finished` o `indexed`. Hace un *upsert* por `(user_id, movie_id)` **solo si `submitted_at` es más reciente** que el guardado, así que un duplicado o un mensaje que llega desordenado no pisa un voto más nuevo. Después hace el ack. Si la película ya no existe, el mensaje va a la DLQ.

### 5.3 Cambio de curación — `curation.change_applied`

`sanitizer` → `auditor`. **Un mensaje por cada registro de auditoría**: un campo cambiado o un documento eliminado.

| Campo | Tipo | Descripción |
|---|---|---|
| *(comunes)* | | `emitted_by`: `sanitizer`. |
| `record` | object | Registro de auditoría con los campos de [01-modelo-canonico.md](01-modelo-canonico.md) §3.4 (`record_id`, `category`, `action`, `collection`, `document_id`, `field`, `before`, `after`, `source`, `justification`, `llm_input`, `occurred_at`). |

**`record_id` es determinista**: se calcula a partir de `collection`, `document_id`, `field` y `category` (por ejemplo, con un UUID v5). Si el mismo mensaje llega dos veces (la entrega es "al menos una vez", y el sanitizador reenvía el mensaje si se le cae la conexión antes de la confirmación), el auditor no lo duplica.

**Orden en el sanitizador: publicar el registro (con confirmación) y recién después aplicar el cambio en Mongo** (RF-SAN-11). Así ningún cambio llega a Mongo sin su registro confirmado.

**Consumidor (`auditor`):** inserta el registro con `_id = record_id`. Si ya existe (error de clave duplicada), lo considera hecho y hace el ack. Así las métricas de `/audit` cuadran exactamente con lo aplicado (RF-AUD).

`before` y `after` llevan los valores tal como estaban o quedaron: strings, números, listas u objetos, con las fechas en ISO y los IDs en hex.

### 5.4 Reseña guardada — `review.stored` (opcional)

`catalog-api` → `recommender`. Solo si el recomendador incorpora votos nuevos de forma incremental (criterio de aceptación de RF-REC). Si se usa, `catalog-api` lo publica después de guardar la reseña.

| Campo | Tipo | Descripción |
|---|---|---|
| *(comunes)* | | `emitted_by`: `catalog-api`. |
| `movie_id` | string (hex) | |
| `user_id` | string | |
| `rating` | int | `1..5` |
| `date` | string (fecha) | La `date` guardada en la reseña. |

**Consumidor (`recommender`):** actualiza su modelo en memoria de forma idempotente (el último `date` por `(user_id, movie_id)` gana).
