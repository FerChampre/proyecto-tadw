# Plan técnico — Cambio 01: Cascada de timeouts, `features.chat`, accesibilidad y ajustes de integración

**Estado:** implementado en `7478b89`, `a2e211c`, `fb4dcb6` y `2ccf018`. Complementa al diseño base ([design.md](../../design.md)).

---

## 1. Archivos alcanzados

```text
chatbot/
└── Dockerfile                                    # Documentado: adduser -D -u 10001 appuser + USER appuser

docker-compose.yml                                # backend CHATBOT_TIMEOUT_S="45"; chatbot LLM_ADAPTER_TIMEOUT_S="35"
frontend/
├── nginx/default.conf.template                   # proxy_read_timeout 70s
├── src/components/
│   ├── ChatDrawer.tsx                            # aria-modal="true", focus trap Tab/Shift+Tab, focus restore,
│   │                                             # FailedTurn.turnId anti-doble-user, canChat = features.chat
│   ├── ChatDrawer.messages.ts                    # Voseo rioplatense ("Recomendame...")
│   ├── ChatDrawer.test.tsx                       # Tests de focus trap, aria-modal, reemplazo tras 503 y voseo
│   └── headerContext.tsx                         # Eliminado openChat sin uso
├── src/state/status.tsx & statusLogic.ts         # Soporte features.chat en estado del sistema
└── tests/system/
    ├── chat.test.ts                              # NUEVO: smoke test end-to-end contra POST /api/chat
    └── support/schemas.ts                        # chatResponseShape + chat boolean en statusShape

backend/internal/state/state.go                   # Features.Chat = true solo en Indexed
recommender/
├── Dockerfile, pyproject.toml, uv.lock, .python-version  # Unificado a Python 3.13 + uv 0.13
└── app/engine/content_model.py & app/api/routes.py       # SearchIndex CSC, q opcional con filtros, limit=8
```

---

## 2. Decisiones técnicas clave

1. **Alineación completa de la cascada de timeouts:** fijar `nginx (70s) > backend (45s) > chatbot (35s)` evita que una inferencia lenta de `qwen2.5:0.5b` (o reintentos dentro del presupuesto de Gemini) termine en `504 Gateway Timeout` HTML desde Nginx antes de que `chatbot`/`backend` respondan JSON.
2. **Focus trap nativo en `ChatDrawer.tsx`:** implementado sin agregar dependencias npm (manteniendo las 5 dependencias de producción), capturando elementos enfocables visibles (`FOCUSABLE_SELECTOR`) dentro del `<aside>` y guardando `previousFocusRef` al abrir para restaurar el foco al cerrar.
3. **Deduplicación de turno fallido (`FailedTurn.turnId`):** guarda el `id` del mensaje `user` que falló; al enviar un mensaje nuevo (`appendUser = true`), filtra ese `turnId` tanto de `turns` en pantalla como de `historyToSend`, manteniendo intacta la lógica de *Reintentar* (`appendUser = false`).
4. **Habilitación explícita vía `features.chat`:** alinear `ChatDrawer` con `features.chat` de `GET /api/status` elimina la suposición implícita de que chat y recomendaciones siempre comparten exactamente la misma bandera.
5. **`SearchIndex` CSC + `q=""` con filtros:** la vista CSC acelera el producto interno por término de consulta en `/v1/search`, y exigir al menos un filtro (`q` OR `genre` OR `year_from` OR `year_to`) habilita directamente la relajación del Paso 2 de `chatbot`.
