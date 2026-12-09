# Plan técnico — Cambio 02: Endpoint `/api/chat`, `features.chat`, precisión temporal y endurecimiento

**Estado:** implementado en `97e0b65`, `7e86824`, `2ccf018` y `a2e211c`. Complementa al diseño base ([design.md](../../design.md)) y al [Cambio 01](../01-traduccion-e-hidratacion/plan.md).

---

## 1. Archivos creados y modificados

```text
backend/
├── Dockerfile                           # adduser -D -u 10001 appuser + USER appuser
├── cmd/backend/main.go                  # Inyecta HTTPChatbotClient en Dependencies
└── internal/
    ├── config/config.go                 # CHATBOT_URL y CHATBOT_TIMEOUT_S (default 25s)
    ├── state/state.go                   # Features.Chat, CanChat() = (current == Indexed)
    ├── clients/chatbot.go               # NUEVO: ChatbotClient, HTTPChatbotClient (POST /v1/chat)
    ├── httpapi/
    │   ├── chat.go                      # NUEVO: handleChat, parseAndValidateChat
    │   └── router.go                    # Ruta POST /api/chat + ChatbotClient en Dependencies
    └── messaging/publisher.go           # BuildReviewSubmittedMessage con Truncate(Millisecond) + RFC3339Nano

docker-compose.yml                       # TRANSLATOR_TIMEOUT_S=55, CHATBOT_TIMEOUT_S=45
```

---

## 2. Decisiones técnicas clave

1. **Separación de flags `recommendations` vs `chat`:** agregar `Features.Chat` en `internal/state` desacopla al frontend de inferir disponibilidad del chat a partir de `features.recommendations`, permitiendo habilitar o deshabilitar ambos flujos de manera explícita desde el contrato `/api/status`.
2. **Validación defensiva en el gateway (`parseAndValidateChat`):** limita el cuerpo a `256 KiB` con `http.MaxBytesReader`, aplica `DisallowUnknownFields()`, verifica ausencia de tokens extra tras el primer objeto JSON, acota longitudes en runas UTF-8 (`message <= 1000`, `history <= 20` turnos con `content <= 2000`) y valida `user_id` contra `users.Store` antes de consumir presupuesto del servicio `chatbot`.
3. **Alineación de precisión temporal con MongoDB (`publisher.go`):** dado que MongoDB almacena fechas BSON con resolución de milisegundos, serializar con `time.RFC3339` truncaba al segundo anterior y provocaba descartes espurios en `catalog-api` al editar reseñas rápidamente; truncar a milisegundos con `time.RFC3339Nano` alinea ambos extremos.
4. **Ejecución no-root y timeouts escalonados:** correr con `appuser` (UID `10001`) mantiene un binario estático mínimo en Alpine sin privilegios de `root`, y los timeouts de `docker-compose.yml` aseguran respuestas JSON `503` controladas antes de que `nginx` (`70s`) devuelva `504`.
