# Cambio 01 — Plan técnico

Cómo se implementa [spec.md](spec.md). Las decisiones de producto están en la spec (§12); acá van las técnicas. Todo lo que este plan no menciona sigue como en el [plan de la base](../../plan.md). Si algo contradice la spec, vale la spec y se corrige el plan.

## 1. Dependencias

| Paquete | Para qué |
|---|---|
| `@fontsource-variable/archivo` (dependencia normal) | La fuente Archivo con los ejes de peso y ancho (`wdth.css`), servida desde el mismo origen (spec §5.3). Licencia OFL. |

**No se agrega nada más.** En particular, nada de i18n (`react-i18next`, `react-intl`): los mensajes son módulos propios tipados (§3) y los formatos salen de `Intl`.

## 2. Estructura nueva o modificada

```text
src/
  i18n/                         # NUEVO: todo lo que sabe de idiomas
    lang.ts                     # Lang, LOCALES y la cookie del idioma (puro, nivel 1)
    LangProvider.tsx            # idioma actual derivado del router; <html lang>; useLang()
    messages.ts                 # defineMessages, useMessages, resolveMessages
    links.tsx                   # Link, NavLink, useNavigate con el idioma aplicado
    format.ts                   # useFormat(): formatos de lib/format.ts con el locale actual
    vocabulary.ts               # etiquetas de vocabulario cerrado (auditoría, type, source, state)
  api/
    client.ts                   # RequestOptions.lang; cookie lang=es; lee Content-Language
    endpoints.ts                # reenvía options; getGenres normaliza las dos formas
    types.ts                    # Genre, WithContentLanguage<T>
    queryKeys.ts                # lang como último elemento de las claves traducibles
    queries.ts                  # cada hook usa useLang() para la clave y el pedido
  lib/
    format.ts                   # cada función recibe el locale
    errorMessages.ts            # → textos en los dos idiomas (o se mueve a i18n/vocabulary.ts)
    statusText.ts               # → ídem
    auditLabels.ts              # → ídem
  components/
    *.messages.ts               # textos de cada componente, al lado del componente
    Billboard.tsx  Row.tsx  GenreRail.tsx  LanguageSwitch.tsx  HeaderSearch.tsx   # NUEVOS
  pages/<pantalla>/messages.ts  # textos de cada pantalla
  index.css                     # tokens nuevos (§5)
```

## 3. Mensajes: un componente, dos idiomas (spec §3.3)

```ts
// pages/movie/messages.ts
export const movieMessages = defineMessages({
  readMore: { en: "Read full synopsis", es: "Leer sinopsis completa" },
  reviewsTitle: { en: "Community reviews", es: "Reseñas de la comunidad" },
  pageOf: {
    en: (page: number, total: number) => `Page ${page} of ${total}`,
    es: (page: number, total: number) => `Página ${page} de ${total}`,
  },
});

// En el componente
const t = useMessages(movieMessages);
t.readMore;          // string en el idioma actual
t.pageOf(2, 798);    // función con la firma de `en`
```

- **`defineMessages`** es la identidad en tiempo de ejecución. En los tipos obliga a que cada clave tenga `en` y `es`, y a que `es` tenga el mismo tipo que `en` (texto o la misma firma de función). Si falta un idioma o la firma no coincide, `tsc -b` falla (L13).
- **`useMessages(m)`** devuelve un objeto con el valor de cada clave en el idioma de `useLang()`. **`resolveMessages(m, lang)`** hace lo mismo fuera de React: lo usan los tests y las funciones puras que reciben `lang`.
- **Plurales:** dentro de la función de cada idioma, con `new Intl.PluralRules(locale)` o con una condición simple si alcanza.
- **Vocabulario cerrado** (`i18n/vocabulary.ts`): las etiquetas de `category`, `action`, `type`, `source`, `rating_source` y `state`, los motivos por estado (hoy en `lib/statusText.ts`) y los textos de error (hoy en `lib/errorMessages.ts`). Las funciones que hoy devuelven texto en español pasan a recibir `lang`, o tienen su versión hook (`useErrorMessage()`). Un código desconocido devuelve el código.
- **Los textos en español se conservan como están hoy**, para no romper los tests de la base. Solo cambian los que la spec cambia: el glosario (§3.6) y las pantallas nuevas.

## 4. Idioma: de la URL a los pedidos

### 4.1 `i18n/lang.ts` (puro)

Cambió el 2026-12-06: el idioma pasó de la URL (`?lang=es`) a la cookie `lang` (spec §3.1, F21).

- `type Lang = "en" | "es"` y `LOCALES = { en: "en-US", es: "es-AR" }`.
- `LANG_COOKIE = "lang"`.
- `parseLangCookie(cookieString)` devuelve `"es"` solo si el primer valor de la cookie `lang` es `es`; si no, `"en"`.
- `readLangCookie()` hace lo mismo con `document.cookie`, y devuelve `"en"` si no hay `document`.
- `writeLangCookie(lang)`:
  - en español, escribe `lang=es; Path=/; Max-Age=31536000; SameSite=Strict`;
  - en inglés, la borra (`Max-Age=0`);
  - en los dos casos, avisa con un evento propio en `window`.

### 4.2 `LangProvider`

- Calcula el idioma con `useSyncExternalStore`:
  - la lectura es `readLangCookie()`;
  - la suscripción escucha el evento propio de `writeLangCookie`, `focus` y `visibilitychange`, que cubren L16.
- Ya no depende del router: `AppProviders` deja de recibirlo.
- Expone:
  - `useLang()`;
  - `useSetLang()`, que llama a `writeLangCookie`;
  - `useGetLang()` (lee la cookie en el momento del pedido, para el estado, los usuarios y la auditoría).
- Actualiza `document.documentElement.lang`.

### 4.3 Enlaces y navegación (spec §3.1, L6)

- Las URL no llevan el idioma. Se borra `i18n/links.tsx` y los componentes vuelven a importar `Link`, `NavLink` y `useNavigate` de `react-router`.
- Se borra `withLang`, y en su lugar se usan las rutas tal cual.
- `LanguageSwitch` son dos botones con `aria-pressed` que llaman a `useSetLang()`, sin navegar.

### 4.4 Cliente de la API (spec §4.1, §4.3)

- `RequestOptions` suma `lang?: Lang`. **`apiFetch` no escribe la cookie**: el navegador manda la que escribió el selector. Fuera del navegador (los tests corren en Node, donde `fetch` no manda las cookies del documento), con `lang === "es"` manda `Cookie: lang=es`. El navegador descarta ese encabezado, que es de los prohibidos.
  - Ninguna query lleva `lang`: ni la que arma `endpoints.ts` ni la que agrega el cliente.
- Las funciones de `endpoints.ts` reenvían las `options` sin mirarlas.
- `apiFetch` también lee `Content-Language`:
  - `getMovie`, `getMovieReviews` y `getUserReviews` devuelven `T & { contentLanguage: string | null }`, con el valor del encabezado o `null`;
  - el resto devuelve lo mismo que hoy.
- `getGenres` normaliza las dos formas (spec §4.4) a `Genre[] = { value: string; label: string }[]`. Con strings, `label = value`; descarta los elementos inválidos.

### 4.5 Claves de caché (spec §4.2)

- **Con idioma, como último elemento:** las consultas cuyo contenido puede cambiar con el idioma.
  - `genres(lang)` y `movies(params, lang)`;
  - `movie(id, lang)`;
  - `movieReviews(id, page, size, lang)` y `userReviews(...)`;
  - `recommendations(userId, limit, lang)` y `similar(id, limit, lang)`.

  Los prefijos actuales (`["movieReviews", id]`, `["userReviews", id]`) siguen invalidando las dos versiones después del `202` (F7).
- **Sin idioma:** estado, usuarios y auditoría, porque su contenido no cambia con el idioma.
  - El pedido lleva el idioma vigente al hacerse: el `queryFn` lee la cookie en el momento del pedido con `useGetLang()` (antes, una `ref` que se actualiza con `useLang()`).
  - Así, cambiar de idioma no reinicia el estado de la sesión (L9) ni vuelve a pedir los 2.000 usuarios.
- **Las consultas traducibles usan `placeholderData: keepPreviousData`**, así que al cambiar de idioma se ve lo anterior atenuado (spec §4.2). La ficha ya se remonta por `key={movieId}` al cambiar de película, así que no muestra la película anterior.
- **Géneros:** `useGenres()` devuelve `Genre[]` y `useGenreLabel()` devuelve `(value) => label`; con un valor desconocido o sin la lista, devuelve el valor. El catálogo valida el `genre` de la URL contra los `value`.

### 4.6 Formatos

- `lib/format.ts` recibe el locale en cada función: `formatReleased(iso, locale)`, `formatReviewDate`, `formatDateTime`, `formatRating`, `formatCount`.
- La duración (`1h 30m` / `1 h 30 min`) es un mensaje con parámetros.
- `i18n/format.ts` expone `useFormat()`, con las funciones ya atadas al idioma actual.

## 5. Sistema de diseño (spec §5)

**Tokens** en `index.css` (`@theme`), con los nombres de la spec:
- `--color-sala`, `--color-butaca`, `--color-butaca-2` (`#2D2520`), `--color-linea` (borde sutil), `--color-pantalla`, `--color-humo`, `--color-marquesina`, `--color-proyector`, `--color-alerta`, `--color-bien`;
- las variantes `-suave` que hagan falta para los fondos de avisos, derivadas de las anteriores;
- **se borran los tokens viejos** (`canvas`, `surface`, `accent`, etc.) y se reemplazan todos sus usos.

**Fuente:**
- Se importa `@fontsource-variable/archivo/wdth.css` en `main.tsx`, con `--font-sans: "Archivo Variable", system-ui, sans-serif`.
- **Voz de cartelera:** una utilidad `.cartelera` con `font-stretch: 68%`, `font-weight: 800`, `line-height: .95` y `letter-spacing: -0.01em`. Los títulos de sección usan `font-stretch: 75%` y `font-weight: 700`.
- **Precarga** del woff2 latino normal: un plugin chico en `vite.config.ts` que, en `transformIndexHtml` del build, busca en el bundle el asset `archivo-latin-wdth-normal` y agrega `<link rel="preload" as="font" type="font/woff2" crossorigin>`. Si se complica, se omite y se anota en la §8.

**Base:**
- foco global `:focus-visible` con un anillo de 2 px `marquesina` y separación de 2 px;
- `@media (prefers-reduced-motion: reduce)` apaga transiciones y animaciones, y vuelve el `scroll-behavior` instantáneo;
- `font-variant-numeric: tabular-nums` en cifras, con la utilidad `tabular-nums` de Tailwind.

**Componentes nuevos:**
- **`Billboard`:**
  - Recibe `poster`, `title` y `children`.
  - Atrás: un `div aria-hidden` con `background-image: url(poster)` en un `style` en línea (la CSP lo permite), ampliado (`scale-110`), muy desenfocado (`blur-3xl`) y con opacidad, más un degradado hacia `sala` abajo y a la izquierda que garantiza el contraste (Q8).
  - El resplandor aparece con una transición de opacidad cuando el poster nítido dispara `onLoad`: es el único movimiento orquestado.
  - Sin poster o si falla, el fondo es `butaca` liso.
  - Reserva su alto mínimo (Q9).
- **`Row`:**
  - Recibe un título y los ítems, y renderiza un `<ul>` con desplazamiento horizontal, `scroll-snap` y `overscroll-x-contain`.
  - Las flechas son `<button>` con nombre accesible y desplazan `clientWidth * 0.9`. Se ocultan en cada borde: se calcula con el evento `scroll` y un `ResizeObserver`.
  - En pantallas táctiles no hay flechas, se desliza.
  - Reemplaza a `MovieRow`.
- **`GenreRail`:** una lista horizontal de `Link` con `aria-current` en el activo, la primera opción "Todos" y forma de píldora.
- **`LanguageSwitch`:**
  - Son dos botones con `aria-pressed` que escriben la cookie (§4.3); no navegan, así que el estado de los componentes se conserva (L4).
- **`HeaderSearch`:**
  - El campo de búsqueda del encabezado, con nombre accesible "Search movies" o "Buscar películas".
  - En el inicio, se sincroniza con `q` de la URL.
  - Al escribir, espera `searchDebounceMs` y navega:
    - en el inicio, cambia `q`, conserva `genre` y vuelve a la página 1, como hoy;
    - en otra pantalla, va a `/?q=…`.
  - Como el encabezado no se remonta, el foco sigue en el campo (V7).
  - En móvil, la lupa abre el campo a todo el ancho.

**Encabezado transparente:**
- `Layout` expone un contexto `useHeaderOverlay(enabled)` que la destacada y la ficha activan mientras están montadas.
- El encabezado es transparente, con un degradado hacia arriba, mientras está activo y `scrollY < 8`; si no, es `sala` sólido.
- El contenido de las pantallas con `Billboard` arranca debajo del encabezado; las demás dejan un espacio arriba.

**"Calificar":**
- Desde la destacada navega a la ficha con `state: { focusReview: true }`. La ficha, al montar con ese estado, lleva el foco al grupo de estrellas del formulario y lo desplaza a la vista.
- En la ficha, el botón hace lo mismo sin navegar.

**Grilla:** `grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 2xl:grid-cols-8` (F34).

## 6. Tests

- **`test/render.tsx`:** acepta `lang?: Lang` (por defecto `"es"`) y escribe la cookie antes de montar; `test/setup.ts` la borra después de cada test. Así, los tests de la base siguen en español sin tocar sus rutas. Los tests en inglés pasan `lang: "en"`.
- **`test/mockBackend.ts`:**
  - registra cada pedido (método, ruta, query, la cookie `lang` en `langs` y el `lang` de la query en `queryLangs`, que tiene que quedar vacío) y ofrece `requestsSeen()` para B1, B2 y B7;
  - permite responder `Content-Language` en la ficha y en las reseñas (B4, B5);
  - permite responder `GET /api/genres` con strings o con pares (B9, B10).
  - Las fixtures de géneros con pares llevan etiquetas en español para L11 (`Sci-Fi` → "Ciencia ficción").
- **Nivel 1:** `lang.ts` (lectura y escritura de la cookie); `messages.ts` (resolución, más un test que recorre todos los módulos de mensajes y verifica que ningún valor esté vacío y que las funciones devuelvan texto con argumentos de ejemplo); `format.ts` por locale; `client.ts` (el idioma solo como `Cookie` en Node, nunca en la query; `Content-Language`); `getGenres` con las dos formas.
- **Chequeos estáticos (T20)**, como tests de nivel 1 que leen los archivos de `src/`:
  - **Sin textos sueltos:** en los `.tsx` que no son tests ni módulos de mensajes, falla si hay texto JSX con letras (`>Texto<`), o si `aria-label`, `placeholder`, `title` o `alt` llevan un string literal con letras. Excepciones explícitas en una lista con su motivo (por ejemplo, el nombre de la marca "DCIC-Flix26"). Se puede hacer con la API de TypeScript si está disponible en la versión instalada; si no, con expresiones regulares sobre el código.
  - **Sin enlaces que pierdan el idioma:** ningún archivo fuera de `src/i18n/` importa `Link`, `NavLink` ni `useNavigate` de `react-router`.
- **Nivel 3:** N10. El backend de prueba devuelve la cookie que recibió y responde `Content-Language: es` cuando llega `lang=es`.
- **Nivel 4:** B8 en `tests/system/lang.test.ts`. La cookie `lang=es` en cada ruta de 05 §1 da `200` y la misma forma; para `/api/genres`, cualquiera de las dos formas.

## 7. Revisión visual (T21)

- **Herramienta:** Chrome sin interfaz manejado por el protocolo DevTools, desde un script de Node en el scratchpad, no en el repo. Node 24 trae `WebSocket` global, así que no hace falta Puppeteer.
- **Qué hace el script:**
  - lanza `google-chrome-stable --headless=new --remote-debugging-port=…`;
  - por cada combinación, fija el tamaño (`Emulation.setDeviceMetricsOverride`) y navega a `http://localhost:8080/...`;
  - para la destacada, guarda en `localStorage` el usuario activo (`dcic-flix26.user_id`) y recarga;
  - espera a que no haya pedidos pendientes y captura con `Page.captureScreenshot` (página completa).
- **Combinaciones:** 360, 768, 1280 y 1920 px × `en`/`es` × inicio (destacada, bienvenida, búsqueda), ficha (con y sin poster), `/users/:id` y `/audit`.
- **Revisión:** cada captura contra la lista de la spec §8 y los principios de la §5.2. Se corrige y se vuelve a capturar.

## 8. Riesgos técnicos

| Riesgo | Mitigación |
|---|---|
| `router.subscribe` y `router.state` son API del router de datos; React Router 8 podría haberlas cambiado. | Verificar en `node_modules/react-router/dist/*.d.ts` antes de usarlas. Alternativa: mover `Status` y `ActiveUser` adentro de un elemento raíz de las rutas. |
| La API de TypeScript 7 puede no estar disponible para el chequeo de textos. | Usar expresiones regulares (§6). |
| El desenfoque grande (`blur-3xl` sobre una imagen de 1000 px) es costoso en móviles. | La imagen de fondo se dibuja a menor tamaño (`background-size` y escala), y se aplica `will-change` solo durante la transición. |
| Los agentes de las pantallas trabajan en paralelo. | Cada uno toca solo su carpeta y sus tests. Los componentes compartidos son de T16; si hace falta un cambio ahí, se hace mínimo y se avisa en el informe. |
