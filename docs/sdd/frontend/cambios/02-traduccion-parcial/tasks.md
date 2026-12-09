# Cambio 02 — Tareas

Partición de [plan.md](plan.md). Sigue la numeración del [cambio 01](../01-idiomas-y-rediseno/tasks.md), a partir de T26.

| # | Tarea | Estado |
|---|---|---|
| T26 | `ContentLanguageNotice`: todos los valores de `Content-Language` y estado "parcial"; mensaje en los dos idiomas | ✅ |
| T27 | Tests B11 en la ficha y en las reseñas del usuario | ✅ |
| T28 | Incorporar el cambio a `spec.md` (§19.3, F27, B11) | ✅ |
| T29 | `npm test`, `npm run typecheck` y `npm run lint` | ✅ |

## Verificación

`npm test` (485 tests, con los B11 nuevos en `MoviePage.test.tsx` y `UserPage.test.tsx`), `npm run typecheck` y `npm run lint`, sin errores.
