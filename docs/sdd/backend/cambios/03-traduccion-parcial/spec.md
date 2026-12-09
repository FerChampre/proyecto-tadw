# `backend` — Cambio 03: traducción parcial de ficha y reseñas

**Estado:** implementado el 2026-12-08 (tareas en [tasks.md](tasks.md)).
**Cómo se lee.** Este documento describe solo lo que cambia respecto de la especificación base ([spec.md](../../spec.md)) y del [cambio 01](../01-traduccion-e-hidratacion/spec.md). Todo lo que no se menciona sigue igual. El contrato es [05-apis.md](../../../../contratos/05-apis.md) §1.1.

---

## 1. Motivo

El cambio 01 hizo la traducción "todo o nada" por respuesta (`translateAllStrictly`): si un solo texto de la ficha (`plot`/`fullplot`) o de la página de reseñas fallaba, se devolvía todo en inglés para no mezclar idiomas. Se decidió cambiarlo: lo que se pudo traducir se muestra traducido, lo que no queda en el inglés original, y el frontend avisa que hay textos sin traducir.

Va junto con el [cambio 01 del `translator`](../../../translator/cambios/01-traduccion-parcial/spec.md), que deja de responder `503` cuando algún ítem se pudo resolver.

---

## 2. Requisitos modificados

### Requirement: Traducción dinámica de ficha y reseñas, parcial cuando hace falta (reemplaza el último punto de "Traducción dinámica de ficha y reseñas con degradación elegante a inglés" del cambio 01)

Cuando `lang == "es"` y la traducción está habilitada, el servicio pide los textos a `translator` igual que antes. Después:
- **Si la llamada falla** (transporte, timeout de `TRANSLATOR_TIMEOUT_S`, estado distinto de `200` o cantidad de ítems distinta de la pedida), MUST registrar un `warn` y responder `200 OK` con el original completo y `Content-Language: en`, como antes.
- **Si la llamada responde**, MUST reemplazar cada texto por su traducción cuando el ítem vuelve con `error: null` y `text` no vacío. Los demás conservan el texto original.
  - Si todos se tradujeron: `Content-Language: es`.
  - Si se tradujeron algunos: `Content-Language: es, en`, más un `warn` con la cantidad de traducidos y sin traducir (sin los textos).
  - Si no se tradujo ninguno: el original completo con `Content-Language: en` y un `warn`, igual que una falla.
- Nunca responde `503` por la traducción (sin cambios).

#### Scenario: Una reseña de la página no se pudo traducir
- **WHEN** un cliente pide `GET /api/movies/{movie_id}/reviews` con `lang=es` y `translator` devuelve la primera reseña traducida y la segunda con `error: "unavailable"`
- **THEN** el backend responde `200 OK` con `Content-Language: es, en`, la primera reseña en español y la segunda con su `comment` original en inglés

#### Scenario: Se tradujo la sinopsis corta pero no la larga
- **WHEN** un cliente pide `GET /api/movies/{movie_id}` con `lang=es` y `translator` traduce `plot` pero devuelve `fullplot` con error
- **THEN** el backend responde `200 OK` con `Content-Language: es, en`, `plot` en español y `fullplot` en inglés

#### Scenario: No se tradujo nada
- **WHEN** `translator` responde `200` con todos los ítems con error, o responde `503`, o agota el timeout
- **THEN** el backend responde `200 OK` con el original completo y `Content-Language: en`
