# `translator` — Cambio 01: tareas

Partición de [plan.md](plan.md).

| # | Tarea | Estado |
|---|---|---|
| C1.1 | `Service.Translate`: error por ítem (`unavailable` / `internal_error`) en vez de cortar el pedido; error solo si no hay ningún `text`; `Stats.Failed` | ✅ |
| C1.2 | `warn` al fallar un lote; log del pedido con `failed` | ✅ |
| C1.3 | Tests de servicio y de router (parcial, nada resuelto, configuración, reintento, apagado) | ✅ |
| C1.4 | `go test ./...` y `go vet ./...` | ✅ |
| C1.5 | Prueba de integración con el binario real y un `llm-adapter` falso, junto con el cambio 03 del `backend` | ✅ |

## Verificación

- `go vet ./...` y `go test -race ./...` en `golang:1.24`.
- **C1.5:** prueba de punta a punta, sin compose ni modelo, con los handlers reales del `backend` y su cliente HTTP, el binario real del `translator` con SQLite, y un `llm-adapter` falso que responde bien, `503`, más lento que `LLM_ADAPTER_TIMEOUT_S` o con un `invalid_output`. Pasaron los 7 escenarios:
  - todo traducido: `es`;
  - adaptador caído: las reseñas en caché siguen traducidas y la nueva queda en inglés (`es, en`);
  - adaptador lento: el mismo resultado parcial, en unos 1 s;
  - adaptador caído y nada en caché: `503` en el `translator` y `en` en el `backend`;
  - un texto ilegible: el resto traducido;
  - al volver el adaptador, la recarga completa la página y solo pide el texto que faltaba;
  - ficha con `plot` en caché y `fullplot` nuevo: `es, en`.

  Los logs `warn` no contienen textos. La prueba no está en el repo porque cruza dos servicios.
