# `translator` — Cambio 01: plan

Implementa [spec.md](spec.md).

## Archivos

```text
translator/internal/translation/service.go   # Translate: errores por ítem en vez de cortar; códigos y conteo Failed
translator/internal/translation/service_test.go
translator/internal/httpapi/router.go        # log del pedido con failed (warn si > 0)
translator/internal/httpapi/router_test.go
```

## Cómo

1. **Errores por ítem en `Service.Translate`.** Hoy, al esperar los ítems pendientes, el primer `entry.err` corta el pedido (`return nil, stats, err`). Pasa a anotar ese ítem como resuelto con error:
   - el código sale de `batchErrorCode(err)`: `unavailable` si `errors.Is(err, client.ErrUnavailable)` y `internal_error` si no;
   - se guarda el primer error de lote para decidir el código de respuesta;
   - se sigue esperando al resto de los ítems.
2. **Respuesta.** Al armar la salida se cuentan los ítems con `text`. Si hubo un error de lote y no hay ninguno con `text`, `Translate` devuelve ese error y el router responde `503`/`500` como hoy. Si no, devuelve los ítems sin error y el router responde `200`.
3. **Sin cambios en `fetchAndPersistBatches`**, salvo un `warn` con los ítems afectados y la causa. Hoy ya marca el lote fallido y los pendientes con el mismo error (`failInflight`), y los lotes anteriores ya quedaron resueltos y guardados.
4. **`Stats.Failed`** cuenta los ítems de salida con error de lote; `Invalid` sigue contando solo los `invalid_output`. El router lo agrega al log del pedido y lo sube a `warn` cuando es mayor que cero.
5. **La cancelación por el cliente** (`ctx.Done()` mientras espera) sigue devolviendo `ctx.Err()`.

## Tests

- **`service_test.go`:**
  - el test del segundo lote fallido pasa a esperar un `200` con los dos primeros traducidos y el tercero `unavailable`, y que el reintento pida solo el tercero;
  - el test de apagado pasa a esperar el primer ítem traducido y el segundo `unavailable`;
  - tests nuevos: caché más adaptador caído (`unavailable`), nada resuelto (devuelve `ErrUnavailable`), rechazo de configuración con un ítem en caché (`internal_error`).
- **`router_test.go`:** `200` parcial por HTTP (con el log en `warn` y `failed`), y los `503`/`500` siguen saliendo cuando no hay nada resuelto.
