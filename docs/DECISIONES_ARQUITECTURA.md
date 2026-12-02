# Decisiones de arquitectura

Resumen de las discusiones de diseño del equipo (chat de claude.ai). El diagrama vigente está en Drive (ver `CLAUDE.md`). Si este documento y el diagrama no coinciden, vale el diagrama, y conviene actualizar esto.

## Servicios y acceso a MongoDB

Regla general: **se separa por propiedad de los datos y por patrón de carga, no por consumidor.** Cada colección tiene un único escritor en cada momento. Por ahora Mongo corre sin autenticación y el aislamiento lo da la red; los usuarios con permisos mínimos quedan pendientes (ver [contratos/03-convenciones.md](contratos/03-convenciones.md) §9).

| Servicio | Accede a Mongo | Rol |
|---|---|---|
| `ms_Sanitizador` (+ `IA_sanitizador`) | Sí, `readWrite` | Curación en el cold start: deduplica, normaliza, purga e imputa ratings con IA. Trabaja sobre el esquema físico "sucio". |
| `catalog_api` | Sí | Lecturas del catálogo por HTTP y escritura de reseñas desde un proceso consumidor de RabbitMQ. Es el único dueño de `reviews` después de la curación. `movies` queda de solo lectura: no se guardan estadísticas de reseñas. |
| `ms_auditor` | Sí | Registros de auditoría y su lectura para `/audit`. |
| `ms_backend` (gateway) | No | Arma las páginas. Lee de `catalog_api` y del recomendador, y publica los votos en RabbitMQ (responde `202 Accepted`). |
| `ms_Recomendador` | No | Obtiene los datos con un contrato de exportación de `catalog_api` (`/v1/export/ratings`, `/v1/export/movies`), entrena y responde desde memoria (objetivo < 100 ms). |
| chat cinéfilo (si se hace) | No | Tools MCP de dominio contra `catalog_api` y el recomendador, nunca directo a Mongo. |

- **Descartado: `recomendador-db-api`.** Era una separación por consumidor, porque duplicaba el conocimiento del esquema de `movies` y `reviews`. Se reemplazó por los endpoints de exportación en `catalog_api`.
- **Por qué el recomendador no lee directo:** no es dueño de ningún dato. Leer directo lo ataría al esquema físico. El contrato de exportación es versionado y lo saca de la red de datos.
- **Por qué la curación sí accede directo:** su trabajo es justamente arreglar el esquema físico, y es dueña de esa transformación.
- `reviews` tiene dos escritores, separados en el tiempo: primero la curación y después `catalog_api`. Lo garantiza la regla del enunciado de pausar los votos durante la curación. Además, el consumidor de `catalog_api` no empieza a consumir hasta que `system_state.curation == done`.

## IA en la curación

- Se recomendó **unir el sanitizador determinístico con la parte de IA en un solo servicio de curación**, y usar el LLM "como función" (lote → salida estructurada `{rating, justificación}` → validar → escribir con un update condicional `{_id, rating: null}`) en lugar de un agente con MCP. Los motivos: integridad, auditoría completa por construcción, reproducibilidad del cold start, y que la rúbrica penaliza las dependencias superfluas. En el diagrama actual `IA_sanitizador` sigue como componente aparte.
- Si se usan tools, deben ser **de dominio y acotadas**, no genéricas (`find`/`update` libres). No usar el MCP oficial de Mongo dentro del sistema; sirve solo como herramienta de desarrollo.
- El prompt injection no es un requisito del enunciado. No presentarlo como amenaza central; como mucho, mencionarlo en una línea del README.

## Comunicación: HTTP vs RabbitMQ

- **Consultas** (quien llama necesita la respuesta ya) → **HTTP**: backend → `catalog_api`, backend → recomendador, estado para el frontend.
- **Comandos o eventos** (sin esperar respuesta, o con consumidores desconocidos) → **RabbitMQ**: ingesta de votos y reseñas (lo exige el enunciado), `evento_sanitizacion_lista`, `evento_recomendador_listo` y, opcionalmente, `review.created` para actualizar el recomendador de forma incremental.
- No hacer RPC sobre RabbitMQ para las consultas: agrega latencia y complejidad, y la rúbrica menciona el "acoplamiento innecesario". Las réplicas detrás de un nombre DNS de Compose o de un balanceador ya dan desacoplamiento espacial. No agregar réplicas "por si acaso", pero mantener los servicios HTTP stateless.
- Confiabilidad de la cola de votos: cola durable, `delivery_mode=2`, publisher confirms, ack manual después de escribir en Mongo, DLQ para los mensajes inválidos y consumidor idempotente con un upsert por `(user_id, movie_id)`.
- Si se persiste RabbitMQ en un volumen, fijar `hostname: rabbitmq`. Si no, cada contenedor nuevo tiene otro nombre de nodo y arranca con datos vacíos.

## Estado del sistema (cold y warm start)

> **Actualización:** el equipo decidió que el estado viva en RabbitMQ y no en una colección `system_state` de Mongo, como se había propuesto en el chat. El detalle está en [contratos/02-maquina-de-estados.md](contratos/02-maquina-de-estados.md).

- Estados: `initializing` (stream vacío) → `curation_started` → `curation_finished` → `indexed`, sin retrocesos desde `indexed`. Los dos primeros los publica el sanitizador, que decide solo a partir de la marca de curación en Mongo: sin marca, cura; con marca, no publica nada. `indexed` lo publica el recomendador después de guardar su modelo en el volumen. Los votos se habilitan en `curation_finished` y las recomendaciones en `indexed`. No hay estado de error: las dependencias se llaman con timeout y reintentos con backoff.
- El estado vive en un **stream** de RabbitMQ (`system.state`), declarado en el archivo de definiciones del broker. Cada mensaje es una foto completa del estado. Los servicios leen desde `first` y siguen escuchando en la misma suscripción, así que no hay carrera entre leer el estado y suscribirse.
- Cada servicio reacciona al **estado actual** con acciones idempotentes, no a eventos sueltos.
- Alcance: compose entero (cold y warm start), reinicios de contenedores sin pérdida de volúmenes y cold start interrumpido. Borrar un solo volumen queda fuera de alcance y se resuelve con `docker compose down -v`.

## Datos corruptos al exponerlos (GraphQL u otro)

Durante el cold start, `catalog_api` sirve datos sucios, porque el enunciado exige poder navegar el catálogo mientras corre la curación. Se combinan tres cosas:
1. **Esquema nullable salvo la identidad** (`id`, `movieId` non-null). `rating`, `year`, `runtime` e `imdbRating` son nullable. Un `[Review!]!` con un solo documento roto anula la respuesta entera.
2. **Capa de mapeo** entre el repositorio y los resolvers: normaliza lo que es seguro, devuelve `null` lo que no puede interpretar y descarta (con log) solo los documentos sin identidad. Aplica las mismas reglas de normalización que el sanitizador, verificadas con casos de prueba comunes (cada servicio elige su lenguaje, así que no hay código compartido).
3. **Validator `$jsonSchema` en Mongo** (`collMod`, `validationLevel: "strict"`), aplicado por el sanitizador como último paso de la curación. Su usuario necesita el privilegio `collMod`.

## Seguridad y redes

- `frontend_net`: frontend y backend. `app_net`: backend, `catalog_api`, recomendador, curación, auditor, chat y rabbitmq. `data_net` (`internal: true`): Mongo y los servicios con acceso a Mongo.
- Si el LLM es una API externa, la curación necesita además una red con salida a internet.
- Índices: el **sanitizador** crea los índices únicos (`reviews (user_id, movie_id)`, `movies (imdb.id)`) y el validador `$jsonSchema` al terminar la curación, con los duplicados ya resueltos. Ver [contratos/01-modelo-canonico.md](contratos/01-modelo-canonico.md) §6.

## Diferencias entre el chat y el diagrama actual

- La auditoría la escribe `auditor`, que consume `curation.change_applied` publicado por el `sanitizer`. En el chat la escribía el sanitizador directo en `audit_log`.
- El estado no vive en una colección `system_state` de Mongo, como en el chat, sino en el stream `system.state` de RabbitMQ, y el diagrama lo muestra así.
- El diagrama usa los nombres técnicos de [contratos/03-convenciones.md](contratos/03-convenciones.md) §1 (`ms_backend` → `backend`, `ms_Sanitizador` → `sanitizer`, etc.). Este documento conserva los nombres del chat.
