# `backend` â€” Cambio 02: Endpoint `/api/chat`, `features.chat`, precisiÃ³n de milisegundos y endurecimiento

**Estado:** implementado entre `97e0b65` (chatbot), `7e86824` (precisiÃ³n de milisegundos en `review.submitted`), `2ccf018` (`features.chat` + usuario no-root en Docker) y `a2e211c` (cascada de timeouts en Compose).  
**CÃ³mo se lee.** Este documento describe **Ãºnicamente lo que cambia o se agrega** respecto de la especificaciÃ³n base ([spec.md](../../spec.md)) y del [Cambio 01](../01-traduccion-e-hidratacion/spec.md).

---

## 1. Requisitos aÃ±adidos o modificados

### Requirement: ExposiciÃ³n de `features.chat` en `GET /api/status`
El campo `features` de `GET /api/status` SHALL incluir `"chat": <bool>` ademÃ¡s de `"vote"` y `"recommendations"`, resultando `{"vote": bool, "recommendations": bool, "chat": bool}`. `features.chat` y `stateTracker.CanChat()` MUST ser `true` Ãºnicamente cuando `state == "indexed"` y `false` en `initializing`, `curation_started` y `curation_finished`.

#### Scenario: ProgresiÃ³n de `features.chat` en `/api/status`
- **WHEN** el estado pasa de `curation_started` a `curation_finished` y luego a `indexed`
- **THEN** `GET /api/status` devuelve `features.chat: false` en los dos primeros y `features.chat: true` reciÃ©n en `indexed`

### Requirement: Endpoint conversacional `POST /api/chat` (`RF-LLM-02`)
El servicio SHALL exponer `POST /api/chat` (`405 Method Not Allowed` con `Allow: POST` para otros mÃ©todos). En cada respuesta MUST incluir `Vary: Cookie` y `Content-Language: <lang>` resuelto desde la cookie `lang` (`es` o `en`).
- **Gate de estado:** si `!stateTracker.CanChat()` (todo estado distinto de `indexed`), MUST responder `503 Service Unavailable`, cabecera `Retry-After`, `error.code: "not_ready"` y `error.details.state` con el estado actual.
- **ValidaciÃ³n estricta (`parseAndValidateChat`):** MUST leer como mÃ¡ximo `256 KiB` (`maxChatBodyBytes`), exigir cuerpo no vacÃ­o, decodificar JSON rechazando campos desconocidos (`DisallowUnknownFields`) y datos posteriores al objeto JSON, validar `message` recortado con longitud entre `1` y `1000` runas (`details.field: "message"`), `history` con como mÃ¡ximo `20` turnos donde cada turno tenga `role` en `{"user", "assistant"}` y `content` recortado entre `1` y `2000` runas (`details.field: "history"`), y `user_id` opcional que (si no es vacÃ­o tras recortar) MUST cumplir `users.IsValidFormat` y `users.Exists` (`details.field: "user_id"` â†’ `400 invalid_request`).
- **DelegaciÃ³n en `chatbot`:** superada la validaciÃ³n, MUST reenviar `{message, history, user_id, lang}` a `chatbot POST /v1/chat` con timeout `CHATBOT_TIMEOUT_S`. Ante Ã©xito responde `200 OK` con `{reply, movies}` (normalizando `movies == nil` a `[]`); si `chatbotClient == nil` o `chatbot` falla/agota timeout, MUST responder `503 dependency_unavailable` con cabecera `Retry-After`.

#### Scenario: Rechazo `503 not_ready` antes de completar el indexado
- **WHEN** el estado es `curation_finished` y se envÃ­a `POST /api/chat`
- **THEN** el backend responde `503 Service Unavailable` con `Retry-After`, `error.code: "not_ready"` y `details.state: "curation_finished"` antes de validar el payload

#### Scenario: ValidaciÃ³n de entrada en `POST /api/chat`
- **WHEN** el estado es `indexed` y se envÃ­a `POST /api/chat` con `message` vacÃ­o, campo desconocido, mÃ¡s de 20 mensajes en `history`, rol distinto de `user`/`assistant` o `user_id: "usr_9999"`
- **THEN** el backend responde `400 Bad Request` con `error.code: "invalid_request"` y `details.field` indicando el campo invÃ¡lido

#### Scenario: Respuesta exitosa con tarjetas normalizadas
- **WHEN** el estado es `indexed` y `chatbot` responde `200 OK`
- **THEN** el backend devuelve `200 OK` con `Content-Language` acorde a la cookie `lang`, `Vary: Cookie`, `reply` y `movies` (siempre un arreglo JSON, nunca `null`)

### Requirement: PrecisiÃ³n de milisegundos en marcas temporales de `review.submitted`
`BuildReviewSubmittedMessage` MUST formatear `emitted_at` y `submitted_at` truncados a milisegundos usando `time.RFC3339Nano` en UTC (`.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano)`), preservando los milisegundos para coincidir con la precisiÃ³n de fechas BSON en MongoDB y evitar que actualizaciones consecutivas de una misma reseÃ±a en el mismo segundo fallen la guarda `$date < submittedAt` en `catalog-api`.

#### Scenario: Dos reseÃ±as seguidas dentro del mismo segundo
- **WHEN** un usuario envÃ­a dos reseÃ±as sobre la misma pelÃ­cula separadas por `250 ms`
- **THEN** ambos mensajes `review.submitted` llevan timestamps con milisegundos diferenciables en `submitted_at` y `emitted_at`

### Requirement: Endurecimiento del contenedor y variables de `chatbot` / cascada de timeouts
- `backend/Dockerfile` MUST crear un usuario sin privilegios (`appuser`, UID `10001`) y ejecutar el proceso bajo `USER appuser`.
- `config` SHALL leer `CHATBOT_URL` (por defecto `http://chatbot:8000`) y `CHATBOT_TIMEOUT_S` (entero positivo en segundos, por defecto `25` en cÃ³digo).
- En `docker-compose.yml`, la cascada de timeouts queda alineada para que el proxy no corte antes que el servicio interno: `nginx proxy_read_timeout = 70s` > `backend TRANSLATOR_TIMEOUT_S = 55` / `CHATBOT_TIMEOUT_S = 45` > `translator (48s)` / `chatbot (35s)`.
