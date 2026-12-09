# `translator` — Cambio 01: respuesta parcial cuando falla `llm-adapter`

**Estado:** implementado el 2026-12-08 (tareas en [tasks.md](tasks.md)).
**Cómo se lee.** Este documento describe solo lo que cambia respecto de la especificación base ([spec.md](../../spec.md)). Todo lo que no se menciona sigue igual. El contrato es [05-apis.md](../../../../contratos/05-apis.md) §6.

---

## 1. Motivo

Hoy, si un lote hacia `llm-adapter` falla (timeout, `503`/`5xx` o rechazo de configuración), `POST /v1/translate` responde `503`/`500` para todo el pedido. Eso pasa aunque otros ítems ya estuvieran en caché o en lotes anteriores terminados. El `backend` recibe el error y muestra todo en inglés.

Ejemplo: una página con 9 reseñas traducidas en visitas anteriores y 1 nueva sale entera en inglés si el adaptador no responde por la nueva.

Con este cambio, el `translator` devuelve lo que pudo resolver y marca el resto con un error por ítem. Así el `backend` muestra traducido lo que se pudo ([cambio 03 del `backend`](../../../backend/cambios/03-traduccion-parcial/spec.md)).

---

## 2. Requisitos modificados

### Requirement: Delegación en lote con resultado parcial (modifica "Delegación en lote, espera cancelable en segundo plano y apagado ordenado")

Cuando un lote hacia `llm-adapter` falla:
- sus ítems MUST volver con `text: null` y un error por ítem;
- los lotes pendientes del mismo pedido no se intentan, para no alargar la respuesta, y sus ítems también MUST volver con error;
- lo mismo vale para los pedidos concurrentes que esperaban el mismo texto por *singleflight*.

El error por ítem es:
- `unavailable`: indisponibilidad (timeout de `LLM_ADAPTER_TIMEOUT_S`, `503`/`5xx`, error de conexión, apagado del servicio);
- `internal_error`: cualquier otro caso (rechazo de configuración de `llm-adapter`, fallo inesperado).

`invalid_output` sigue igual: el lote respondió, pero ese ítem vino ilegible.

Código de respuesta:
- si al menos un ítem tiene `text` (de caché o recién traducido), el servicio MUST responder `200 OK` con todos los ítems en el orden recibido;
- si ningún ítem tiene `text` y algún lote falló, MUST responder como antes: `503 dependency_unavailable` con `Retry-After` (indisponibilidad) o `500 internal_error` (configuración);
- si ningún ítem tiene `text` y todos los errores son `invalid_output`, responde `200 OK`, como antes.

Sin cambios:
- la cancelación del pedido por el cliente sigue respondiendo `503` sin esperar los lotes;
- los errores nunca se guardan en caché;
- los lotes en curso siguen ejecutándose en segundo plano y persisten sus traducciones.

Logs:
- `warn` cuando falla un lote, con la cantidad de ítems afectados y la causa;
- el log del pedido suma `failed` (ítems de lotes fallidos) y pasa a `warn` si es mayor que cero.

#### Scenario: Un ítem en caché y el adaptador caído
- **WHEN** un pedido trae 2 ítems, el primero está en caché y `llm-adapter` responde `503` para el segundo
- **THEN** el servicio responde `200 OK`: el primero con `cached: true, error: null`, y el segundo con `text: null, cached: false, error: "unavailable"`

#### Scenario: Falla el segundo lote
- **WHEN** un pedido de 3 ítems sin caché se parte en 2 lotes (`LLM_BATCH_SIZE = 2`) y el segundo falla por indisponibilidad
- **THEN** el servicio responde `200 OK` con los 2 primeros traducidos (y guardados en caché) y el tercero con `error: "unavailable"`; al repetir el pedido, solo el tercero va a `llm-adapter`

#### Scenario: Nada resuelto
- **WHEN** ningún ítem está en caché y `llm-adapter` no responde
- **THEN** el servicio responde `503 dependency_unavailable` con `Retry-After`, como antes

#### Scenario: Rechazo de configuración con un ítem en caché
- **WHEN** un ítem está en caché y `llm-adapter` rechaza el lote del otro por configuración
- **THEN** el servicio responde `200 OK` con el ítem en caché y el otro con `error: "internal_error"`

---

## 3. Sin cambios

Siguen igual el formato del pedido, las validaciones, la clave y la política de caché, el *singleflight*, el apagado ordenado y las variables de entorno.
