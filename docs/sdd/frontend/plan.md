# `frontend` — Plan técnico

Cómo se implementa [spec.md](spec.md), con el cambio 01 (idiomas y rediseño) incorporado el 2026-12-06; su historial está en [cambios/01-idiomas-y-rediseno/](cambios/01-idiomas-y-rediseno/plan.md). Las decisiones de producto están en la spec (§16); acá van las técnicas. Si algo de este plan contradice la spec, vale la spec y se corrige el plan.

## 1. Stack

| Pieza | Versión (fijada en `package-lock.json`) | Para qué |
|---|---|---|
| Node | 24 (`node:24-alpine`, solo en la etapa de build) | Compilar. La imagen final no tiene Node. |
| Vite | 8 | Build y servidor de desarrollo. |
| React | 19 | UI. |
| TypeScript | la que trae la plantilla de Vite (7) | Tipos (F2). |
| React Router | 8, en modo librería (`createBrowserRouter` + `RouterProvider`), sin el modo *framework* ni renderizado en el servidor | Rutas (§4). |
| TanStack Query | 5 | Pedidos, caché, reintentos y consulta periódica (F3). |
| Tailwind CSS | 4, con el plugin `@tailwindcss/vite` | Estilos (F4). Sin librería de componentes. |
| `@fontsource-variable/archivo` | 5 (dependencia normal) | La fuente Archivo con los ejes de peso y de ancho (`wdth.css`), servida desde el mismo origen: sin CDN, así vale la CSP y el contenedor no necesita internet (spec §20.3, F30). Licencia OFL. |
| Vitest + Testing Library + `user-event` + `jest-dom` + jsdom | 5 / las vigentes | Tests de niveles 1, 2 y 4. |
| MSW | 3 | Backend simulado en los tests de nivel 2. |
| oxlint | el de la plantilla de Vite | Lint (`npm run lint`). La plantilla de `create-vite` 9 trae oxlint en vez de ESLint (`.oxlintrc.json`, con los plugins `react`, `typescript` y `oxc`). |
| nginx | `nginx:1.27-alpine` (la misma del Dockerfile provisorio) | Servir la aplicación y hacer de proxy. |

**No se agregan otras dependencias** sin anotarlas acá con el motivo (la rúbrica penaliza las superfluas). En particular: nada para fechas (alcanza `Intl`), nada para formularios, nada para *toasts* ni para el combobox (son componentes propios chicos), y nada de i18n (`react-i18next`, `react-intl`): los mensajes son módulos propios tipados (§3.8) y los formatos salen de `Intl` (F23).

Las APIs de React Router 8, Vitest 5 y MSW 3 se verifican en los tipos instalados (`node_modules/<paquete>/dist/*.d.ts`) antes de usarlas, porque pueden diferir de versiones anteriores.

## 2. Estructura

```text
frontend/
  Dockerfile                    # build con Node → nginx (§6)
  .dockerignore
  nginx/
    default.conf.template       # /health, proxy /api, assets, fallback, logs (§5)
    security-headers.conf       # encabezados de Q5, incluidos en cada location
  index.html
  package.json  package-lock.json
  tsconfig.json  tsconfig.app.json  tsconfig.node.json
  vite.config.ts                # incluye la config de Vitest (niveles 1 y 2)
  vitest.system.config.ts       # nivel 4: contra el compose levantado
  .oxlintrc.json                # lint de la plantilla (oxlint)
  src/
    main.tsx                    # providers y router
    AppProviders.tsx            # QueryClient, config, avisos, estado y usuario (los comparte test/render.tsx)
    router.tsx                  # rutas de la §4 (`routes`, que también usan los tests)
    config.ts                   # intervalos y tamaños (F13) + ConfigProvider; se pueden pisar en los tests
    index.css                   # tokens de Tailwind (@theme), fuente y base (§3.10)
    i18n/                       # todo lo que sabe de idiomas (§3.8, §3.9)
      lang.ts                   # Lang, LOCALES y la cookie del idioma (puro, nivel 1)
      LangProvider.tsx          # idioma actual desde la cookie; <html lang>; useLang(), useSetLang()
      messages.ts               # defineMessages, useMessages, resolveMessages
      format.ts                 # useFormat(): formatos de lib/format.ts con el locale actual
      vocabulary.ts             # etiquetas de vocabulario cerrado (auditoría, type, source, rating_source),
                                # textos por estado y textos de error (spec §5, §10, §11, §12, §18.5)
    api/
      types.ts                  # vistas de 01 §4 y respuestas de 05 §1; Genre, WithContentLanguage<T>
      client.ts                 # apiFetch y ApiError; el idioma como cookie; lee Content-Language
      endpoints.ts              # una función por ruta del backend; getGenres normaliza las dos formas
      queryKeys.ts              # claves de TanStack Query, con el idioma (sin hooks, para no tener imports circulares)
      queryClient.ts            # createQueryClient(config) y `ApiError` como error por defecto
      queries.ts                # hooks de TanStack Query; useGenres y useGenreLabel
    lib/                        # funciones puras (nivel 1)
      format.ts                 # fechas, duración, rating, números; cada función recibe el locale
      text.ts                   # codePointLength, normalizar para buscar, iniciales
      pageParam.ts              # leer ?page= (catálogo, /audit, /users/:userId)
      catalogParams.ts          # leer y normalizar ?q=&genre=&page=
      auditParams.ts            # leer y normalizar los filtros de /audit
      auditLabels.ts            # orden del resumen de /audit y formato de before/after (spec §11)
    state/
      status.tsx                # StatusProvider, useSystemStatus, useFeatures, avisos de desbloqueo
      statusLogic.ts            # funciones puras: estado más alto, intervalo (nivel 1)
      activeUser.tsx            # contexto del usuario activo + localStorage
      toasts.tsx                # avisos breves (aria-live)
    components/                 # compartidos: Layout, Header, headerContext, StatusBanner, UserSelector,
                                # Poster, MovieCard, MovieGrid, Pagination, Stars,
                                # ReviewItem, ReviewList, ErrorState (+ InlineError), EmptyState,
                                # Skeleton, Button (+ buttonClasses), RefreshButton, Badge,
                                # Section, RecommenderRow (recomendaciones y similares),
                                # RouteError, icons, focusSection, useDocumentTitle
                                # Nuevos del cambio 01: Billboard, Row, GenreRail, LanguageSwitch,
                                # HeaderSearch, ContentLanguageNotice
                                # Cada uno tiene al lado su <Nombre>.messages.ts con sus textos (§3.8)
    pages/
      home/                     # HomePage, Featured (destacada), Welcome, Recommendations, Catalog,
                                # RecommendedSection, useCatalogParams, messages.ts
      movie/                    # MoviePage, MovieInfo, ReviewsSection, ReviewForm, SimilarSection (+ *.messages.ts)
      user/                     # UserPage, UserReviewEntry (+ UserPage.messages.ts)
      audit/                    # AuditPage, AuditSummary, AuditExplorer, AuditRecordRow (+ AuditPage.messages.ts)
      NotFoundPage.tsx          # (+ NotFoundPage.messages.ts)
    test/
      setup.ts                  # jest-dom, MSW, limpiar localStorage y la cookie del idioma
      fixtureData.ts            # muestra real de la API (generada, recortada)
      fixtures.ts               # usuarios de prueba, IDs conocidos y constructores (datos sucios)
      mockBackend.ts            # handlers de MSW con estado mutable (estado del sistema, reseñas, pedidos vistos)
      render.tsx                # renderWithProviders(ruta, opciones); `lang` por defecto "es"
  tests/
    container/run.sh            # nivel 3
    container/stub_backend.py   # backend de prueba: devuelve lo que recibe
    system/*.test.ts            # nivel 4 (incluye lang.test.ts: B8)
```

Los tests de los niveles 1 y 2 van junto al código (`*.test.ts(x)`). Ya no existen `i18n/links.tsx` (los enlaces usan `react-router` directo: la URL no lleva el idioma), `MovieRow` (lo reemplaza `Row`), `ReviewMovieTitle`, `lib/errorMessages.ts` ni `lib/statusText.ts` (sus textos pasaron a `i18n/vocabulary.ts`).

## 3. Decisiones técnicas

### 3.1 Cliente de la API (`api/client.ts`)

- `apiFetch<T>(path, init?)` pide a `${API_BASE}${path}`. `API_BASE` es `""` en el navegador (mismo origen, rutas `/api/...`); los tests de nivel 4 lo cambian a `http://localhost:8080` con `setApiBase()`.
- Si `!response.ok`, lanza `ApiError { status, code, message, field, state, retryAfterS }`, leyendo el cuerpo de 03 §4.1 y el encabezado `Retry-After`.
- Un error de red se convierte en `ApiError` con `status: 0` y `code: "dependency_unavailable"`; un cuerpo que no es JSON, también en `dependency_unavailable`, pero conservando el status HTTP (spec §12). Un error JSON sin el formato de 03 §4.1 toma el `code` del status.
- `ApiError` está registrado como el error por defecto de TanStack Query (`Register.defaultError`), así `error.code` queda tipado en todos los hooks.
- `isRetryable(err)`: `code === "dependency_unavailable"`.
- **Idioma (spec §19.1):** `RequestOptions` tiene `lang?: Lang`. **`apiFetch` no escribe la cookie**: el navegador manda la que escribió el selector, porque el pedido es al mismo origen. Fuera del navegador (los tests corren en Node, donde `fetch` no manda las cookies del documento), con `lang === "es"` manda `Cookie: lang=es`; el navegador descarta ese encabezado, que es de los prohibidos. Ninguna query lleva `lang`: ni la que arma `endpoints.ts` ni la que agrega el cliente. Las funciones de `endpoints.ts` reenvían las `options` sin mirarlas.
- **`Content-Language` (spec §19.3):** `getMovie`, `getMovieReviews` y `getUserReviews` devuelven `WithContentLanguage<T>` = `T & { contentLanguage: string | null }`, con el valor del encabezado o `null`. El resto devuelve lo mismo que antes.
- **Géneros (spec §19.4):** `getGenres` normaliza las dos formas a `Genre[] = { value: string; label: string }[]`. Con strings, `label = value`; descarta los elementos inválidos.

### 3.2 TanStack Query

- **Claves de caché con idioma (spec §19.2):** las consultas cuyo contenido puede cambiar con el idioma llevan `lang` como último elemento de la clave: `genres(lang)`, `movies(params, lang)`, `movie(id, lang)`, `movieReviews(id, page, size, lang)`, `userReviews(...)`, `recommendations(userId, limit, lang)` y `similar(id, limit, lang)`. Los prefijos (`["movieReviews", id]`, `["userReviews", id]`) siguen invalidando las dos versiones después del `202` (F7). Las consultas **sin idioma** son el estado, los usuarios y la auditoría, porque su contenido no cambia: sus `queryFn` piden con el idioma vigente al hacerse el pedido (`useGetLang()` lee la cookie en ese momento). Así, cambiar de idioma no reinicia el estado de la sesión (L9) ni vuelve a pedir los 2.000 usuarios. Las consultas traducibles usan `placeholderData: keepPreviousData` (con el cuidado de no mostrar la película anterior: la ficha se remonta con `key={movieId}`), así que al cambiar de idioma se ve lo anterior atenuado.
- `QueryClient` por defecto: `retry: (n, err) => isRetryable(err) && n < 2`, `retryDelay: n => config.readRetryBaseMs · 2^n`, `staleTime: 30 s`, `refetchOnWindowFocus: false` (salvo el estado).
- **Estado** (`state/status.tsx`): `useQuery(["status"])` con `refetchInterval: q => q.state.data?.state === "indexed" && !q.state.error ? config.statusSlowMs : config.statusFastMs` (3.000 y 30.000), `refetchIntervalInBackground: false` y `refetchOnWindowFocus: true`. `useSystemStatus()` no expone la respuesta cruda: el `queryFn` combina cada respuesta con el dato anterior de la consulta, así el dato de `["status"]` es siempre el **estado más alto visto en la sesión** (orden `initializing` < `curation_started` < `curation_finished` < `indexed`) con sus `features`, y devuelve ese (spec §5, F19). También devuelve `known` (si ya llegó alguna respuesta) y `connectionError` (si la última consulta falló). `useFeatures()` devuelve `{vote, recommendations}`, o los dos en `false` mientras `known` es `false`. El intervalo se calcula con el estado de la sesión, no con la última respuesta.
- **Recuperación (E6):** cuando `/api/status` vuelve a responder después de fallar, se vuelven a pedir las consultas activas que quedaron en error por `dependency_unavailable` (las que fallaron con el backend caído), así ninguna pantalla se queda en "Reintentar".
- **Avisos de desbloqueo:** un efecto compara los `features` anteriores con los actuales y muestra el aviso breve solo si había un valor anterior conocido en `false` y pasó a `true` (así el warm start no muestra nada, E4).
- **Recomendaciones y similares:** `enabled: features.recommendations && (userId != null)`; `retry: (n, err) => err.code === "dependency_unavailable"` (sin límite) y `retryDelay: (n, err) => (err.retryAfterS ?? config.defaultRetryAfterS) * config.retryAfterUnitMs` (spec §10). Un `503 not_ready` invalida `["status"]` y se reintenta igual que `dependency_unavailable` (spec §10).
- **Reseña** (`useMutation`): al `202`, `invalidateQueries({ queryKey: ["movieReviews", movieId], refetchType: "none" })` y lo mismo para `["userReviews", userId]` (F7: quedan desactualizadas sin volver a pedirse en ese momento). La sección de reseñas tiene un botón "Actualizar" que llama a `refetch()`. Ante `503 not_ready`, invalida `["status"]` y decide el mensaje según E7.
- **Catálogo y listados paginados:** `placeholderData: keepPreviousData`, para ver la página anterior atenuada mientras carga la siguiente.
- **Usuarios:** `staleTime: Infinity`.
- **Resumen de `/audit`:** `refetchInterval` de `config.auditRefreshMs` (5.000) mientras el estado de la sesión no sea `indexed` (F12), más un botón "Actualizar".
- **Géneros:** `staleTime: Infinity`, una vez por idioma. `useGenres()` devuelve `Genre[]` y `useGenreLabel()` devuelve `(value) => label`; con un valor desconocido o sin la lista, devuelve el valor. La consulta del catálogo tiene `enabled: genres.isSuccess`, porque el género de la URL se valida contra los `value` de esa lista (spec §7).

### 3.3 Configuración inyectable (`config.ts`)

Los intervalos (3 s, 30 s, 5 s), la espera de la búsqueda (300 ms), la unidad de `Retry-After` (1.000 ms), la base del reintento de las lecturas, la duración de los avisos breves y los tamaños de página (F13) están en un objeto `config`. Los tests de nivel 2 lo pisan con valores de milisegundos mediante un `ConfigProvider`, en vez de usar *fake timers* (que se llevan mal con TanStack Query y `user-event`).

### 3.4 Estado en la URL

- El catálogo usa `useSearchParams`. `parseCatalogParams(searchParams, genres)` normaliza con `searchParams.get()` (si un parámetro se repite, vale el primero): `page` entero ≥ 1 o 1; `genre` solo si es uno de los valores de la lista (`value`, no la etiqueta); `q` sin espacios al inicio ni al final. La query al backend se arma con `URLSearchParams` a partir de esos valores, nunca copiando la de la URL, y nunca lleva `lang`. Las URL no llevan el idioma: no hay función que se lo agregue a los enlaces.
- Al escribir en la búsqueda del encabezado (`HeaderSearch`), el valor local se aplica a la URL a los 300 ms con `replace: true` (para no llenar el historial): en el inicio cambia `q`, conserva `genre` y vuelve a la página 1; en otra pantalla va a `/?q=…`. El encabezado no se remonta, así que el foco sigue en el campo (V7). Un `genre` inválido de la URL se conserva al escribir (J8). Cambiar de página o de género agrega una entrada al historial (C4).
- `/audit` hace lo mismo con sus filtros (`parseAuditParams`): solo valores de las listas cerradas, y `document_id` pasado a minúsculas y solo si cumple `^[0-9a-f]{24}$`.

### 3.5 Usuario activo

Contexto con `userId` y `setUserId`. Se guarda en `localStorage` con la clave `dcic-flix26.user_id` y se usa enseguida. Cuando llega la lista de usuarios, si el guardado no está, se borra (U4); un `404` de un pedido con ese usuario también lo borra. El contexto expone además `isKnownUser(id)`, para decidir si el nombre de una reseña enlaza a `/users/:id` (spec §8). El combobox sigue el patrón ARIA *combobox* + *listbox* (flechas, Enter, Escape) y busca con `normalize("NFD")` sin diacríticos y en minúsculas, sobre `user_name` y `user_id`; muestra como máximo 50 resultados.

### 3.6 Formato

- `lib/format.ts` recibe el locale en cada función (`formatReleased(iso, locale)`, `formatReviewDate`, `formatDateTime`, `formatRating`, `formatCount`), con `LOCALES = { en: "en-US", es: "es-AR" }` (F24). `i18n/format.ts` expone `useFormat()`, con las funciones ya atadas al idioma actual.
- `released`: `Intl.DateTimeFormat(locale, { dateStyle: "long", timeZone: "UTC" })`. Fecha de las reseñas: `{ dateStyle: "medium" }` en la hora local. Fecha y hora de la auditoría: `{ dateStyle: "short", timeStyle: "medium" }`, en la hora local, con las mismas opciones en los dos idiomas (spec Q4, F15, §18.4).
- Duración (`formatRuntime(minutes, lang)`): `90` → "1 h 30 min" / "1h 30m"; `45` → "45 min" / "45m".
- Rating de IMDb con un decimal; votos con el separador de miles del locale.
- `codePointLength(s) = [...s].length`. El comentario se valida con `s.trim()` (spec §9).

### 3.7 Estilos

Tailwind 4 con los tokens de la spec §20.3 (ver §3.10). Posters en `aspect-[2/3]` con `object-cover`, `loading="lazy"` y `referrerPolicy="no-referrer"`; ante `onError` o `poster: null`, un recuadro con el título. Grilla: `grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 2xl:grid-cols-8` (Q1, F34).

### 3.8 Mensajes: un componente, dos idiomas (spec §18.3, F23)

```ts
// pages/movie/MovieInfo.messages.ts
export const movieInfoMessages = defineMessages({
  readMore: { en: "Read full synopsis", es: "Leer sinopsis completa" },
  pageOf: {
    en: (page: number, total: number) => `Page ${page} of ${total}`,
    es: (page: number, total: number) => `Página ${page} de ${total}`,
  },
});

// En el componente
const t = useMessages(movieInfoMessages);
t.readMore;          // string en el idioma actual
t.pageOf(2, 798);    // función con la firma de `en`
```

- **`defineMessages`** es la identidad en tiempo de ejecución. En los tipos obliga a que cada clave tenga `en` y `es`, y a que `es` tenga el mismo tipo que `en` (texto o la misma firma de función). Si falta un idioma o la firma no coincide, `tsc -b` falla (L13).
- **`useMessages(m)`** devuelve un objeto con el valor de cada clave en el idioma de `useLang()`. **`resolveMessages(m, lang)`** hace lo mismo fuera de React: lo usan los tests y las funciones puras que reciben `lang`.
- **Dónde van:** `<Componente>.messages.ts` al lado de cada componente compartido, y `messages.ts` (o `<Pantalla>.messages.ts`) en la carpeta de cada pantalla. Borrar el componente borra sus textos.
- **Plurales:** dentro de la función de cada idioma, con una condición simple o con `Intl.PluralRules(locale)`.
- **Vocabulario cerrado** (`i18n/vocabulary.ts`): las etiquetas de `category`, `action`, `collection`, `source`, `type` y `rating_source`, los textos por `state` (banda, avisos y motivos de espera) y los textos de error por `code` y `field`. Las funciones reciben `lang` o tienen su versión hook (`useVocabulary()`). Un código desconocido devuelve el código.
- **Chequeo de textos sueltos:** ver §7.

### 3.9 Idioma: la cookie (spec §18.1, §18.2, F21, F22)

- **`i18n/lang.ts`** (puro): `type Lang = "en" | "es"`, `LOCALES`, `LANG_COOKIE = "lang"` y `LANG_CHANGE_EVENT`.
  - `parseLangCookie(cookieString)` devuelve `"es"` solo si el primer valor de la cookie `lang` es `es`; si no, `"en"` (L15).
  - `readLangCookie()` hace lo mismo con `document.cookie`, y devuelve `"en"` si no hay `document`.
  - `writeLangCookie(lang)`: en español escribe `lang=es; Path=/; Max-Age=31536000; SameSite=Strict`; en inglés la borra (`Max-Age=0`); en los dos casos avisa con un evento propio en `window`, porque el evento `storage` no existe para cookies.
- **`LangProvider`** calcula el idioma con `useSyncExternalStore`: la lectura es `readLangCookie()` y la suscripción escucha el evento propio, `focus` y `visibilitychange`, que cubren a las otras pestañas (L16). Actualiza `document.documentElement.lang`. No depende del router. Expone `useLang()`, `useSetLang()` (que llama a `writeLangCookie`, sin navegar) y `useGetLang()` (lee la cookie al momento del pedido, para el estado, los usuarios y la auditoría).
- **`LanguageSwitch`** son dos botones con `aria-pressed` que llaman a `useSetLang()`. No navegan, así que el estado de los componentes se conserva (L4).
- **`ContentLanguageNotice`** muestra el aviso de la spec §19.3 a partir del `contentLanguage` de la respuesta; no muestra nada en inglés, ni mientras se ve el idioma anterior (J7).

### 3.10 Sistema de diseño (spec §20)

- **Tokens** en `index.css` (`@theme`), con los nombres de la spec: `--color-sala`, `--color-butaca`, `--color-butaca-2`, `--color-linea` (borde sutil), `--color-pantalla`, `--color-humo`, `--color-marquesina`, `--color-proyector`, `--color-alerta` y `--color-bien`, más variantes `-suave` para los fondos de avisos. Tailwind genera las utilidades (`bg-sala`, `text-humo`, `ring-marquesina`, etc.). Radios (`--radius-poster`), márgenes (`--spacing-gutter`) y la escala de tamaños también están en el tema.
- **Fuente:** se importa `@fontsource-variable/archivo/wdth.css` en `main.tsx`, con `--font-sans: "Archivo Variable", system-ui, sans-serif`. La **voz de cartelera** es una utilidad `.cartelera` con `font-stretch` estrecho, peso 800, interlineado `.95` y `letter-spacing` apenas negativo; los títulos de sección usan ancho 75 % y peso 700.
- **Precarga de la fuente:** un plugin chico en `vite.config.ts` (`preloadMainFont`) que, en `transformIndexHtml` del build, busca en el bundle el asset `archivo-latin-wdth-normal` y agrega `<link rel="preload" as="font" type="font/woff2" crossorigin>`. Solo se precarga el archivo principal; los de otros alfabetos se bajan si una página los usa (`unicode-range`).
- **Base:** foco global `:focus-visible` con anillo de 2 px `marquesina`; `@media (prefers-reduced-motion: reduce)` apaga transiciones y animaciones y vuelve el desplazamiento instantáneo; `tabular-nums` en las cifras.
- **`Billboard`:** recibe `poster`, `title` y `children`. Atrás tiene un `div aria-hidden` con `background-image: url(poster)` en un `style` en línea (la CSP lo permite), ampliado, muy desenfocado y con un degradado hacia `sala` que garantiza el contraste (Q8). El resplandor aparece con una transición de opacidad cuando el poster nítido dispara `onLoad`: es el único movimiento orquestado. Sin poster o si falla, el fondo es `butaca` liso. Reserva su alto mínimo (Q9).
- **`Row`:** un `<ul>` con desplazamiento horizontal, `scroll-snap` y `overscroll-x-contain`. Las flechas son `<button>` con nombre accesible y desplazan `clientWidth * 0.9`; se ocultan en cada borde (se calcula con el evento `scroll` y un `ResizeObserver`). En pantallas táctiles se desliza.
- **`GenreRail`:** lista horizontal de `Link` con `aria-current` en el activo, "Todos" primero y forma de píldora.
- **`HeaderSearch`:** ver §3.4.
- **Encabezado transparente (`headerContext.tsx`):** `Layout` provee un contexto. La destacada y la ficha llaman a `useHeaderOverlay(enabled)` mientras están montadas; el encabezado es transparente, con un degradado, mientras haya alguna activa y `scrollY < 8`, y `sala` sólido si no. El mismo contexto guarda la búsqueda pendiente del encabezado (`useTakePendingSearch`), para que el filtro de género pida la búsqueda y el género juntos (C3).
- **"Calificar":** desde la destacada navega a la ficha con `state: { focusReview: true }`, y `ReviewForm`, al montar con ese estado, lleva el foco al grupo de estrellas. En la ficha, el botón hace lo mismo sin navegar.

## 4. Rutas

`createBrowserRouter` con un `Layout` (encabezado con búsqueda, selector de idioma y de usuario; banda de estado y `<Outlet/>`) y estas rutas hijas: `/` (HomePage), `/movies/:movieId`, `/users/:userId`, `/audit` y `*` (NotFound). Cada página pone su título con `document.title` (en React 19, también se puede renderizar `<title>` directamente). `/audit` además renderiza `<meta name="robots" content="noindex">`. Las rutas son las mismas en los dos idiomas. `LangProvider` ya no depende del router: `AppProviders` no lo recibe.

## 5. nginx (`nginx/default.conf.template`)

La imagen oficial reemplaza `${BACKEND_URL}` al arrancar: solo las variables de entorno definidas, así que las de nginx (`$uri`, `$status`) quedan intactas.

```nginx
log_format json escape=json '{"ts":"$time_iso8601","level":"$log_level","service":"frontend",'
  '"msg":"request","method":"$request_method","path":"$log_path","status":$status,"duration_s":$request_time}';
map $status $log_level { ~^5 error; ~^4 warn; default info; }
map $request_uri $log_path { ~^(?<log_path_only>[^?]*) $log_path_only; }   # la ruta pedida, sin la query

server {
  listen 8000;
  root /usr/share/nginx/html;
  server_tokens off;
  resolver 127.0.0.11 valid=10s;          # DNS de Docker, en cada pedido
  resolver_timeout 5s;
  access_log /dev/stdout json;
  gzip on; gzip_vary on; gzip_types text/css application/javascript application/json image/svg+xml;

  location = /health {
    access_log off;
    include /etc/nginx/snippets/security-headers.conf;
    default_type application/json;
    return 200 '{"status": "ok"}';
  }
  location /api/ {
    include /etc/nginx/snippets/security-headers.conf;
    set $backend ${BACKEND_URL};
    proxy_pass $backend;                  # sin URI: la ruta y la query pasan tal cual (03 §4)
    proxy_http_version 1.1;
    proxy_connect_timeout 5s;
    proxy_read_timeout 30s;
    error_page 502 504 = @backend_unavailable;
  }
  location @backend_unavailable {
    include /etc/nginx/snippets/security-headers.conf;
    add_header Retry-After 5 always;
    types { }                             # sin tipos por extensión: /api/x.js también es JSON
    default_type application/json;
    return 503 '{"error":{"code":"dependency_unavailable","message":"backend temporarily unavailable","details":null}}';
  }
  location /assets/ {
    include /etc/nginx/snippets/security-headers.conf;
    add_header Cache-Control "public, max-age=31536000, immutable";
    try_files $uri =404;
  }
  location / {
    include /etc/nginx/snippets/security-headers.conf;
    add_header Cache-Control "no-cache";
    try_files $uri /index.html;
  }
}
```

- **`add_header` no se hereda** si la `location` define el suyo: por eso los encabezados de seguridad van en un *snippet* incluido en cada `location` (también en `/health` y en `@backend_unavailable`), no en `server`. El *snippet* usa `always`, así que también van en los `4xx` y `5xx`.
- `proxy_intercept_errors` queda apagado (es el valor por defecto): los `4xx` y `5xx` del backend pasan sin cambios (N5). Solo el `502` y el `504` que genera nginx (backend que no resuelve o no conecta) se convierten en el `503` en JSON.
- `$time_iso8601` sale con `+00:00` (el contenedor está en UTC), que también es ISO-8601. El log usa `duration_s` en vez de `duration_ms`, porque nginx no puede multiplicar (spec Q6).
- `path` sale de `$request_uri` sin la query y no de `$uri`, porque `try_files` cambia `$uri` a `/index.html` en el fallback: con `$uri`, `/movies/{id}` se loguearía como `/index.html`.
- `return` elige el `Content-Type` por la extensión de la ruta antes que por `default_type`: sin `types { }`, el `503` de `/api/x.js` saldría como `application/javascript`.
- `resolver_timeout 5s`: si el DNS no responde, el `503` llega a los 5 s y no a los 30 s del valor por defecto.
- La cookie `lang` y el encabezado `Content-Language` pasan sin configuración: `proxy_pass` reenvía los encabezados del pedido y de la respuesta (N10).
- CSP (Q5): `default-src 'self'; img-src 'self' https: data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'`.

## 6. Docker

```dockerfile
FROM node:24-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build                      # tsc -b && vite build → dist/

FROM nginx:1.27-alpine
ENV BACKEND_URL=http://backend:8000 \
    NGINX_ENTRYPOINT_QUIET_LOGS=1
COPY nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY nginx/security-headers.conf /etc/nginx/snippets/security-headers.conf
RUN rm -rf /usr/share/nginx/html/*        # index.html y 50x.html de la imagen
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 8000
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8000/health || exit 1
```

- `NGINX_ENTRYPOINT_QUIET_LOGS=1` apaga las líneas de texto del *entrypoint*, para que `stdout` quede en JSON (spec Q6).
- `ENV BACKEND_URL` es un valor de respaldo: si faltara, la plantilla quedaría con `${BACKEND_URL}` literal y nginx no arrancaría. El compose lo define igual (spec §2).
- Se usa `127.0.0.1` y no `localhost` en el healthcheck, porque `localhost` puede resolver a `::1` y nginx escucha solo en IPv4 (nota del provisorio).
- `.dockerignore`: `node_modules`, `dist`, `coverage`.
- Se borra el contenido de `/usr/share/nginx/html` de la imagen antes de copiar `dist/`, para no servir el `50x.html` de nginx.
- El Dockerfile funciona también con el *builder* clásico de Docker (sin BuildKit), que es el que hay en algunas máquinas.
- Los tests no corren en el build (si fallaran, `docker compose up --build` no levantaría).
- Se borran `frontend/index.html` y `frontend/default.conf.template` del provisorio: los reemplazan los nuevos.
- El compose no cambia.

## 7. Tests

| Nivel | Comando | Notas |
|---|---|---|
| 1 y 2 | `npm test` | Vitest con jsdom y la zona horaria `America/Argentina/Buenos_Aires`. `test/render.tsx` acepta `lang` (por defecto `"es"`) y escribe la cookie antes de montar; `setup.ts` la borra después de cada test. Así, los casos de la base siguen en español sin tocar sus rutas, y los tests en inglés pasan `lang: "en"`. `mockBackend.ts` registra cada pedido (método, ruta, query, la cookie `lang` y el `lang` de la query, que tiene que quedar vacío; `requestsSeen()` para B1, B2 y B7), puede responder `Content-Language` en la ficha y en las reseñas (B4, B5) y `GET /api/genres` con strings o con pares (B9, B10); las fixtures con pares llevan etiquetas en español para L11. MSW 3 con `onUnhandledFrame: "error"` (MSW 3 renombró `onUnhandledRequest`); además, `setup.ts` hace fallar el test si hubo un pedido sin handler, para que un pedido que no está en el contrato no pase desapercibido. `mockBackend.ts` guarda el estado del sistema y las reseñas, y tiene funciones como `setSystemState("curation_finished")` y `failNext("/api/...", 503)`. |
| 3 | `npm run test:container` | `tests/container/run.sh`: arma la imagen, crea una red, levanta el frontend con `BACKEND_URL=http://stub:8000` antes de que exista el stub (N2, N9), después levanta `stub_backend.py` (con `python:3.13-slim`, que devuelve en JSON el método, la ruta, la query y el cuerpo que recibió; responde `202` a los `POST .../reviews`, y para `/api/__503` responde `503` con `Retry-After: 5`, para `/api/__404` un `404` y para `/api/__502` un `502` propio, que nginx no tiene que convertir), chequea N3 a N7 y Q5 con `curl`, detiene el stub (N2, N9 con el backend caído) y al final revisa el log de Q6 y el `HEALTHCHECK`. Imprime `PASS` o `FAIL` por caso y sale con error si alguno falla. Al terminar, borra todo lo que creó (prefijo `dcicflix-fe-test-`). `FRONTEND_IMAGE=<tag>` usa una imagen ya armada; `FRONTEND_TEST_PORT` fija el puerto (por defecto, uno libre en `127.0.0.1`). Necesita `docker` y `curl`; `python3` es opcional. N10: el backend de prueba devuelve la cookie que recibió y responde `Content-Language: es` cuando llega `lang=es`. |
| 4 | `npm run test:system` | `vitest.system.config.ts` (entorno `node`, `BASE_URL` por defecto `http://localhost:8080`). Necesita el compose levantado. Valida la forma de cada respuesta real con las mismas funciones de `endpoints.ts`. Chequea N1 y N8 con `docker compose exec -T frontend` (`getent hosts mongo` y `nc -z -w 2 mongo 27017` tienen que fallar). Hace una reseña de punta a punta: `POST` de `usr_2000` a una película fija, y espera hasta 60 s a que aparezca en el listado. Se saltea si `features.vote` es `false`. `lang.test.ts` hace B8: la cookie `lang=es` en cada ruta de 05 §1 da `200` y la misma forma; para `/api/genres`, cualquiera de las dos formas. |

**Tests de nivel 1 propios del idioma:** `lang.ts` (lectura y escritura de la cookie); `messages.ts` (resolución, más un test que recorre todos los módulos de mensajes y verifica que ningún valor esté vacío y que las funciones devuelvan texto con argumentos de ejemplo); `format.ts` por locale; `client.ts` (el idioma solo como `Cookie` en Node, nunca en la query; `Content-Language`); `getGenres` con las dos formas.

**Chequeos estáticos** (`src/i18n/noLiterals.test.ts`), como tests de nivel 1 que leen los archivos de `src/` con `import.meta.glob(..., { query: "?raw" })`. La API de TypeScript 7 no se puede cargar desde Node, así que usan expresiones regulares sobre el código sin comentarios:
- **Sin textos sueltos (L14):** en los `.tsx` que no son tests ni módulos de mensajes, falla si hay texto JSX con letras (`>Texto<`), o si `aria-label`, `placeholder`, `title` o `alt` llevan un string literal con letras. Las excepciones van en una lista con su motivo.
- **Sin `lang` en las URL (L6):** falla si algo fuera de los tests arma URLs con `lang=`.

**Revisión visual (manual, F11):** un script de Node en el scratchpad (no en el repo) lanza Chrome sin interfaz con el protocolo DevTools (Node 24 trae `WebSocket` global, no hace falta Puppeteer), fija el tamaño con `Emulation.setDeviceMetricsOverride`, navega a `http://localhost:8080/...` y captura la página completa. Para la destacada guarda en `localStorage` el usuario activo (`dcic-flix26.user_id`) y recarga. Combinaciones: 360, 768, 1280 y 1920 px, en inglés y en español, de inicio (destacada, bienvenida, búsqueda), ficha (con y sin poster), `/users/:id` y `/audit`. Cada captura se revisa contra la lista de la spec §14.

Además: `npm run lint` (oxlint de la plantilla, con `--deny-warnings`) y `npm run typecheck` (`tsc -b`).

Para desarrollar: `npm run dev` con el proxy de Vite de `/api` a `http://localhost:8080` (el frontend del compose, que a su vez reenvía al backend).

## 8. Riesgos

| Riesgo | Mitigación |
|---|---|
| Diferencias de API en React Router 8, Vitest 5 o MSW 3 respecto de lo conocido | Verificarlas en los tipos instalados antes de usarlas (§1). |
| Muchos posters del dataset ya no existen | Poster genérico ante `onError` (C8). |
| `add_header` que no se hereda en nginx | *Snippet* incluido en cada `location` (§5); el nivel 3 chequea los encabezados. |
| Tests de polling inestables | Intervalos inyectables (§3.3) en vez de *fake timers*. |
| El desenfoque grande del `Billboard` (imagen de 1000 px con `blur-3xl`) es costoso en móviles | La imagen de fondo se dibuja a menor tamaño y se aplica `will-change` solo durante la transición. |
| La cookie `lang` es una sola para todas las pestañas | `LangProvider` la relee al volver a primer plano (L16); `Content-Language` deja ver si una respuesta llegó en otro idioma. |
| El nivel 4 escribe en la base del equipo | Una sola reseña de `usr_2000` sobre una película fija: correrlo de nuevo la reemplaza (upsert por usuario y película). |

## 9. Trazabilidad

| Spec | Plan |
|---|---|
| §2, §3 (contenedor) | §5, §6, §7 nivel 3 |
| §5 (estado) | §3.2, §3.3 |
| §6 (usuario) | §3.5 |
| §7 (catálogo) | §3.4 |
| §9 (reseña) | §3.2, §3.6 |
| §10 (recomendaciones) | §3.2 |
| §11 (`/audit`) | §3.2, §3.4 |
| §12 (errores) | §3.1 |
| §13 (no funcionales) | §3.6, §3.7, §5 |
| §14 (tests) | §7 |
| §18 (idioma de la interfaz) | §3.8, §3.9, §3.6 |
| §19 (idioma de los datos) | §3.1, §3.2, §3.9 |
| §20 (diseño visual) | §3.7, §3.10 |
