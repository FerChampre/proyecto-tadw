# Cambio 01 — Tareas

Partición de [plan.md](plan.md) en tareas verificables. Sigue la numeración de las tareas de la base ([../../tasks.md](../../tasks.md)), a partir de T15. El método es el mismo:
1. leer la spec y el plan;
2. escribir primero los tests de "Cierra con";
3. implementar;
4. correr `npm test`, `npm run typecheck` y `npm run lint`;
5. marcar ✅.

Si aparece algo que la spec no resuelve, primero se actualiza la spec.

El modelo y el esfuerzo de cada agente se eligen según lo que pide la tarea, para no gastar de más:
- Opus, para el diseño, donde el criterio visual importa, y para las revisiones.
- Sonnet, para implementar con el plan ya escrito.

## Resumen

| # | Tarea | Depende de | Agente (modelo, esfuerzo) | Estado |
|---|---|---|---|---|
| T15 | Núcleo de idioma: URL, mensajes, formatos, cliente, claves de caché, géneros | — | núcleo (Sonnet, alto) | ✅ |
| T16 | Sistema de diseño y armazón: tokens, fuente, primitivos, encabezado, `Billboard`, `Row`, `GenreRail` | T15 | diseño (Opus, alto) | ✅ |
| T17 | Inicio: destacada, bienvenida, filas, géneros, catálogo, búsqueda | T16 | pantallas A (Sonnet, alto) | ✅ |
| T18 | Ficha: cabecera, detalles, reseñas, formulario, similares, aviso de idioma | T16 | pantallas B (Sonnet, alto) | ✅ |
| T19 | Reseñas del usuario y `/audit` | T16 | pantallas C (Sonnet, medio) | ✅ |
| T20 | Chequeos transversales e integración (niveles 3 y 4) | T17–T19 | integración (Sonnet, medio) | ✅ |
| T21 | Revisión visual con capturas y ajustes | T20 | revisión visual (Opus, alto) | ✅ |
| T22 | Revisión contra la spec y correcciones | T21 | revisión (Opus, medio) | parcial: chequeo rápido (tests, trazabilidad, código muerto, niveles 3 y 4); la revisión profunda con Opus se cortó por límite de uso |
| T23 | Incorporar el cambio a `spec.md` y `plan.md` de la base | T22 | documentación (Sonnet, medio) | ✅ |
| T24 | El idioma de los pedidos pasa de `?lang=es` a la cookie `lang` (F25) | T20 | directo, sin agente | ✅ |
| T25 | La cookie pasa a ser la única fuente del idioma; la URL deja de llevarlo (F21, F22) | T24 | implementación (Sonnet, medio) | ✅ |

T17, T18 y T19 tocan carpetas distintas (`pages/home`, `pages/movie`, `pages/user` y `pages/audit`) y avanzan en paralelo.

---

### T15 — Núcleo de idioma
- **Qué:**
  - `src/i18n/`: `lang.ts`, `LangProvider.tsx`, `messages.ts`, `links.tsx`, `format.ts` y `vocabulary.ts` (plan §3, §4).
  - `AppProviders` recibe el `router`; `main.tsx` y `test/render.tsx` también se ajustan, y `render.tsx` usa `lang` con `"es"` por defecto.
  - En la API: `RequestOptions.lang`, `Content-Language`, `getGenres` con las dos formas, claves con idioma y hooks con `useLang()`.
  - El estado y los usuarios usan claves sin idioma y piden con el idioma vigente.
  - `lib/format.ts` pasa a recibir el locale.
  - `errorMessages`, `statusText` y `auditLabels` pasan a tener los dos idiomas.
  - `mockBackend` registra los pedidos y suma opciones para `Content-Language` y para la forma de los géneros.
  - **Lo que no hace:** no cambia el aspecto de ningún componente ni pasa a mensajes los textos de los componentes (eso es T16–T19). Sí ajusta lo mínimo para que todo compile y los tests de la base sigan pasando: por ejemplo, las URL con `lang=es` en las aserciones y los formatos que ahora reciben locale.
- **Cierra con:**
  - tests de nivel 1 de `parseLang` y `withLang` (L5, L7, L15), formatos por locale (L10), `defineMessages` (un test de tipos con `@ts-expect-error` para L13), cliente (B1, B2, B7: `lang=es` una vez y nunca `lang=en`), `Content-Language` y `getGenres` (B9, B10);
  - un test de nivel 2 de L9: cambiar de idioma no reinicia el estado ni el usuario;
  - los 263 tests de la base en verde.

### T16 — Sistema de diseño y armazón
- **Qué:**
  - Tokens, fuente con precarga y base de `index.css` (plan §5).
  - Primitivos rehechos con mensajes: `Button`/`buttonClasses`, `Badge` (variante IA en `proyector`), `Skeleton`, `Stars`, `Poster`, `Section`, `EmptyState`, `ErrorState`, `InlineError`, `RefreshButton`, `Pagination`, `MovieCard` (sin géneros, F33) y `MovieGrid` (F34).
  - Nuevos: `Billboard`, `Row`, `GenreRail`, `LanguageSwitch` y `HeaderSearch`.
  - El armazón: `Header` (transparente sobre el `Billboard`, `useHeaderOverlay`), `UserSelector` (botón con iniciales), `StatusBanner`, avisos, `Layout`, pie, `NotFoundPage` y `RouteError`. Todos sus textos pasan a mensajes.
  - **Lo que no hace:** no reestructura las pantallas (T17–T19). Solo cambia lo necesario para que usen `Row` en vez de `MovieRow` y sigan compilando.
- **Cierra con:**
  - L1, L2 y L8, más el `<html lang>`;
  - V6 (flechas de `Row`) y V7 (búsqueda del encabezado desde otra pantalla, con el foco en el campo);
  - V9, en lo que se pueda verificar en jsdom: las clases de movimiento reducido;
  - la parte de L6 que toca al encabezado y al pie;
  - todos los tests de la base en verde.

### T17 — Inicio
- **Qué:**
  - `HomePage`: destacada con `Billboard` y la ficha de la primera recomendada; bienvenida con mosaico; `RecommendedSection` como `Row` que empieza en la segunda película.
  - `GenreRail` con las etiquetas de `useGenreLabel()`.
  - `Catalog` con su título según los filtros, la grilla nueva y sin el campo de búsqueda propio, que pasa al encabezado.
  - `useCatalogParams` con `withLang` y la validación de géneros contra los `value`.
  - Mensajes de `pages/home`.
- **Cierra con:**
  - C1–C9 y M1–M8, actualizados a la estructura nueva;
  - V1–V5;
  - L5, L11 y la parte de L6 que toca al inicio;
  - un test en inglés.

### T18 — Ficha
- **Qué:**
  - `MoviePage` con `Billboard` y "Calificar" (`state.focusReview`).
  - `MovieInfo`, con los principales datos en la cabecera y "Detalles" al final.
  - Géneros con su etiqueta y enlace.
  - `ReviewsSection` y `ReviewItem`, con el aviso de idioma del contenido (F27).
  - `ReviewForm` con los textos del glosario.
  - `SimilarSection` como `Row`.
  - Mensajes de `pages/movie`.
- **Cierra con:**
  - D1–D8, R1–R9, E7 y la parte de M de similares;
  - L4, B3, B4, B5 y V8;
  - la parte de L6 que toca a la ficha;
  - un test en inglés.

### T19 — Reseñas del usuario y auditoría
- **Qué:**
  - `UserPage`: cabecera con las iniciales y lista con la miniatura del poster.
  - `/audit`: resumen y explorador con los tokens nuevos; los filtros navegan con `withLang`, y las etiquetas salen de `vocabulary.ts`.
  - Mensajes de `pages/user` y `pages/audit`.
- **Cierra con:**
  - los casos de T11 de la base y A1–A9;
  - L12 y la parte de L6 que toca a estas pantallas;
  - un test en inglés de cada pantalla.

### T20 — Chequeos transversales e integración
- **Qué:**
  - Los dos chequeos estáticos del plan §6: textos sueltos y enlaces.
  - Un test de nivel 2 de B1 que recorre todas las pantallas en español y en inglés y revisa todos los pedidos registrados.
  - L14: cada pantalla se monta en inglés y no aparece ninguno de los textos en español de sus mensajes.
  - B8 en el nivel 4.
  - Reconstruir el frontend del compose y correr los niveles 1 a 4.
- **Cierra con:** todos los niveles en verde, el JS inicial en 250 KB o menos con gzip (Q3) y la fuente en 100 KB o menos.

### T21 — Revisión visual
- **Qué:** capturas con el script del plan §7 y revisión contra la spec §5 y §8. Se corrige lo que haga falta y se vuelve a capturar.
- **Cierra con:** V10 y V11, las capturas finales en el scratchpad, y todos los niveles en verde después de los ajustes.

### T22 — Revisión contra la spec
- **Qué:** revisar el código contra la spec y el plan del cambio:
  - casos sin test;
  - textos del glosario;
  - accesibilidad (foco, nombres, `lang`);
  - el comportamiento de la base que podría haberse roto;
  - código muerto, como `MovieRow`, los tokens viejos y los helpers sin uso.

  Se corrige lo que se encuentre.
- **Cierra con:** todos los niveles en verde y la trazabilidad de L, B y V cubierta.

### T23 — Documentación
- **Qué:** incorporar el cambio a `docs/sdd/frontend/spec.md` según la tabla de la spec del cambio §6. Agregar las secciones de idioma y diseño, y las decisiones F20–F34. Actualizar `docs/sdd/frontend/plan.md` con la estructura y las decisiones técnicas nuevas. Marcar esta spec como implementada.
- **Cierra con:** `spec.md` y `plan.md` de la base describen el sistema tal como quedó.

### T24 — Idioma en una cookie
- **Qué:** `apiFetch` deja de agregar `lang=es` a la query y fija la cookie `lang=es` antes de cada pedido (o la borra en inglés); fuera del navegador manda el mismo valor en el encabezado `Cookie`. El backend simulado lee el idioma de la cookie. El backend de prueba del nivel 3 devuelve la cookie y responde `Content-Language`. Spec §4.1, §9.1, B1, B2, B7, B8 y F25, y plan §4.4 y §6, actualizados.
- **Cierra con:** B1, B2 y B7 sobre la cookie (y sin `lang` en la query), N10 en el nivel 3, B8 en el nivel 4 con la cookie, y todos los niveles en verde.

### T25 — La cookie es la única fuente del idioma
- **Qué:** plan §4.1–§4.4 (versión del 2026-12-06):
  - `lang.ts` con la cookie;
  - `LangProvider` sin router;
  - se borran `i18n/links.tsx` y `withLang`;
  - `LanguageSwitch` con botones;
  - `apiFetch` sin escribir la cookie;
  - `render.tsx` escribe la cookie y `setup.ts` la borra;
  - las aserciones de URL dejan de esperar `lang=es`.
- **Cierra con:** L1–L8, L15 y L16 según la spec nueva, B1, B2 y B7, todos los niveles en verde, y el frontend del compose reconstruido.

