# `frontend` — Tareas

Partición de [plan.md](plan.md) en tareas chicas y verificables. Cada tarea dice qué cubre de [spec.md](spec.md) y **qué la da por terminada**.

## Cómo se trabaja una tarea

1. Leer las secciones de la spec y del plan que indica la tarea.
2. Escribir primero los tests de "Cierra con": tienen que fallar.
3. Implementar lo mínimo para que pasen.
4. Correr `npm test`, `npm run typecheck` y `npm run lint`.
5. Marcar la tarea con ✅ en la tabla.

Si al implementar aparece algo que la spec no resuelve, se frena: primero se actualiza la spec y después se sigue.

Los tests llevan el ID del caso de la spec en el nombre (`it("C5: ...")`), así se puede ver qué casos están cubiertos.

## Resumen

| # | Tarea | Hito | Depende de | Agente | Estado |
|---|---|---|---|---|---|
| T01 | Esqueleto: Vite, TS, Tailwind, Router, Query, Vitest, MSW y lint | H0 | — | núcleo | ✅ |
| T02 | Contenedor: nginx, Dockerfile y tests de nivel 3 | H0 | — (el test final, T01) | contenedor | ✅ |
| T03 | Cliente de la API, tipos, errores y backend simulado | H1 | T01 | núcleo | ✅ |
| T04 | Estado del sistema: consulta periódica, banda y avisos | H1 | T03 | núcleo | ✅ |
| T05 | Usuario activo: lista, selector y `localStorage` | H1 | T03 | núcleo | ✅ |
| T06 | Componentes compartidos y rutas | H1 | T03 | núcleo | ✅ |
| T07 | Catálogo | H2 | T04–T06 | pantallas A | ✅ |
| T08 | Ficha y reseñas | H2 | T04–T06 | pantallas A | ✅ |
| T09 | Formulario de reseña | H2 | T08 | pantallas A | ✅ |
| T10 | Recomendaciones y similares | H2 | T07, T08 | pantallas A | ✅ |
| T11 | Reseñas del usuario | H2 | T04–T06 | pantallas B | ✅ |
| T12 | Auditoría | H2 | T04–T06 | pantallas B | ✅ |
| T13 | Integración con el sistema real (nivel 4) | H3 | T02, T07–T12 | integración | ✅ |
| T14 | Revisión contra la spec y correcciones | H3 | T13 | revisión | ✅ |

T02 no depende del código de la aplicación (la config de nginx se prueba con cualquier `dist`), así que avanza en paralelo con el núcleo. T07–T10 y T11–T12 tocan carpetas distintas (`pages/home`, `pages/movie` y `pages/user`, `pages/audit`) y avanzan en paralelo.

---

## H0 — Esqueleto

### T01 — Esqueleto
- **Qué:** proyecto Vite + React + TS en `frontend/` con las dependencias del plan §1; Tailwind 4 con `@tailwindcss/vite`; `vite.config.ts` con la config de Vitest (jsdom, `src/test/setup.ts`) y el proxy de desarrollo de `/api`; scripts `dev`, `build`, `preview`, `test`, `test:watch`, `test:container`, `test:system`, `typecheck` y `lint`; `index.html` con `lang="es"`.
- **Cierra con:** `npm run build`, `npm test` (un test trivial), `npm run typecheck` y `npm run lint` pasan.

### T02 — Contenedor
- **Qué:** `nginx/default.conf.template`, `nginx/security-headers.conf`, `Dockerfile`, `.dockerignore` (plan §5 y §6); `tests/container/run.sh` y `tests/container/stub_backend.py` (plan §7). Se borran `frontend/index.html` y `frontend/default.conf.template` del provisorio cuando T01 tenga su propio `index.html`.
- **Cierra con:** `npm run test:container` pasa los casos N2, N3, N4, N5, N6, N7 y N9, y chequea los encabezados de Q5, el log JSON de Q6 y que `/health` no se loguea.

## H1 — Núcleo

### T03 — Cliente de la API
- **Qué:** `api/types.ts`, `api/client.ts`, `api/endpoints.ts`, `api/queries.ts`, `lib/errorMessages.ts`; `src/test/fixtures.ts`, `src/test/mockBackend.ts` y `src/test/render.tsx` (plan §3.1, §3.2, §7).
- **Cierra con:** tests de nivel 1 de `apiFetch` (`ApiError` con `code`, `field`, `state` y `retryAfterS`; red caída y cuerpo que no es JSON → `dependency_unavailable`) y de `errorMessages`.

### T04 — Estado del sistema
- **Qué:** `state/status.tsx` (estado más alto de la sesión, intervalos), `components/StatusBanner`, `state/toasts.tsx` y el aviso de desbloqueo (spec §5).
- **Cierra con:** E1, E2, E3, E4, E5, E6 y E8 (nivel 2), y el cálculo del intervalo y del estado más alto (nivel 1).

### T05 — Usuario activo
- **Qué:** `state/activeUser.tsx` y `components/UserSelector` (spec §6, plan §3.5).
- **Cierra con:** U1–U5 y la búsqueda sin acentos (nivel 1).

### T06 — Componentes compartidos y rutas
- **Qué:** `router.tsx`, `Layout`, `Header` (con "Mis reseñas" si hay usuario), `Poster`, `MovieCard`, `MovieGrid`, `MovieRow`, `Pagination`, `Stars`, `ReviewItem`, `ReviewList`, `ErrorState`, `EmptyState`, `Skeleton`, `NotFoundPage`; `lib/format.ts` y `lib/text.ts`. Páginas vacías para las rutas de la §4.
- **Cierra con:** tests de nivel 1 de `format` (incluido D8 y la fecha local de las reseñas) y de `codePointLength`; C8 (poster genérico); una ruta desconocida muestra "Página no encontrada"; no hay ningún enlace a `/audit` (A1).

## H2 — Pantallas

### T07 — Catálogo
- **Qué:** `pages/home/Catalog` y `lib/catalogParams.ts` (spec §7).
- **Cierra con:** C1–C7 y C9.

### T08 — Ficha y reseñas
- **Qué:** `pages/movie/MoviePage`, `MovieInfo`, `ReviewsSection` (con "Actualizar") (spec §8).
- **Cierra con:** D1–D7.

### T09 — Formulario de reseña
- **Qué:** `pages/movie/ReviewForm` (spec §9).
- **Cierra con:** R1–R9 y E7.

### T10 — Recomendaciones y similares
- **Qué:** `pages/home/RecommendedSection` y `pages/movie/SimilarSection` (spec §10).
- **Cierra con:** M1–M8.

### T11 — Reseñas del usuario
- **Qué:** `pages/user/UserPage` (spec §6.1).
- **Cierra con:** la lista con los títulos de las películas, la paginación, y "Usuario no encontrado" para `400` y `404`.

### T12 — Auditoría
- **Qué:** `pages/audit/*`, `lib/auditParams.ts` y `lib/auditLabels.ts` (spec §11).
- **Cierra con:** A2–A9.

## H3 — Integración

### T13 — Integración con el sistema real
- **Qué:** `vitest.system.config.ts` y `tests/system/*.test.ts` (plan §7, nivel 4). Reconstruir el frontend del compose (`docker compose up -d --build frontend`) y correr los niveles 3 y 4.
- **Cierra con:** N1, N8, la forma de cada respuesta real y la reseña de punta a punta.

### T14 — Revisión
- **Qué:** revisar el código contra la spec (casos sin test, textos, accesibilidad, peso del JS de Q3) y corregir.
- **Cierra con:** todos los niveles en verde y la trazabilidad de la spec cubierta.
