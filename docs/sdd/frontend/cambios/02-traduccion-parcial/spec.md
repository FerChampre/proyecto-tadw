# Cambio 02 — Aviso de traducción parcial

**Estado:** implementado e incorporado a [spec.md](../../spec.md) (§19.3, §19.5, F27 y B11) el 2026-12-08. Este documento queda como historial: vale lo que dice `spec.md`.

## 1. Motivo

El backend dejó de devolver todo en inglés cuando falla un solo texto ([05-apis.md](../../../../contratos/05-apis.md) §1.1, [cambio 03 del `backend`](../../../backend/cambios/03-traduccion-parcial/spec.md)). Ahora traduce lo que puede, deja el resto en inglés y lo indica con `Content-Language: es, en`.

Hoy el aviso de idioma (F27) toma solo el primer valor del encabezado. Con `es, en` diría "Traducido con IA" y no avisaría que hay textos en inglés.

## 2. Qué cambia en el aviso de idioma (§19.3, F27)

El frontend lee **todos** los valores de `Content-Language`, separados por coma, y de cada uno se queda con el idioma principal (`es-AR` cuenta como `es`). Solo con la interfaz en español:

| `Content-Language` | Aviso |
|---|---|
| solo `es` | "Traducido con IA" (sin cambios) |
| `es` y otro idioma (por ejemplo `es, en`) | "Traducido con IA" y, al lado, "Algunos textos se muestran en inglés: no se pudieron traducir." |
| sin `es`, o ausente | "Se muestra en inglés: la traducción no está disponible en este momento." (sin cambios) |

- **El aviso parcial va en el mismo lugar que los otros**: junto a la sinopsis y arriba de la lista de reseñas (de la ficha y del usuario).
- **Conserva la etiqueta de la IA**, porque parte del contenido sí lo tradujo la IA.
- **No es un error y no bloquea nada.**
- **Siguen igual** las reglas de cuándo no se muestra (interfaz en inglés, sin sinopsis, página vacía, contenido del idioma anterior).
- **No se marca qué texto quedó en inglés**: se ve al leerlo, y marcarlo pediría un campo por texto en las vistas del contrato.

## 3. Escenario nuevo

| # | Escenario | Resultado |
|---|---|---|
| B11 | Ficha y reseñas en español con `Content-Language: es, en` | Sinopsis y reseñas como vienen, cada una con "Traducido con IA" y "Algunos textos se muestran en inglés…", sin "Se muestra en inglés: la traducción no está disponible…". |
