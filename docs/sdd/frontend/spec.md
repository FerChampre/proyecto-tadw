# `frontend` — Especificación

**Estado:** implementada, con el [cambio 01](cambios/01-idiomas-y-rediseno/) (interfaz en dos idiomas y rediseño visual) incorporado el 2026-12-06 y el [cambio 02](cambios/02-traduccion-parcial/) (aviso de traducción parcial) el 2026-12-08. Esas carpetas quedan como historial. El idioma de la interfaz está en la §18, el de los datos en la §19 y el diseño visual en la §20. Las decisiones están en la §16; lo que se resolvió al implementar, en la §16.1.

Esta spec dice **qué** hace el servicio y cómo se verifica, no cómo se programa (eso va en `plan.md`). No repite los contratos: los referencia. El stack ya está elegido (F1): SPA con **Vite + React + React Router**, servida por **nginx**.

| Fuente | Qué toma esta spec de ahí |
|---|---|
| [ENUNCIADO](../../ENUNCIADO_PROYECTO_FINAL_TADW_2026.md) §3, §4, §5, §7, §8 | Aislamiento de red, manejo visual del cold start, ruta oculta `/audit`, funcionalidades del frontend y funciones LLM deseables. |
| [REQUERIMIENTOS_FUNCIONALES.md](../../REQUERIMIENTOS_FUNCIONALES.md) | RF-FE-01 a RF-FE-08, RF-CIC-05, lo que expone el backend (RF-BE-01 a RF-BE-06) y RF-LLM-01 (traducción de sinopsis y reseñas, del lado del frontend). |
| [05-apis.md](../../contratos/05-apis.md) §1 y §1.1 | La API pública del backend, la única que consume el frontend, y la cookie `lang` con `Content-Language` (§19). |
| [03-convenciones.md](../../contratos/03-convenciones.md) | JSON (§3), HTTP, proxy y `/health` (§4), errores (§4.1), configuración (§5), logs (§7), redes (§8). |
| [02-maquina-de-estados.md](../../contratos/02-maquina-de-estados.md) §2, §7 | Estados del sistema y qué habilita cada uno. |
| [01-modelo-canonico.md](../../contratos/01-modelo-canonico.md) §3.1, §3.4.1, §4, §5 | Vistas `MovieSummary`, `MovieDetail`, `PublicReview`, `User` y `AuditRecord`; taxonomía de anomalías; lecturas tolerantes durante la curación. |
| Código del backend (`backend/internal/httpapi`) | Comportamiento real donde los contratos no lo fijan (§12.1). |

Los textos entre comillas de esta spec son los de la interfaz en español; los ingleses están en los módulos de mensajes (§18.3).

---

## 1. Propósito y alcance

El `frontend` es la interfaz web de DCIC-Flix26 y **el único servicio publicado en el host** (`http://localhost:8080`). Sirve la aplicación al navegador y reenvía `/api/*` al `backend`, que es **lo único con lo que se comunica** (RF-CIC-05). Permite explorar el catálogo, leer fichas y reseñas, elegir con qué usuario se interactúa, emitir votos con reseña, ver recomendaciones y, por una ruta oculta, inspeccionar la auditoría de la curación. La interfaz está en inglés o en español y pide los datos en ese idioma (§18, §19); tiene una identidad visual propia, de streaming oscuro (§20). Durante el cold start avisa qué está pasando y desbloquea cada función sola cuando el backend lo informa.

**No hace:**
- Hablar con otro servicio que no sea el `backend`, ni resolver o alcanzar `mongo` (enunciado §3).
- Decidir qué está habilitado: lo dice `GET /api/status` (`features`); el frontend no lo deduce por su cuenta.
- Lógica de negocio en el servidor: nginx solo sirve archivos estáticos, responde `/health` y hace de proxy.
- Autenticación real: el selector de usuario simula la identidad, como pide el enunciado §7.3.
- Traducir los textos: lo hacen el `backend` y el `llm-adapter`. El frontend pide el idioma y avisa en qué idioma llegó cada texto (§19). El chat cinéfilo (RF-LLM-02) está fuera de alcance (F10, §15).

---

## 2. Contenedor, redes y configuración

Un solo contenedor con **nginx**, que sirve la aplicación ya compilada (los archivos que genera `vite build`). La compilación se hace en una etapa de build de la imagen; la imagen final no tiene Node.

| Ruta en nginx | Comportamiento |
|---|---|
| `GET /health` | `200 {"status": "ok"}` con `Content-Type: application/json`. Lo responde nginx sin consultar al backend (03 §4). |
| `/api/*` | Proxy a `BACKEND_URL` **sin reescribir la ruta ni la query**: `/api/movies?q=x` llega al backend como `/api/movies?q=x` (03 §4). Pasan el método, el cuerpo y los encabezados del pedido, incluida la cookie `lang`. La respuesta del backend llega al navegador sin cambios, incluidos el status, el cuerpo, `Retry-After` y `Content-Language`. |
| `/api/*` con el backend inalcanzable | `503` con el cuerpo de error de 03 §4.1, `code: "dependency_unavailable"`, y `Retry-After: 5`, en vez del `502` en HTML de nginx (F8). |
| `/assets/*` | Archivos con hash en el nombre: `Cache-Control: public, max-age=31536000, immutable`. |
| Cualquier otra ruta | El archivo si existe; si no, `index.html` (fallback de SPA), con `Cache-Control: no-cache`. Así funcionan los enlaces directos como `/movies/{id}` y `/audit`. |

**Redes:** solo `frontend_net` (03 §8). En tiempo de ejecución el contenedor no necesita internet: los posters los descarga el navegador directo desde su URL, no nginx.

**Configuración** (03 §5):

| Variable | Valor por defecto en el compose | Uso |
|---|---|---|
| `BACKEND_URL` | `http://backend:8000` | Destino del proxy de `/api/*`. Se lee al arrancar el contenedor, no al compilar: la misma imagen sirve con otro backend. |

El backend se resuelve por DNS en cada pedido y no al arrancar, así nginx levanta aunque el backend todavía no exista. Escucha en el puerto **8000**; el compose lo publica como `8080:8000`. La imagen tiene que poder ejecutar el healthcheck (`wget` alcanza). No hace falta ningún `.env`.

---

## 3. Arranque, proxy y salud

| # | Escenario | Entonces |
|---|---|---|
| N1 | `docker compose up --build` | El frontend escucha en el 8000 y la aplicación abre en `http://localhost:8080`. |
| N2 | El backend todavía no arrancó o está caído | nginx arranca igual. `GET /health` responde `200`. `/api/*` responde `503 dependency_unavailable` en JSON con `Retry-After: 5` (F8). |
| N3 | `GET /api/movies?q=matrix&genre=Drama&page=2` | El backend recibe exactamente `/api/movies?q=matrix&genre=Drama&page=2`. |
| N4 | `POST /api/movies/{id}/reviews` con cuerpo JSON | El backend recibe el mismo cuerpo, y su `202 {"message_id"}` llega al navegador sin cambios. |
| N5 | El backend responde `503` con `Retry-After: 5` | El navegador recibe el `503`, el cuerpo y el `Retry-After` sin cambios. |
| N6 | `GET /movies/573a13a7f29313caabd1bee8` o `GET /audit` (enlace directo o recarga) | `200` con `index.html`, y la aplicación muestra la pantalla de esa ruta. |
| N7 | `GET /assets/<archivo con hash>` | `200` con caché `immutable` de un año. |
| N8 | Desde el contenedor `frontend`, resolver `mongo` o abrir una conexión TCP a `mongo:27017` | Las dos cosas fallan (RF-CIC-05). |
| N9 | `GET /health` con el backend caído | `200 {"status": "ok"}`: no depende del backend. |
| N10 | `GET /api/movies/{id}` con la cookie `lang=es` | El backend recibe la cookie, y su `Content-Language: es` llega al navegador (§19.1). |

---

## 4. Pantallas y navegación

| Ruta | Pantalla | Sección |
|---|---|---|
| `/` | Inicio: la destacada, "Recomendadas para vos", la fila de géneros y el catálogo con paginación. | §7, §10, §20 |
| `/movies/:movieId` | Ficha de la película, con sus reseñas, el formulario de voto y "Más como esta". | §8, §9, §10 |
| `/users/:userId` | Reseñas del usuario (F6). | §6.1 |
| `/audit` | Auditoría de la curación. **No hay ningún enlace a esta ruta** en la aplicación. | §11 |
| Cualquier otra | "Página no encontrada", con un enlace al inicio. | — |

**Las rutas son las mismas en los dos idiomas:** el idioma sale de la cookie `lang` (§18.1) y la URL no lo lleva. En todas las pantallas hay un encabezado con el nombre de la aplicación (enlace a `/`), "Inicio", "Mis reseñas" (con usuario elegido), la búsqueda (§7), el selector de idioma (§18.2) y el botón del usuario (§6); debajo, el aviso de estado del sistema cuando corresponde (§5). La interfaz está en inglés o en español según la cookie (en español, con voseo, como los documentos del proyecto). Los textos que vienen de la base (títulos, sinopsis, reseñas) se muestran como vienen; con la interfaz en español se piden traducidos y se avisa en qué idioma llegaron (§19).

---

## 5. Estado del sistema y desbloqueo automático

El frontend consulta `GET /api/status` **cada 3 segundos hasta que `state` es `indexed`, y después cada 30 segundos** (05 §1). Si la pestaña queda en segundo plano, la consulta se pausa y se hace apenas la pestaña vuelve a estar visible.

**Qué se habilita sale de `features`**, no de `state`: `features.vote` habilita el formulario de reseña y `features.recommendations` habilita las secciones de recomendaciones. `state` solo elige el texto del aviso. Mientras no llegó la primera respuesta, las dos funciones se consideran deshabilitadas, no se muestra ningún aviso, y el formulario y las recomendaciones dicen "Consultando el estado del sistema…".

**En una sesión, el estado nunca baja.** El frontend se queda con el estado más alto que vio (`initializing` < `curation_started` < `curation_finished` < `indexed`) y con sus `features`. Esto sigue la regla de 02 §3, y evita que el formulario o las recomendaciones se vuelvan a bloquear (y que reaparezca la banda) cuando el backend se reinicia: mientras relee el stream, el backend informa `initializing` por un momento (`backend/internal/state/state.go`).

| `state` | Aviso (banda debajo del encabezado) |
|---|---|
| `initializing` | "Estamos preparando el catálogo. Ya podés explorarlo; las reseñas y las recomendaciones se habilitan cuando termine la puesta a punto." |
| `curation_started` | "Curación de datos en curso. Podés explorar el catálogo y leer reseñas, pero algunos datos pueden verse incompletos o duplicados. Las reseñas nuevas y las recomendaciones se habilitan al terminar." |
| `curation_finished` | "Catálogo curado: ya podés publicar reseñas. Las recomendaciones se habilitan cuando el recomendador termine de entrenar." |
| `indexed` | Sin aviso. |

El aviso se anuncia a los lectores de pantalla (región *live* cortés). Cuando una función se desbloquea **mientras el usuario está en la página**, se muestra además un aviso breve ("Ya podés publicar reseñas", "Ya están las recomendaciones"). En un warm start, donde el estado ya es `indexed` en la primera consulta, no se muestra ninguno de los dos.

Si `GET /api/status` falla (red o `503`), se muestra "No hay conexión con el servidor; reintentando…" y se sigue consultando cada 3 segundos, conservando el estado más alto visto. Si una acción recibe `503 not_ready`, se vuelve a consultar el estado enseguida. Si la función estaba habilitada según el estado de la sesión, es el backend que se está reiniciando: se trata igual que `dependency_unavailable` (§9, §10).

| # | Escenario | Entonces |
|---|---|---|
| E1 | Cold start, estado `curation_started` | El catálogo, las fichas y las reseñas previas funcionan. Se ve el aviso de curación. El formulario de reseña está deshabilitado y explica por qué. Las recomendaciones aparecen "en espera". |
| E2 | Pasa a `curation_finished` con el usuario en una ficha | En 3 segundos o menos, sin recargar, el formulario se habilita y aparece el aviso breve. Las similares siguen en espera, con el motivo. |
| E3 | Pasa a `indexed` | En 3 segundos o menos se cargan las recomendaciones, desaparece la banda y la consulta pasa a cada 30 segundos. |
| E4 | Warm start (`indexed` desde la primera consulta) | No se ve la banda ni los avisos breves; todo está habilitado apenas llega el estado. Si el backend acaba de arrancar y la primera respuesta es `initializing`, la banda aparece hasta que informe `indexed`, y ahí se ve el aviso breve: es el comportamiento del backend, no del frontend. |
| E5 | `initializing` | Aviso de `initializing`; formulario y recomendaciones deshabilitados. |
| E6 | El backend se cae y vuelve | Aparece "No hay conexión…"; cuando el backend vuelve, todo se recupera solo, sin recargar: la banda desaparece y se vuelven a pedir las lecturas en pantalla que fallaron mientras estaba caído. |
| E7 | El `POST` de una reseña devuelve `503 not_ready` | Se vuelve a consultar el estado. Si en la sesión el voto nunca estuvo habilitado, el formulario queda deshabilitado con el motivo de `details.state`. Si ya estaba habilitado, se ve "No pudimos enviar la reseña. Probá de nuevo en unos segundos." y se conserva lo escrito. |
| E8 | Con `indexed` ya visto, `/api/status` responde `initializing` (el backend se reinició) | Nada se bloquea ni reaparece la banda: el estado de la sesión sigue en `indexed`. |

---

## 6. Usuario activo

La lista sale de `GET /api/users` (2.000 usuarios, `{user_id, user_name}`) y se pide una vez por sesión.

- **Selector con búsqueda** en el encabezado, que se abre desde un botón con las iniciales y el nombre (en móvil, solo las iniciales; sin usuario, "Elegir usuario"). Filtra por nombre o por `user_id` (subcadena, sin distinguir mayúsculas ni acentos), se maneja con el teclado y muestra "Nombre · usr_0042". Con 2.000 usuarios, un `<select>` común no sirve. Muestra como máximo 50 coincidencias a la vez.
- **Al principio no hay usuario elegido** (F5). La elección se guarda en el navegador (`localStorage`) y se recupera al volver. El usuario guardado se usa enseguida, sin esperar a la lista. Cuando llega la lista, si no está, se descarta. Si un pedido con ese usuario responde `404`, también se descarta.
- Tiene una opción para quitar el usuario.
- Cambiar de usuario actualiza "Recomendadas para vos" y el autor de las reseñas nuevas. No hace falta recargar.

| # | Escenario | Entonces |
|---|---|---|
| U1 | Primera visita | No hay usuario elegido. Las recomendaciones y el formulario piden elegir uno. |
| U2 | Escribir "perez" o "0042" | Aparecen los usuarios que coinciden, por nombre o por ID. |
| U3 | Elegir un usuario y recargar la página | Sigue elegido. |
| U4 | En `localStorage` hay un `user_id` que no está en la lista | Se descarta y queda sin usuario. |
| U5 | Cambiar de usuario en el inicio | "Recomendadas para vos" se vuelve a pedir para el usuario nuevo. |

### 6.1 Reseñas del usuario (F6)

`/users/:userId` muestra el nombre del usuario y sus reseñas (`GET /api/users/{id}/reviews`, 10 por página, más recientes primero), que devuelven `Page<UserReview>` con el resumen de película (`movie: MovieSummary | null`) hidratado por el backend. Cada reseña muestra directamente el título enlazado a su ficha y la miniatura del poster sin pedir `GET /api/movies/{id}` (si `movie` es `null`, muestra "Película no disponible" sin enlace). En el encabezado se agrega "Mis reseñas" cuando hay usuario elegido. Un `user_id` con formato inválido (`400`) o que no está en la lista (`404`) muestra "Usuario no encontrado".

Sirve para mostrar el historial que usa el recomendador, y para comprobar que una reseña enviada terminó guardada.

---

## 7. Catálogo

En `/`: `GET /api/movies?q=&genre=&page=&page_size=24`. Sin búsqueda ni filtro y en la página 1, el inicio tiene además la destacada y las recomendaciones (§10, §20.4).

- **La búsqueda, el género y la página van en la URL** (`/?q=matrix&genre=Drama&page=2`), así funcionan atrás y adelante, la recarga y los enlaces compartidos.
- **La búsqueda está en el encabezado** (F32), en todas las pantallas: desde otra pantalla, escribir lleva a `/?q=…`. Se aplica 300 ms después de la última tecla, sin espacios al inicio ni al final, y el foco sigue en el campo. Vacía, no se manda `q`. Cambiar la búsqueda o el género vuelve a la página 1.
- **El filtro de género es la fila "Explorar por género"** (`GenreRail`): enlaces a `?genre=X` con "Todos" y los 25 géneros de `GET /api/genres`, cada uno con su etiqueta (§18.5) y el actual marcado. Reemplaza al `<select>`.
- **El título de los resultados** dice lo que se ve: "Todo el catálogo, de la A a la Z", "Resultados para «matrix»", la etiqueta del género, o las dos cosas ("Ciencia ficción: resultados para «matrix»").
- **Parámetros inválidos en la URL** se corrigen sin llegar al backend, para que nunca haya un `400`: una página que no es un entero ≥ 1 pasa a 1, y un género que no es uno de los valores de `GET /api/genres` se ignora. Por eso el primer pedido del catálogo espera esa lista, que es fija y queda en caché. **La query al backend se arma siempre con los valores ya leídos**, nunca copiando la de la URL: un parámetro repetido (`?q=a&q=b`) da `400` en el backend. Si se repite, vale el primero.
- Cada tarjeta muestra el poster (proporción 2:3), el título, el año y el rating de IMDb, sin géneros (F33). Los campos `null` o vacíos se omiten. La tarjeta lleva a la ficha. La grilla va de 2 a 8 columnas según el ancho (F34).
- Paginación con "Anterior" y "Siguiente" y el texto "Página X de Y", con Y = ⌈`total` / 24⌉. Al cambiar de página se vuelve al principio de la grilla.
- Mientras carga una página nueva, se sigue viendo la anterior atenuada, sin saltos de diseño. La primera carga muestra tarjetas esqueleto.

| # | Escenario | Entonces |
|---|---|---|
| C1 | Entrar a `/` | Se ve la primera página del catálogo (24 películas) con sus posters. |
| C2 | Escribir "matrix" en el buscador del encabezado | Después de 300 ms se buscan las películas con "matrix" en el título; la URL pasa a `/?q=matrix`. |
| C3 | Elegir "Drama" en la fila de géneros con la búsqueda "love" | Se piden `q=love` y `genre=Drama` juntos, desde la página 1. |
| C4 | Ir a la página 2 y volver con "atrás" del navegador | Vuelve a la página 1 con los mismos filtros. |
| C5 | Abrir `/?page=abc&genre=Inventado` | Se muestra la página 1 sin filtro de género; no hay pedido con esos valores. |
| C6 | Búsqueda sin resultados | "No encontramos películas" y un botón para limpiar los filtros. |
| C7 | `/?page=999` con menos páginas | "Esta página no existe" y un enlace a la página 1. |
| C8 | Película con `poster: null` o con una URL que no carga | Se ve un poster genérico con el título. |
| C9 | Durante la curación aparecen dos películas con el mismo título | Se muestran las dos (tienen `id` distinto). |

---

## 8. Ficha de película

En `/movies/:movieId`: `GET /api/movies/{id}` (`MovieDetail`, 01 §3.1). Un `id` con formato inválido (`400`) o inexistente (`404`) muestra "Película no encontrada", con un enlace al catálogo.

**Qué se muestra:** poster, título, año, tipo (una etiqueta "Serie" si `type` es `series`), clasificación (`rated`), duración (`runtime` en "1 h 30 min"), fecha de estreno (`released`), géneros, rating de IMDb sobre 10 con la cantidad de votos, directores, guionistas, reparto, países e idiomas. Los principales van en la cabecera, con el poster de fondo; guionistas, países, idiomas y estreno van en "Detalles", al final (§20.4). Los géneros muestran su etiqueta (§18.5) y enlazan a `/?genre=X` (I7). Hay un botón "Calificar", que lleva al formulario de voto sin navegar (V5). Fechas, duración y cifras siguen el idioma (§18.4). **Sinopsis:** se muestra `plot`; si `fullplot` no es `null` y es distinto de `plot`, un botón "Leer sinopsis completa" muestra `fullplot`. Los campos `null` o vacíos se omiten; si `plot` está vacío, se ve "Sin sinopsis". El título de la pestaña es "<título> · DCIC-Flix26".

**Reseñas de la comunidad:** `GET /api/movies/{id}/reviews`, 10 por página, más recientes primero, con paginación y el total. Cada reseña muestra:
- el nombre del usuario, que enlaza a su página (§6.1) solo si el `user_id` está en la lista de usuarios (durante la curación hay reseñas de `usr_0000` o con `user_id` vacío);
- la nota en estrellas de 1 a 5, o "Sin nota" si es `null`;
- la etiqueta "Nota inferida por IA" si `rating_source` es `llm`;
- el comentario, o "Sin comentario" si es `null`;
- la fecha, o "Sin fecha" si es `null`.

Sin reseñas: "Todavía no hay reseñas de esta película." La sección tiene un botón "Actualizar" que vuelve a pedir la página actual (F7).

**Idioma del contenido:** con la interfaz en español, junto a la sinopsis y arriba de la lista de reseñas se avisa si el texto llegó traducido o en inglés (§19.3).

Junto a las reseñas va el formulario de voto (§9), y debajo, "Más como esta" (§10).

| # | Escenario | Entonces |
|---|---|---|
| D1 | Abrir una película desde el catálogo | Se ven todos los campos que no son `null` y la primera página de reseñas. |
| D2 | `/movies/zzz` (formato inválido) o un ID inexistente | "Película no encontrada". |
| D3 | `fullplot` distinto de `plot` | Se ve `plot` y el botón "Leer sinopsis completa". |
| D4 | `runtime: null`, `rated: null` y `cast: []` | Esos datos no aparecen; el resto de la ficha se ve normal. |
| D5 | Reseña con `rating: null`, `comment: null` y `date: null` | "Sin nota", "Sin comentario" y "Sin fecha". |
| D6 | Reseña con `rating_source: "llm"` | Muestra la etiqueta "Nota inferida por IA". |
| D7 | Película con 25 reseñas | 3 páginas de 10; "Siguiente" muestra las siguientes. |
| D8 | `released: "2002-10-01T00:00:00Z"` | Se muestra "1 de octubre de 2002" (en inglés, "October 1, 2002"): `released` se muestra en UTC, para que no salga el día anterior (F15). |

---

## 9. Voto y reseña

Está en la ficha. Qué muestra el formulario, en este orden de prioridad:

0. Si todavía no llegó la primera respuesta de `/api/status`: "Consultando el estado del sistema…", deshabilitado.
1. Si `features.vote` es `false`: el formulario está deshabilitado y dice por qué, según el estado ("Las reseñas se habilitan cuando termine la curación de datos").
2. Si no hay usuario elegido: "Elegí un usuario para publicar una reseña", con un botón que abre el selector.
3. Si no: el formulario habilitado, que dice con qué usuario se publica ("Publicás como" con el nombre y el ID).

**Campos:**
- **Nota:** obligatoria, de 1 a 5 estrellas. Es un grupo de opciones que se puede usar con el teclado.
- **Comentario:** obligatorio. Se le quitan los espacios al inicio y al final, y tiene que quedar con **1 a 2.000 caracteres**, contados como el backend: en *code points*, no en unidades UTF-16 (RF-BE-04 y §12.1). Se muestra un contador ("143/2000").

El botón "Publicar reseña" está deshabilitado mientras falten datos. Debajo se aclara: "Si ya calificaste esta película con este usuario, la nueva reseña reemplaza a la anterior" (es lo que hace `catalog-api`, que guarda una reseña por usuario y película).

**Envío:** `POST /api/movies/{id}/reviews` con `{user_id, rating, comment}`, donde `comment` ya viene sin los espacios del principio y del final. Mientras se envía, el botón queda deshabilitado, para no mandarla dos veces.

| Respuesta | Qué se ve |
|---|---|
| `202` | La confirmación del párrafo siguiente. El formulario se vacía (F7). |
| `400` con `details.field` | Un error en ese campo: `rating`, `comment` o `user_id` ("El usuario elegido no es válido"). |
| `400` con `details: null` | "No pudimos procesar la reseña. Revisá los datos." |
| `404` | "Esta película ya no está disponible." |
| `503 not_ready` | Se vuelve a consultar el estado (E7). |
| `503 dependency_unavailable`, error de red o `500` | "No pudimos enviar la reseña. Probá de nuevo en unos segundos." Se conserva lo escrito y no se reintenta solo. |

**Después del `202` (F7).** La reseña se guarda de forma asincrónica (RabbitMQ → `catalog-api`), así que no aparece enseguida en el listado. Solo se muestra la confirmación: no se agrega una reseña provisoria ni se vuelve a pedir el listado solo. El listado de esa película y el del usuario quedan marcados como desactualizados, así que se vuelven a pedir la próxima vez que se muestren: al cambiar de página de reseñas, al volver a la ficha o con el botón "Actualizar" de la sección (§8). La confirmación lo aclara: "Reseña enviada: aparece en unos segundos. Tocá «Actualizar» para verla." (en inglés, "Review sent. It will show up in a few seconds. Select “Refresh” to see it.")

| # | Escenario | Entonces |
|---|---|---|
| R1 | Estado `curation_started` | Formulario deshabilitado con el motivo; no se puede enviar. |
| R2 | `curation_finished` sin usuario elegido | "Elegí un usuario…"; el botón abre el selector. |
| R3 | Usuario elegido, 4 estrellas y "Muy buena" | Se envía `{"user_id": "usr_0042", "rating": 4, "comment": "Muy buena"}` y se ve la confirmación. |
| R4 | Comentario de solo espacios | "Publicar reseña" deshabilitado, con el error en el comentario. |
| R5 | Comentario de 2.001 caracteres, o de 2.000 *emojis* (2.000 *code points*) | El primero no se puede enviar; el segundo sí. |
| R6 | Doble clic en "Publicar reseña" | Se manda un solo pedido. |
| R7 | El backend responde `400` con `field: "comment"` | Error en el comentario; lo escrito se conserva. |
| R8 | El backend responde `503 dependency_unavailable` | Mensaje de reintento; lo escrito se conserva. |
| R9 | `202` | Se ve la confirmación y el formulario queda vacío; no se agrega ninguna reseña provisoria al listado. |

---

## 10. Recomendaciones

| Sección | Dónde | Pedido |
|---|---|---|
| "Recomendadas para vos" | En `/`, arriba del catálogo, solo sin búsqueda ni filtro y en la página 1 (F14). | `GET /api/users/{user_id}/recommendations?limit=12` |
| "Más como esta" | En la ficha. | `GET /api/movies/{id}/similar?limit=12` |

Las películas se muestran en una fila horizontal (`Row`, §20.4) con la misma tarjeta del catálogo. En el inicio, **la primera recomendada va en la destacada** (F31) y la fila sigue con las demás; si solo hay una, no hay fila. Mientras no hay destacada, la sección va dentro de la bienvenida (J1). **Puede haber menos de 12**, porque el backend descarta las películas que el catálogo no devuelve (§12.1). El `score` no se muestra.

Qué se ve, en este orden de prioridad (como en el formulario, §9):

| Situación | Qué se ve |
|---|---|
| Todavía no llegó la primera respuesta de `/api/status` | "Consultando el estado del sistema…". |
| `features.recommendations` es `false` | La sección en espera, con el motivo según el estado ("Las recomendaciones se habilitan cuando termine el entrenamiento del recomendador"). No se hace el pedido. |
| Sin usuario elegido (solo en el inicio) | "Elegí un usuario para ver recomendaciones personalizadas." |
| Cargando | Tarjetas esqueleto. |
| `503 dependency_unavailable` | "Cargando recomendaciones…", y se reintenta solo a los `Retry-After` segundos (5 si no viene), sin límite mientras la sección esté visible. Es el caso del warm start con el recomendador cargando su modelo (02 §7). |
| `503 not_ready` | Se vuelve a consultar el estado y se reintenta como con `dependency_unavailable` (E7). |
| `strategy: "popular_fallback"` | El título pasa a "Populares en DCIC-Flix26" (en inglés, "Popular on DCIC-Flix26"), con la aclaración "Todavía no hay suficientes reseñas de {nombre} para personalizar". |
| `404` en similares | "No hay películas similares para esta." |
| Lista vacía | "No hay recomendaciones por ahora." |
| Otro error | Un mensaje y un botón "Reintentar". |

| # | Escenario | Entonces |
|---|---|---|
| M1 | `indexed`, usuario elegido, `strategy: "personalized"` | "Recomendadas para vos" con hasta 12 películas: la primera en la destacada y las demás en la fila (V1). |
| M2 | `strategy: "popular_fallback"` | El título y la aclaración de populares. |
| M3 | `curation_finished` | Las dos secciones en espera; no se piden. En el inicio, bienvenida con el motivo (V3). |
| M4 | El estado pasa a `indexed` | Las secciones se piden solas (E3). |
| M5 | `503 dependency_unavailable` dos veces y después `200` | "Cargando recomendaciones…" y, sin intervención, las películas. |
| M6 | Similares responde `404` | "No hay películas similares para esta." |
| M7 | Se piden 12 y llegan 9 | Se muestran las 9. |
| M8 | Hay búsqueda o filtro en `/` | No se muestra "Recomendadas para vos". |

---

## 11. Auditoría (`/audit`)

Ruta accesible **solo por URL directa** (RF-FE-08): ningún menú, pie de página ni otra pantalla la enlaza. La página lleva `<meta name="robots" content="noindex">` y no aparece en ningún `robots.txt` ni mapa del sitio.

**Resumen** (`GET /api/audit/summary`):
- el total de registros y la fecha y hora del último;
- **cuántos ítems resolvió el LLM**, que es el `total` de `GET /api/audit/records?source=llm&page_size=1`;
- una fila por cada par `(category, action)`, ordenada por cantidad, con su etiqueta en el idioma de la interfaz (tabla de abajo) y una barra proporcional. Las cantidades son **registros**, no documentos: por ejemplo, "Película duplicada · Fusionado" incluye también los campos completados desde una copia (01 §3.4.1), así que no es la cantidad de películas deduplicadas.

Hacer clic en una fila filtra el explorador por esa categoría y acción. Mientras el estado no sea `indexed`, el resumen se actualiza cada 5 segundos, para ver el avance de la curación (F12). Sigue hasta `indexed` y no solo hasta `curation_finished`, porque el auditor puede seguir consumiendo registros unos segundos después. Tiene además un botón "Actualizar".

**Explorador** (`GET /api/audit/records`, 20 por página, más recientes primero):
- **Filtros, todos combinables:** categoría (las 16 de 01 §3.4.1), acción (5), colección (`movies`, `reviews`), origen ("Regla" o "LLM") y documento (`document_id`). Van en la URL, como en el catálogo.
- El backend no valida estos parámetros (§12.1), así que el frontend solo manda valores conocidos. El `document_id` se pasa a minúsculas (el auditor solo acepta hexadecimal en minúscula); si no tiene 24 caracteres hexadecimales, se muestra un error en el campo y no se pide nada. La query se arma con los valores ya leídos, como en el catálogo (§7).
- **Columnas:** fecha y hora (con el formato del idioma, §18.4), categoría, acción, colección, documento, campo y origen. El origen LLM se destaca con una etiqueta.
- **Al expandir un registro** se ven "Antes" y "Después" lado a lado: los textos entre comillas, los números tal cual, las listas y los objetos como JSON con sangría, y `null` como "—". Si es un registro del LLM, se ven también la **reseña que leyó el modelo** (`llm_input`), para poder juzgar la nota, y la **justificación** que dio. `before`, `after`, la reseña y la justificación se muestran como vienen, sin traducir (F16, F28).
- **Enlace al documento:** si la colección es `movies`, el `document_id` enlaza a la ficha, salvo que el registro haya eliminado la película: `deleted`, o `merged` sin `field` (una copia fusionada). Esas ya no tienen ficha: el ID se muestra sin enlace, con un aviso al pasar el mouse, y el detalle de una copia fusionada enlaza a la película que se conservó. Un `merged` con `field` es un campo completado en la película conservada, que sí existe, y enlaza.
- El explorador no se actualiza solo, para que las filas no se muevan mientras se leen. Tiene un botón "Actualizar".

**Etiquetas** (01 §3.4.1 dice que el frontend las traduce):

| `category` | Español | English |
|---|---|---|
| `duplicate_movie` | Película duplicada | Duplicate movie |
| `missing_title` | Título faltante | Missing title |
| `invalid_year` | Año inválido | Invalid year |
| `invalid_runtime` | Duración inválida | Invalid runtime |
| `malformed_genres` | Géneros mal formados | Malformed genres |
| `invalid_imdb_rating` | Rating de IMDb inválido | Invalid IMDb rating |
| `invalid_imdb_votes` | Votos de IMDb inválidos | Invalid IMDb votes |
| `title_whitespace` | Espacios en el título | Extra spaces in title |
| `spam_comment` | Comentario basura | Spam comment |
| `invalid_date` | Fecha inválida | Invalid date |
| `orphan_review` | Reseña huérfana | Orphan review |
| `duplicate_vote` | Voto duplicado | Duplicate vote |
| `anonymous_review` | Reseña anónima | Anonymous review |
| `rating_wrong_type` | Nota con tipo incorrecto | Rating with wrong type |
| `rating_out_of_range` | Nota fuera de rango | Rating out of range |
| `missing_rating` | Nota faltante | Missing rating |

Acciones: `normalized` Normalizado / Normalized, `deleted` Eliminado / Deleted, `merged` Fusionado / Merged, `reassigned` Reasignado / Reassigned, `imputed` Imputado / Imputed. Origen: `rule` "Regla" / "Rule", `llm` "LLM" en los dos idiomas. Un código desconocido se muestra tal cual.

| # | Escenario | Entonces |
|---|---|---|
| A1 | Recorrer toda la aplicación | No hay ningún enlace a `/audit`. |
| A2 | Entrar a `/audit` por URL | Se ven el resumen y la primera página del explorador. |
| A3 | Filtrar por origen "LLM" | Solo registros `imputed` con su justificación; el total coincide con el del resumen. |
| A4 | Clic en la fila "Película duplicada · Fusionado" | El explorador queda filtrado por `category=duplicate_movie&action=merged`. |
| A5 | Expandir un registro con `before: 999` y `after: 3` | "Antes: 999", "Después: 3", la reseña que leyó el LLM y la justificación. |
| A6 | `document_id` "abc"; después, uno válido en mayúsculas | El primero: error en el campo y no se hace el pedido. El segundo se pide en minúsculas. |
| A7 | Estado `curation_started` o `curation_finished` | El total del resumen sube solo cada 5 segundos. |
| A8 | Sin registros (cold start recién empezado) | "Todavía no hay registros de auditoría." |
| A9 | El auditor no responde (`503`) | "El servicio de auditoría no responde", con "Reintentar". |

---

## 12. Errores y datos sucios

**Los textos de error se arman a partir de `error.code` y `details.field`, nunca de `error.message`**, que el backend escribe en inglés (F9). Cada texto está en los dos idiomas (§18.3); los de la tabla son los del español.

| Situación | Texto genérico (cada pantalla puede usar uno más preciso) |
|---|---|
| `400 invalid_request` | "Hay un dato inválido en el pedido." |
| `404 not_found` | "No encontramos lo que buscabas." |
| `503 not_ready` | El motivo según `details.state` (§5). |
| `503 dependency_unavailable`, red caída o respuesta que no es JSON | "El servicio no responde en este momento. Reintentando…" o "Probá de nuevo en unos segundos." |
| `500 internal_error` u otro status | "Ocurrió un error inesperado." y "Reintentar". |

Las lecturas (catálogo, ficha, reseñas, auditoría) se reintentan solas, dos veces, ante `503` o un error de red, antes de mostrar el error. Las escrituras no se reintentan solas.

**Datos sucios durante la curación** (01 §5, DECISIONES_ARQUITECTURA): solo `id` y `title` están garantizados. Cualquier otro campo puede venir `null` o vacío, una película puede aparecer duplicada, y una reseña puede venir sin nota, sin fecha o sin película. La interfaz nunca se rompe por eso: omite el dato o muestra el texto de "Sin…" de cada pantalla. Los textos muy largos o sin espacios se cortan sin desbordar el diseño.

### 12.1 Comportamiento real del backend que el frontend tiene en cuenta

Comprobado en `backend/internal/httpapi`, donde los contratos no lo fijan o difieren:

- **Todo `503` trae `Retry-After: 5`.**
- En el `POST` de reseñas, en las recomendaciones y en similares, **el estado se valida antes que los datos**: antes de que la función esté habilitada, la respuesta es `503 not_ready` aunque los datos sean inválidos.
- El comentario se recorta y se cuenta en *code points* (1 a 2.000). Un JSON con tipos incorrectos (por ejemplo, `rating: "4"`) da `400` con `details: null`.
- Las recomendaciones y las similares pueden traer menos ítems que `limit`.
- `/api/audit/records` reenvía la query al auditor sin validarla, y devuelve el `400` del auditor tal cual.
- `PublicReview.rating` puede ser `null` durante la curación.
- Un método no permitido responde `405` con `code: "invalid_request"`.
- Al 2026-12-06 no lee la cookie `lang`, no manda `Content-Language` y `GET /api/genres` devuelve strings; responde `200` en inglés con la cookie (§19.4).

---

## 13. Requisitos no funcionales

| # | Requisito |
|---|---|
| Q1 | **Responsive:** se usa bien entre 360 px y 1.920 px de ancho. La grilla del catálogo va de 2 columnas en un teléfono a 8 en un escritorio ancho (2, 3, 4, 6 y 8: divisores de 24, así no quedan filas incompletas). |
| Q2 | **Accesibilidad (objetivo; los tests de nivel 2 buscan los elementos por rol y etiqueta, lo que verifica una parte):** todo se puede usar con el teclado (incluidos el selector de usuario y las estrellas), el foco se ve, las imágenes tienen texto alternativo (el título), los campos tienen etiqueta, el contraste cumple WCAG AA, `<html lang>` según el idioma de la interfaz (L1, L2), se respeta `prefers-reduced-motion` (V9), y los avisos de estado y de envío se anuncian (§5). |
| Q3 | **Rendimiento:** el JavaScript inicial pesa como máximo 250 KB con gzip (lo informa `vite build`). Los posters fuera de la pantalla se cargan de forma diferida y reservan su espacio. Volver a una pantalla ya vista muestra lo que había en caché mientras se actualiza. El límite incluye los textos de los dos idiomas. La fuente no cuenta, pero el subconjunto latino no pasa de 100 KB, y se precarga solo el archivo principal. |
| Q4 | **Fechas y números:** formato `en-US` o `es-AR` según el idioma (§18.4). `released` es una fecha sin hora (medianoche UTC) y se muestra en UTC (F15). La fecha de las reseñas tiene hora y se muestra sin la hora, en la hora local: una reseña enviada a las 22:00 de Argentina no sale con la fecha del día siguiente. La fecha y hora de la auditoría van en la hora local. |
| Q5 | **Seguridad (F17):** nginx no publica su versión y agrega `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` y una `Content-Security-Policy` que solo permite scripts y conexiones al mismo origen, estilos del mismo origen y en línea (`'unsafe-inline'`), e imágenes del mismo origen, `data:` y cualquier origen HTTPS (los posters). En el código de la aplicación no hay secretos ni URLs de servicios internos. |
| Q6 | **Logs (03 §7, F18):** nginx escribe por `stdout` **una línea JSON por pedido**, con `ts`, `level`, `service: "frontend"` y `msg: "request"`, más `method`, `path`, `status` y `duration_s` (segundos, con milisegundos: nginx no puede convertirlos). `level` sale del status: `error` para 5xx, `warn` para 4xx e `info` para el resto. `/health` no se loguea. Los mensajes de texto del *entrypoint* de la imagen se apagan (`NGINX_ENTRYPOINT_QUIET_LOGS=1`). El log de errores de nginx queda en su formato propio: es una limitación conocida. |
| Q7 | **Build reproducible:** las dependencias están fijadas en `package-lock.json` y la imagen se arma con `docker compose up --build`, sin pasos manuales. |
| Q8 | **Contraste:** todo texto cumple WCAG AA sobre su fondo, incluido el texto sobre el resplandor del poster: el degradado de la cabecera garantiza el contraste con cualquier poster. |
| Q9 | **Sin saltos de diseño:** la destacada reserva su alto antes de que llegue la ficha, y la fuente se carga sin mover el texto más de lo que mueve `font-display: swap`. |

---

## 14. Tests

Cada test lleva en el nombre el ID del caso de la spec que cubre (`N3`, `E2`, `R5`, etc.), así se puede ver qué casos están cubiertos. Los niveles 1 a 3 corren sin levantar el sistema; el 4 necesita el compose levantado. No hay tests con navegador real (F11).

| Nivel | Qué cubre | Herramienta |
|---|---|---|
| 1. Unitarios | Funciones y hooks sin red: formato de fechas, duraciones y cifras por idioma (L10), conteo y validación del comentario, lectura de los parámetros de la URL, interpretación de los errores (`code`, `field`, `Retry-After`), intervalo de consulta del estado, etiquetas de auditoría. Lectura y escritura de la cookie del idioma (L7, L15). El cliente manda el idioma solo como cookie, nunca `lang` en la query (B1, B2, B7). Lectura de las dos formas de `GET /api/genres` (B9, B10). Todo texto tiene sus dos versiones no vacías, y los textos con parámetros devuelven algo no vacío con datos de ejemplo (L13, L14). | Vitest |
| 2. Integración de la aplicación | Cada pantalla con un backend simulado que cumple 05 §1, incluidas las transiciones de estado y los errores: los casos E, U, C, D, R, M y A, que corren en español con la cookie `lang=es`. Cada pantalla tiene además al menos un test en inglés. Casos L, B (con y sin `Content-Language`, y con las dos formas de géneros) y V1 a V8. | Vitest + Testing Library + MSW |
| 3. Integración del contenedor | La imagen real de nginx con un backend de prueba que devuelve lo que recibe: N2 a N7, N9 y N10 (la cookie `lang=es` llega al backend y su `Content-Language` llega al navegador). | Script con Docker y `curl` |
| 4. Integración con el sistema real (F11) | Con el compose levantado: el cliente de la API contra `http://localhost:8080`, comprobando que las respuestas reales tienen la forma que espera la aplicación; B8 (las mismas rutas con la cookie `lang=es` tienen la misma forma); N1 y N8; y una reseña de punta a punta (`202` y después aparece en el listado; como `catalog-api` guarda una reseña por usuario y película, correrlo de nuevo la reemplaza). | Vitest (configuración aparte) + `docker compose exec` |

**Chequeos de textos y de URLs.** Dos tests de nivel 1 leen los archivos de `src/`:
- **Sin textos sueltos (L14):** falla si un componente tiene texto visible escrito directo (texto JSX con letras, o `aria-label`, `placeholder`, `title` o `alt` con un literal). Las excepciones están en una lista con su motivo.
- **URLs sin `lang` (L6):** falla si algo fuera de los tests arma URLs con `lang=`: el idioma va en la cookie.

**Revisión visual (manual, F11).** Capturas con Chrome sin interfaz en 360, 768, 1280 y 1920 px, en inglés y en español, de: inicio (con destacada, bienvenida y búsqueda), ficha (con poster y sin poster), reseñas del usuario y `/audit`. Lista: contraste, foco visible, sin desbordes ni desplazamiento horizontal, títulos largos cortados sin romper el diseño, y nada que diga "Reproducir" (V10, V11).

---

## 15. Fuera de alcance

- **El chat cinéfilo** (RF-LLM-02, F10). Necesita endpoints nuevos en el `backend` y en el `llm-adapter`, y el frontend solo habla con el backend. Si el equipo lo agrega, la parte del frontend va en una spec aparte.
- **La traducción en sí** (RF-LLM-01): la implementan el `backend` y el `llm-adapter` (§19.5). El frontend solo pide el idioma y avisa en qué idioma llegó cada texto.
- Más de dos idiomas, recordar el idioma elegido más allá de la cookie, o detectarlo del navegador (F22).
- Un botón "Ver original" en los textos traducidos.
- Un orden del catálogo distinto del alfabético (sería una mejora del `catalog-api`).
- Login y autenticación reales.
- Renderizado en el servidor, SEO, `hreflang` y aplicación instalable (PWA).
- Editar o borrar reseñas.
- Mostrar el email de los usuarios (el backend no lo expone, RF-BE-01).
- Tests con navegador real (Playwright): F11.

---

## 16. Decisiones

| # | Tema | Propuesta | Estado | Sección |
|---|---|---|---|---|
| F1 | Stack | SPA con Vite + React + React Router, servida por nginx. | Tomada | §2 |
| F2 | Lenguaje | TypeScript, con los tipos de las vistas de 01 §4 escritos a mano (no hay código compartido entre servicios). | Propuesta | — |
| F3 | Pedidos al backend | TanStack Query: caché, reintentos, consulta periódica del estado y habilitación de pedidos según `features`. | Propuesta | §5, §10 |
| F4 | Estilos | Tailwind CSS con componentes propios; el tema es "la sala se apaga", con los tokens de la §20.3. Sin librería de componentes. | Tomada | §20 |
| F5 | Usuario al principio | Ninguno; la elección se guarda en `localStorage`. | Propuesta | §6 |
| F6 | Pantalla de reseñas del usuario | Se incluye (`/users/:userId`), con "Mis reseñas" en el encabezado. | Tomada | §6.1 |
| F7 | Qué se ve después del `202` | Solo la confirmación; los listados afectados quedan desactualizados y se vuelven a pedir al mostrarse. | Tomada | §9 |
| F8 | Backend inalcanzable | nginx responde `503 dependency_unavailable` en JSON, con `Retry-After: 5`. | Propuesta | §2, §3 |
| F9 | Textos de error | Según `code` y `field`, en español; nunca el `message` del backend. | Propuesta | §12 |
| F10 | Funciones con LLM | El frontend cubre su parte de RF-LLM-01 (§19): pide el idioma y avisa en cuál llegó cada texto. La traducción depende del `backend` y el `llm-adapter`. El chat (RF-LLM-02) sigue fuera de alcance. **Sin la traducción en el backend, la mitad "funciones LLM" del criterio de la rúbrica no llega al nivel excelente.** | Propuesta | §15, §19 |
| F11 | Alcance de los tests de integración | Niveles 1 a 4 de la §14: unitarios, aplicación con MSW, contenedor y sistema real. Sin navegador (Playwright). | Tomada | §14 |
| F12 | Actualización de `/audit` | El resumen cada 5 segundos hasta `indexed`, más un botón "Actualizar"; el explorador, a mano. | Propuesta | §11 |
| F13 | Tamaños | Catálogo 24 por página, reseñas 10, recomendaciones 12, similares 12, auditoría 20. | Propuesta | §7–§11 |
| F14 | Dónde va "Recomendadas para vos" | En `/`, solo sin búsqueda ni filtro y en la página 1. | Propuesta | §10 |
| F15 | Zona horaria de las fechas | `released` en UTC; la fecha de las reseñas y la de la auditoría, en la hora local. | Propuesta | §8, §13 |
| F16 | `before` y `after` en `/audit` | Se muestran como vienen; pueden incluir `user_email`, como permite 01 §3.4. | Propuesta | §11 |
| F17 | Encabezados de seguridad | Los de Q5. | Propuesta | §13 |
| F18 | Logs | Accesos en JSON por `stdout` (con `duration_s`); el log de errores de nginx queda en su formato. | Propuesta | §13 |
| F19 | Estado en la sesión | El frontend se queda con el estado más alto visto; un `initializing` del backend reiniciado no vuelve a bloquear nada. | Propuesta | §5 |
| F20 | Idiomas | Inglés (por defecto) y español. | Tomada | §18 |
| F21 | Dónde se guarda el idioma | En la cookie `lang` (un año), que escribe solo el selector; la URL no lleva el idioma. Cambió el 2026-12-06: antes iba en la URL (§18.1). | Tomada | §18.1 |
| F22 | Fuente del idioma | Solo la cookie, sin detección del navegador; sin cookie, inglés. | Tomada | §18.1 |
| F23 | Textos estáticos | Módulos de mensajes al lado de cada componente o pantalla, con los dos idiomas por texto y completitud controlada por tipos. Sin librería: `Intl` cubre plurales y formatos, y la rúbrica penaliza las dependencias de más. Alternativas descartadas: un archivo por idioma, que separa las dos versiones de cada texto, y `react-i18next`, que suma peso y claves sin tipos. | Propuesta | §18.3 |
| F24 | Formatos | `Intl` con `en-US` y `es-AR`. | Propuesta | §18.4 |
| F25 | Idioma de los datos | La cookie `lang=es`, que el navegador manda en todos los pedidos; el cliente no la escribe. El backend responde `Content-Language`. Cambió el 2026-12-06: antes iba en la query (§18.1). | Tomada | §19.1 |
| F26 | Géneros | Los traduce el backend: `GET /api/genres` devuelve pares `{ value, label }`. El valor va en la URL, en el filtro y en las vistas de películas; el frontend muestra la etiqueta. | Tomada | §18.5, §19.5 |
| F27 | Aviso del idioma del contenido | `Content-Language` en la respuesta (05 §1.1), con todos sus valores. La interfaz muestra "Traducido con IA"; "Traducido con IA" y "Algunos textos se muestran en inglés…" si vino `es, en`; o "Se muestra en inglés…". Cambió el 2026-12-08: se agregó el aviso parcial (cambio 02). | Tomada | §19.3 |
| F28 | Datos de `/audit` | Se muestran como están guardados en los dos idiomas; solo se traducen las etiquetas. | Propuesta | §11, §18.5 |
| F29 | Dirección visual | "La sala se apaga", con los tokens de la §20.3. | Propuesta | §20 |
| F30 | Tipografía | Archivo variable (peso y ancho), servida desde el mismo origen. | Propuesta | §20.3 |
| F31 | Inicio | La destacada es la primera recomendada. Sin recomendaciones, hay una bienvenida con un mosaico de posters. No se pide otro orden al catálogo. | Tomada | §20.4 |
| F32 | Búsqueda | En el encabezado, disponible en todas las pantallas; lleva a los resultados del catálogo. | Propuesta | §7, §20.4 |
| F33 | Tarjeta | Poster, título, año y rating, sin géneros. | Propuesta | §7, §20.2 |
| F34 | Columnas de la grilla | 2, 3, 4, 6 y 8 según el ancho: divisores de 24, así no quedan filas incompletas. | Propuesta | §7, Q1 |

### 16.1 Resueltas durante la implementación

| # | Tema | Cómo quedó |
|---|---|---|
| I1 | Filtros de `/audit` | Colecciones "Películas" y "Reseñas"; opciones "Todas las …"; las categorías se agrupan por colección. Hacer clic en una fila del resumen reemplaza todos los filtros por esa categoría y acción, y vuelve a la página 1. |
| I2 | Motivo de espera de las recomendaciones | En `initializing` y `curation_started`: "…cuando terminen la curación de datos y el entrenamiento del recomendador"; en `curation_finished`, el texto de la §10. |
| I3 | Textos agregados en recomendaciones | Subtítulo "Elegidas para {nombre}, según sus reseñas." con `personalized`, y botón "Elegir usuario" cuando no hay usuario. |
| I4 | Reseñas sin autor y página del usuario | Una reseña sin nombre ni `user_id` muestra "Usuario anónimo". En `/users/:userId`: "Película no disponible" si la ficha no existe, "Todavía no hay reseñas de este usuario." si no hay, la etiqueta "Usuario activo" si es el elegido, y la página en la URL (`?page=`). |
| I5 | Errores del comentario | "El comentario no puede quedar vacío." y "…como máximo 2000 caracteres." |
| I6 | Páginas fuera de rango | "Esta página no existe" con "Ir a la página 1" en el catálogo, las reseñas, la página del usuario y el explorador de `/audit`. La paginación se oculta si hay una sola página. |
| I7 | Ficha | Los géneros enlazan a `/?genre=X`. Si `plot` está vacío y `fullplot` no, se muestra `fullplot`; "Sin sinopsis" solo si faltan los dos. La sinopsis completa se cierra con "Mostrar menos". |
| I8 | Textos de `/audit` | Error del campo documento, "No hay registros para estos filtros" con filtros activos, y "Se conserva la película {id}" en los registros de películas fusionadas. |
| I9 | Parámetros inválidos en la URL | Se corrigen en el pedido al backend; la URL queda como está hasta la próxima interacción. |
| J1 | Bienvenida y recomendaciones | La sección "Recomendadas para vos" va dentro del marco de la bienvenida, y su aviso ("Elegir usuario" o el motivo de espera) es el único que lo dice: no se repite. El marco es el mismo con destacada o con bienvenida, así la sección no se remonta. |
| J2 | Datos de la destacada | Título, poster, año, rating y géneros salen de la recomendación; duración y sinopsis, de la ficha. Si la destacada es la única recomendada, la fila no se muestra. La destacada no lleva el aviso de idioma del contenido. |
| J3 | Cabecera de la ficha | `Billboard` alinea el poster arriba en la ficha (el texto es más alto que el poster) y abajo en la destacada. |
| J4 | Resumen de `/audit` | Categoría y acción como dos elementos, sin "·"; nombre accesible "Película duplicada, fusionado: N registros". Sin el rótulo "Vista interna". `font-mono` solo en el JSON de antes y después. |
| J5 | Selector de idioma | Dos botones con `aria-pressed` ("English" y "Español"; "EN" y "ES" en pantallas chicas), no un menú ni enlaces: no navegan, escriben la cookie. |
| J6 | Textos del formulario | "Publicar reseña" / "Publish review". Confirmación: "Reseña enviada: aparece en unos segundos. Tocá «Actualizar» para verla." / "Review sent. It will show up in a few seconds. Select “Refresh” to see it." "Publicás como" muestra nombre e ID como elementos separados. |
| J7 | Aviso de idioma del contenido | No aparece si no hay sinopsis o si la página de reseñas está vacía, ni mientras se ve el idioma anterior (`isPlaceholderData`). |
| J8 | Buscador del encabezado | Un `genre` inválido en la URL se conserva al escribir (el catálogo lo sigue ignorando, C5). |
| J9 | Casos sin test con su ID | L3 (recargar en español) y B6 (búsqueda en español) quedan cubiertos por todos los tests de nivel 2, que corren en español por defecto, y por C2. V4 está cubierto en `HomePage.test.tsx` y M8. V10 y V11 se verificaron con la revisión visual: 72 capturas, sin desplazamiento horizontal en 360 px. |

## 17. Trazabilidad

| Requisito | Dónde |
|---|---|
| Enunciado §3 y RF-CIC-05 (el frontend no alcanza a Mongo) | §1, §2, N8 |
| Enunciado §4.A.3 y RF-FE-07 (estado transitorio y desbloqueo) | §5, §9, §10 |
| Enunciado §4.B y RF-CIC-04 (warm start habilitado desde el primer instante) | E4 |
| RF-FE-01 (catálogo, posters, género, búsqueda) | §7 |
| RF-FE-02 (ficha y reseñas previas) | §8 |
| RF-FE-03 (selector de usuario) | §6 |
| RF-FE-04 (voto y comentario en una acción, confirmación asincrónica) | §9 |
| RF-FE-05 y RF-FE-06 (recomendaciones y similares) | §10 |
| RF-FE-08 (`/audit` oculta: métricas, antes y después, justificaciones del LLM) | §11 |
| 03 §4 (puerto 8000, proxy sin reescribir, `/health`) | §2, §3 |
| 03 §4.1 (errores) | §12 |
| 03 §7 (logs) | Q6 |
| 03 §8 (redes) | §2 |
| 02 §7 (qué habilita cada estado) | §5 |
| RF-LLM-01 (traducción de sinopsis y reseñas desde la interfaz; la traducción la hace el backend) | §18, §19, B1–B11; F10, F25–F27 |
| Enunciado §8 (traducción a un idioma seleccionable desde la interfaz) | §18.2, §19 |
| 05 §1.1 (cookie `lang` y `Content-Language`) | §19.1, §19.3, §19.5, N10 |
| 03 §4.1 (parámetros inválidos): el idioma no es un parámetro del pedido | §19.1 |
| Rúbrica "Frontend, UX y funciones LLM" | §5–§11, §18–§20, Q1–Q3, Q8, Q9; LLM en F10 y §19 |

---

## 18. Idioma de la interfaz

### 18.1 El idioma se guarda en una cookie (F21)

Historia: hasta el 2026-12-06 el idioma iba en la URL (`?lang=es`); desde entonces es una cookie.

- **La cookie `lang` es la única fuente del idioma** (F22). Con `lang=es`, español. Sin la cookie, o con cualquier otro valor, inglés. No se mira el idioma del navegador.
- **La URL no lleva el idioma.** Cada pantalla tiene una sola URL, igual en los dos idiomas: `/`, `/movies/:movieId`, `/users/:userId`, `/audit`. Un `lang` en la query de la URL se ignora.
- **La cookie la escribe solo el selector de idioma** (§18.2): `lang=es; Path=/; Max-Age=31536000; SameSite=Strict` (un año), o se borra al elegir inglés. Es la misma cookie que viaja al backend (§19.1).
- **Todas las pestañas comparten el idioma.** Una pestaña que vuelve a primer plano relee la cookie y, si cambió, pasa al idioma nuevo.
- nginx no cambia: pasa la cookie y `Content-Language` sin tocarlos (N10).
- `<html lang>` vale `en` o `es` según el idioma. El título de la pestaña mantiene la forma "<título> · DCIC-Flix26" en los dos idiomas.

### 18.2 Selector de idioma

- Está en el encabezado, en todas las pantallas: dos botones, "English" y "Español" (en pantallas chicas, "EN" y "ES"), cada uno en su propio idioma, con el actual marcado (`aria-pressed`). El grupo se llama "Language" o "Idioma" (J5).
- **Cambiar de idioma no navega:** escribe la cookie y la interfaz cambia en el lugar. Se conservan la URL, la posición en la página, la página de reseñas de la ficha y lo escrito en el formulario de reseña y en el buscador. No se agrega una entrada al historial.
- **El estado de la sesión no se toca.** El estado más alto visto (F19), el usuario activo y los avisos se conservan, y los avisos de desbloqueo no se repiten.

### 18.3 Textos de la interfaz: un componente, dos idiomas (F23)

Son textos de la interfaz todos los que no vienen del backend: etiquetas y botones, avisos y errores, estados vacíos, textos para lectores de pantalla (`aria-label`, textos ocultos), `placeholder`, títulos de pestaña y etiquetas de vocabulario cerrado (§18.5). Los textos entre comillas de esta spec son los del español; los ingleses están en los módulos de mensajes.

**Requisitos:**
- **Un solo componente por pieza de interfaz.** El componente no sabe en qué idioma está: pide sus textos y los usa. No hay `if (idioma === "es")` en los componentes, ni dos versiones de un componente.
- **Cada texto tiene sus dos versiones juntas**, en un módulo de mensajes al lado del componente o de la pantalla que lo usa. Así se ven y se revisan una al lado de la otra, y borrar un componente borra sus textos.
- **No compila si a un texto le falta un idioma.** La verificación de tipos (`npm run typecheck`) falla.
- **Oraciones completas por idioma.** No se arman oraciones pegando fragmentos traducidos, porque el orden de las palabras cambia entre idiomas. Los textos con datos ("Página 2 de 798", "Elegidas para Ana") reciben los datos como parámetros, y los plurales se resuelven dentro de cada idioma.
- **No queda texto visible escrito directo en un componente.** Lo verifica un chequeo automático (§14).
- **Español con voseo**, como el resto del proyecto. Inglés estadounidense, en oraciones con mayúscula inicial y voz activa.

### 18.4 Formatos según el idioma (F24)

| Dato | Inglés (`en-US`) | Español (`es-AR`) |
|---|---|---|
| `released` (UTC, F15) | October 1, 2002 | 1 de octubre de 2002 |
| Fecha de reseña (hora local) | Oct 1, 2002 | 1 oct 2002 |
| Fecha y hora de auditoría (hora local) | Dec 6, 2026, 3:17 AM | 6 dic 2026, 03:17 |
| `runtime` 90 | 1h 30m | 1 h 30 min |
| `imdb.rating` 6.5 | 6.5 | 6,5 |
| Cantidades | 14,245 | 14.245 |

Las zonas horarias siguen las reglas de Q4 y F15. El formato exacto de las fechas es el de `Intl` para cada idioma, así que los ejemplos son orientativos. **Los dos idiomas usan las mismas opciones de `Intl`**: para la fecha y hora de auditoría, fecha media y hora corta, así que el español deja el formato numérico (`6/12/26, 3:17:44 a. m.`).

### 18.5 Vocabulario cerrado

Son valores que vienen de la base pero pertenecen a un catálogo fijo del contrato. **El valor no se traduce: se traduce su etiqueta.** El valor original es el que va en la URL y en los pedidos.

**Géneros: las etiquetas las da el backend (F26).**
- La lista de `GET /api/genres` trae cada género con su valor y su etiqueta en el idioma pedido (§19.5), por ejemplo `{ "value": "Sci-Fi", "label": "Ciencia ficción" }`.
- **El frontend muestra siempre la etiqueta de esa lista**, en todos los lugares donde aparece un género: la fila de géneros, la destacada, la ficha y el título de los resultados.
- **El valor va en la URL y en los pedidos** (`genre=Sci-Fi`), así un enlace con filtro funciona en los dos idiomas. En las vistas de películas, `genres` también trae valores: la etiqueta sale de la lista.
- Un valor que no está en la lista se muestra tal cual. Mientras la lista no llegó, también se muestra el valor.
- La lista se pide una vez por idioma y por sesión. El género de la URL se valida contra los valores.

**El resto del vocabulario cerrado lo traduce el frontend:**

| Vocabulario | Dónde | Etiquetas |
|---|---|---|
| `category` y `action` de auditoría | `/audit` | Las de §11, en los dos idiomas ("Duplicate movie", "Merged"). |
| `type` | Ficha | `series`: "Series" / "Serie". |
| `state` del sistema | Banda y motivos | Los textos de §5, en los dos idiomas. |
| `source` | `/audit` | `rule`: "Rule" / "Regla". `llm`: "LLM" en los dos idiomas, porque `/audit` es una herramienta interna y el enunciado usa ese término. |
| `rating_source` | Reseñas | `llm`: "Rating inferred by AI" / "Nota inferida por IA". |

Un valor desconocido se muestra tal cual vino. `rated` (`PG-13`, `NOT RATED`) es un código de clasificación: se muestra tal cual en los dos idiomas.

### 18.6 Glosario

El mismo concepto se llama siempre igual en toda la interfaz. La acción de un botón y su confirmación usan la misma palabra.

| Concepto | Inglés | Español |
|---|---|---|
| Pantalla de una película | Details ("View details") | Ficha ("Ver ficha") |
| Reseña / nota | Review / rating | Reseña / nota |
| Ir al formulario de reseña | Rate it | Calificar |
| Enviar la reseña | Publish review | Publicar reseña |
| Confirmación del `202` | Review sent. It will show up in a few seconds. | Reseña enviada: aparece en unos segundos. |
| Recomendaciones | Recommended for you | Recomendadas para vos |
| `popular_fallback` | Popular on DCIC-Flix26 | Populares en DCIC-Flix26 |
| Similares | More like this | Más como esta |
| Catálogo completo | All movies, A–Z | Todo el catálogo, de la A a la Z |
| Historial del usuario | My reviews | Mis reseñas |
| Usuario activo sin elegir | Choose a user | Elegir usuario |
| Nota inferida por el LLM | Rating inferred by AI | Nota inferida por IA |
| Texto traducido por el LLM | Translated with AI | Traducido con IA |
| Volver a pedir | Refresh / Try again | Actualizar / Reintentar |

**No hay "Reproducir" ni "Mirar":** DCIC-Flix26 no tiene video, y la estética de streaming no puede prometer lo que no hay.

| # | Escenario | Entonces |
|---|---|---|
| L1 | Primera visita, sin cookie | Interfaz en inglés, `<html lang="en">`. |
| L2 | Con la cookie `lang=es` | Interfaz en español con voseo, `<html lang="es">`. |
| L3 | Elegir "Español" y recargar `/movies/573a13a7f29313caabd1bee8` o `/audit` | Sigue en español: la cookie se conserva. |
| L4 | En una ficha, ir a la página 2 de reseñas, escribir media reseña y elegir "Español" | La URL no cambia: misma página de reseñas, lo escrito se conserva y los textos de la interfaz están en español. |
| L5 | En `/?q=matrix&genre=Drama&page=2`, elegir "Español" | La URL no cambia, se ven los mismos resultados y el buscador conserva "matrix". |
| L6 | En español, recorrer tarjetas, géneros, autores de reseñas, "Mis reseñas", paginación, filtros del catálogo, "Limpiar filtros" y filtros de `/audit` | Ninguna URL lleva `lang` y la interfaz sigue en español. |
| L7 | Abrir `/movies/{id}` con un `lang` en la query y sin la cookie | Interfaz en inglés: el `lang` de la URL se ignora. |
| L8 | Abrir `/inventada` en inglés y en español | "Page not found" o "Página no encontrada", respectivamente. |
| L9 | Con el estado `indexed` ya visto y un usuario elegido, cambiar de idioma | No aparece la banda ni los avisos de desbloqueo, y el usuario sigue elegido. |
| L10 | Los datos de la tabla de §18.4 | Se ven con el formato de cada idioma. |
| L11 | En español y con `GET /api/genres` con pares en español, filtrar por "Ciencia ficción" | La URL y el pedido llevan `genre=Sci-Fi`. La fila de géneros, el título de los resultados y la ficha dicen "Ciencia ficción". |
| L12 | `/audit` en inglés y en español | Etiquetas de categoría, acción y origen en cada idioma; un código desconocido se ve tal cual. |
| L13 | Un texto agregado en un solo idioma | `npm run typecheck` falla. |
| L14 | Cada pantalla, en los dos idiomas | No aparece texto de la interfaz en el otro idioma. |
| L15 | Con la cookie `lang=fr` | Interfaz en inglés. |
| L16 | Elegir "Español" en una pestaña y volver a otra abierta en inglés | Al volver a primer plano, la otra pestaña pasa a español. |

---

## 19. Idioma de los datos

### 19.1 Qué manda el frontend (F25)

El idioma viaja en la misma cookie que guarda la elección del idioma (§18.1), no en la query.

- **Interfaz en español:** todos los pedidos a `/api` llevan la cookie `lang=es`, porque el navegador la manda sola al mismo origen: `GET` y `POST`, `/api/status`, `/api/users` y `/api/audit/*`. La URL y el cuerpo no llevan el idioma.
- **Interfaz en inglés:** no hay cookie, así que ningún pedido la lleva.
- **El cliente de la API no escribe la cookie:** la escribe solo el selector. Así una pestaña vieja no puede pisar la elección hecha en otra.
- **Fuera del navegador** (los tests corren en Node, donde `fetch` no manda las cookies del documento), el cliente manda el mismo valor en el encabezado `Cookie`, según el idioma de la interfaz. El navegador descarta ese encabezado, que es de los prohibidos.
- **El backend la lee, traduce si puede y responde `Content-Language`** (§19.3, §19.5). nginx pasa los dos encabezados sin cambios (N10).
- La query al backend se arma con valores ya leídos (§7) y nunca lleva `lang`.

### 19.2 Cambio de idioma y caché

- Las respuestas se guardan en caché **por idioma**. Al cambiar de idioma se piden los datos en el idioma nuevo: mientras llegan, se ve lo que había, atenuado, como al cambiar de página (§7).
- Al volver a un idioma ya visto, se muestra enseguida lo que estaba en caché y se actualiza en segundo plano (Q3).
- **El estado del sistema no depende del idioma.** El estado más alto visto en la sesión (F19) es uno solo para los dos idiomas.

### 19.3 Aviso del idioma del contenido (F27)

Traducir con un modelo local puede fallar o tardar. Por ejemplo, durante el cold start el `llm-adapter` está ocupado infiriendo notas. Por eso la interfaz dice la verdad sobre en qué idioma está cada texto.

- **El frontend lee el encabezado `Content-Language` de la respuesta** (05 §1.1), con todos sus valores separados por coma; de cada uno toma el idioma principal (`es-AR` cuenta como `es`). Lo mira solo en las respuestas que traen texto libre traducible: la ficha (`plot`, `fullplot`), las reseñas de la ficha y las reseñas del usuario. Los géneros no llevan aviso: son etiquetas cortas y su falta de traducción se nota sola.
- **Interfaz en español y `Content-Language: es`:** junto a la sinopsis, y arriba de la lista de reseñas, una etiqueta discreta "Traducido con IA", con el color de la IA (§20.2).
- **Interfaz en español y `Content-Language` con `es` y otro idioma (`es, en`):** el backend tradujo una parte y dejó el resto en inglés porque no se pudo traducir (05 §1.1). En el mismo lugar, la etiqueta "Traducido con IA" y al lado "Algunos textos se muestran en inglés: no se pudieron traducir." No es un error. No se marca cuál quedó en inglés: se ve al leerlo, y marcarlo pediría un campo por texto en las vistas del contrato.
- **Interfaz en español y `Content-Language` ausente o sin `es`:** en el mismo lugar, "Se muestra en inglés: la traducción no está disponible en este momento." No es un error y no bloquea nada.
- **Interfaz en inglés:** no hay aviso.
- El aviso no aparece si no hay sinopsis o si la página de reseñas está vacía, ni mientras se ve el idioma anterior (J7). La destacada del inicio no lo lleva (J2).

### 19.4 Con el backend actual

Al 2026-12-06 el backend no lee la cookie, no manda `Content-Language` y `GET /api/genres` devuelve strings. **El frontend no depende de eso para funcionar:**
- Con la interfaz en español, sinopsis y reseñas se ven en inglés con el aviso de §19.3, y todo lo demás funciona.
- **El frontend acepta las dos formas de `GET /api/genres`**: strings (la etiqueta es el valor) o pares `{ value, label }`. Cuando el backend implemente el contrato, se quita la forma vieja.
- Cuando el backend implemente la traducción, el español se completa solo, sin cambios en el frontend.

### 19.5 Lo que el frontend necesita de otros servicios

Está escrito en el contrato, [05-apis.md](../../contratos/05-apis.md) §1.1, marcado como pendiente en el `backend` y el `llm-adapter`. Si difiere de este resumen, vale el contrato:

1. **Cookie `lang` opcional en todas las rutas de `/api`** (F25). Sin la cookie, los datos van como están guardados, en inglés. Con `lang=es`, los textos traducibles van en español, si se pueden traducir. Otro valor se trata como inglés, sin error. Las respuestas que cambian según la cookie deberían llevar `Vary: Cookie`.
2. **Géneros (F26).** `GET /api/genres` devuelve pares `{ "items": [ { "value": "Sci-Fi", "label": "Ciencia ficción" } ] }`, con la etiqueta en el idioma pedido. El filtro sigue usando el valor (`GET /api/movies?genre=Sci-Fi`), y `genres` de `MovieSummary` y `MovieDetail` sigue trayendo valores.
3. **Qué se traduce** (RF-LLM-01): `plot` y `fullplot` de `MovieDetail`, `comment` de `PublicReview` y las etiquetas de los géneros. **Qué no:** identificadores; títulos y nombres propios (`title`, `cast`, `directors`, `writers`, `user_name`); valores de vocabulario cerrado (el frontend traduce sus etiquetas, §18.5); y los datos de auditoría (`before`, `after`, `justification`), que son evidencia (F28).
4. **`Content-Language`** en las respuestas que traen texto libre traducible: `es` si todos esos textos están en español, `es, en` si algunos quedaron en el original porque no se pudieron traducir, y `en` si ninguno está en español.
5. **Una lectura nunca falla por la traducción.** Si el LLM no responde a tiempo, el backend devuelve lo que ya tenía traducido y el resto en el original (`es, en`), o todo el original con `Content-Language: en` si no tenía nada.
6. **Las traducciones se guardan**, por documento, campo e idioma: el proxy de nginx corta a los 30 s (`proxy_read_timeout`) y un modelo local tarda segundos por texto.

| # | Escenario | Entonces |
|---|---|---|
| B1 | Recorrer todas las pantallas en español | Todos los pedidos llevan la cookie `lang=es` y ninguno lleva `lang` en la query. En inglés, ninguno la lleva. Elegir inglés borra la cookie. |
| B2 | Publicar una reseña en español | `POST /api/movies/{id}/reviews` (sin query) con la cookie `lang=es` y el mismo cuerpo de R3. |
| B3 | En una ficha en inglés, cambiar a español y volver | La ficha y las reseñas se piden con la cookie `lang=es`. Al volver, el inglés se ve enseguida, desde la caché. |
| B4 | Ficha en español contra el backend actual | Sinopsis y reseñas en inglés, con "Se muestra en inglés…". |
| B5 | Ficha en español con `Content-Language: es` | Sinopsis y reseñas como vienen, con "Traducido con IA". |
| B6 | Buscar "matrix" en español | Mismos resultados que en inglés: los títulos no se traducen. |
| B7 | Con la cookie `lang=es`, abrir `/?q=matrix&lang=en` | Interfaz en español y un solo pedido `GET /api/movies` con `q=matrix`, sin `lang` en la query y con la cookie `lang=es`. |
| B8 | Nivel 4: cada ruta de 05 §1 con la cookie `lang=es` | Responde con la misma forma que sin la cookie. Para `/api/genres`, cualquiera de las dos formas de §19.4. |
| B9 | `GET /api/genres` devuelve strings (backend actual) | El filtro funciona; las etiquetas son los valores. |
| B10 | `GET /api/genres` devuelve pares | Se muestran las etiquetas, se filtra por el valor y un `genre` de la URL que no es un valor de la lista se ignora (C5). |
| B11 | Ficha y reseñas en español con `Content-Language: es, en` | Sinopsis y reseñas como vienen, cada una con "Traducido con IA" y "Algunos textos se muestran en inglés…", sin "Se muestra en inglés: la traducción no está disponible…". |

---

## 20. Diseño visual

El rediseño es de la interfaz, no del comportamiento: estados del sistema, desbloqueo, validaciones, errores, URL del catálogo y de `/audit` y usuario activo son los de §5 a §12. El detalle completo (wireframes de cada pantalla, la revisión contra lo genérico y los tamaños de la escala) está en el [cambio 01, §5](cambios/01-idiomas-y-rediseno/spec.md); acá va el resumen.

### 20.1 Brief

- **Qué es:** un catálogo de películas para descubrir, leer reseñas, calificar y recibir recomendaciones. No hay video.
- **Para quién:** quien explora películas y elige un usuario simulado, y los docentes que evalúan el cold start, las recomendaciones y `/audit`.
- **Pedido:** estética de servicio de streaming profesional, limpia. La interfaz oscura y la película como protagonista quedan fijadas por el pedido. **No se copia la identidad de ningún servicio real**: ni nombre, ni logo, ni colores, ni tipografía.

### 20.2 Dirección: "la sala se apaga"

En un cine, la sala se oscurece y la única luz es la pantalla. La interfaz hace lo mismo: es oscura, cálida y callada, y **la luz la ponen los posters**.

1. **El poster ilumina la sala.** En la destacada del inicio y en la cabecera de la ficha, el poster se ve nítido y, detrás, el mismo poster ampliado y muy desenfocado, que se funde con el fondo. Ningún otro lugar lleva degradados ni fondos decorativos.
2. **Tipografía de cartelera.** Los títulos de películas van estrechos y de peso alto, como en un afiche. Todo lo demás va en ancho normal.
3. **Lo que hace la IA se ve en azul proyector:** "Nota inferida por IA", "Traducido con IA" y el origen LLM en `/audit`. Es el único uso de ese color.
4. **La estructura informa.** Bordes, etiquetas y separadores aparecen solo si dicen algo. Las tarjetas no tienen caja: el poster es la tarjeta. La tarjeta muestra poster, título, año y rating, sin géneros (F33).
5. **Nada promete lo que no hay.** Las acciones dicen lo que hacen ("Ver ficha", "Calificar").
6. **Movimiento con motivo.** El único momento orquestado es el resplandor de la destacada, que aparece cuando el poster termina de cargar. El resto del movimiento responde a acciones del usuario.

### 20.3 Tokens (F29, F30)

| Token | Hex | Uso |
|---|---|---|
| `sala` | `#15110E` | Fondo. Negro cálido. |
| `butaca` | `#221C18` | Superficies: paneles, menús, campos. Un segundo nivel, `#2D2520`, para *hover* y elementos activos. |
| `pantalla` | `#F4EEE6` | Texto principal. |
| `humo` | `#B3A89C` | Texto secundario. Contraste AA sobre `sala` y `butaca`. |
| `marquesina` | `#F2B33D` | Acento: acción principal, foco, elemento activo y estrellas. El texto sobre este color va en `sala`. |
| `proyector` | `#8FB3FF` | Solo lo que hace la IA. |
| `alerta` / `bien` | `#F28B7D` / `#7DD3A8` | Errores y confirmaciones. |

**Tipografía:** una sola familia, **Archivo** variable (ejes de peso y de ancho), servida desde el mismo origen: el subconjunto latino pesa unos 90 KB en woff2, tiene licencia OFL y se usa con `font-display: swap` (F30). Se usa con dos voces:
- **Cartelera:** títulos de películas y de sección, estrechos (ancho 62–75) y de peso alto (700–800).
- **Lectura:** el resto, en ancho normal (100), de peso 400 a 600.

La escala es la de Bringhurst, en px: 12, 14, 16, 18, 21, 24, 36, 48 y 72. El título de la destacada y de la ficha va a 36 px en móvil y a 48 y 72 px desde 1.280 px; la sinopsis a 18 px; el cuerpo y las reseñas a 16 px. Las cifras van con números tabulares.

**Espacio, formas y profundidad:**
- Márgenes laterales: `clamp(16px, 4vw, 64px)`. El contenido se alinea a la izquierda.
- Radios según jerarquía: posters 4 px, botones y campos 8 px, paneles y menús 12 px, géneros en forma de píldora.
- La profundidad se marca con los escalones de tono, no con sombras; la única sombra es la del poster de la destacada y de la ficha.
- **Foco:** anillo de 2 px en `marquesina` con 2 px de separación, en todo elemento interactivo. *Hover* en tarjetas: el mismo anillo.
- **Movimiento:** con `prefers-reduced-motion`, el resplandor aparece sin transición y las filas se desplazan sin animación.

### 20.4 Pantallas

**Encabezado** (todas las pantallas). Es fijo arriba. Sobre la destacada y la cabecera de la ficha es transparente, con un degradado oscuro para que se lea; al desplazarse, o en pantallas sin poster de fondo, pasa a `sala` sólido. Tiene el nombre de la aplicación, "Inicio", "Mis reseñas" (con usuario elegido), la búsqueda, el selector de idioma (§18.2) y el botón del usuario.
- **Búsqueda (F32):** está en todas las pantallas. Escribir lleva a los resultados del catálogo (`/?q=matrix`) con la misma espera de 300 ms, y el foco sigue en el campo. En móvil, la lupa abre el campo a todo el ancho.
- **Usuario:** un botón con las iniciales y el nombre (en móvil, solo las iniciales) que abre el selector de §6. Sin usuario, dice "Elegir usuario".

**Inicio sin búsqueda ni filtro, página 1** (F31), de arriba abajo:
1. **Destacada**, que es la primera película de "Recomendadas para vos" (personalizadas o populares). Muestra poster, título, año, duración, rating y hasta tres géneros; el motivo ("Elegida para Ana según sus reseñas", o "Popular en DCIC-Flix26" con `popular_fallback`); las tres primeras líneas de la sinopsis; y "Ver ficha" y "Calificar". "Calificar" abre la ficha con el foco en el formulario. Para la sinopsis y la duración se pide la ficha de esa película, que queda en caché para cuando se abra.
2. **Sin destacada:** si no hay usuario, si las recomendaciones no están habilitadas, si están cargando o si fallaron, la cabecera es una **bienvenida** con una frase sobre qué se puede hacer y la acción que corresponda ("Elegir usuario", o el motivo de espera según el estado, §10). El fondo es un mosaico tenue con los posters de la primera página del catálogo.
3. **"Recomendadas para vos"**, como fila (`Row`) que empieza en la segunda recomendada. La sección va dentro del marco de la bienvenida, y su aviso es el único que dice "Elegir usuario" o el motivo de espera: no se repite (J1).
4. **"Explorar por género"** (`GenreRail`): fila de enlaces a `?genre=X` con las etiquetas de §18.5, "Todos" primero y el actual marcado con `aria-current`.
5. **"Todo el catálogo, de la A a la Z"**: grilla de 2 a 8 columnas (F34) y paginación.

Las filas son listas que se recorren con el teclado: el tabulador pasa por cada tarjeta. En escritorio tienen flechas, que son botones reales y desplazan un ancho visible; se ocultan si no hay más para ver. En pantallas táctiles se desliza.

**Inicio con búsqueda, género o página > 1:** sin destacada ni recomendaciones (F14). El título dice lo que se ve, con la etiqueta del género: "Resultados para «matrix»", "Ciencia ficción" o "Ciencia ficción: resultados para «matrix»". Debajo, la fila de géneros y la grilla.

**Ficha.** Cabecera con el poster de fondo desenfocado (`Billboard`), poster nítido, título, año, duración, clasificación, rating, géneros como enlaces, sinopsis con "Leer sinopsis completa", el aviso de idioma del contenido, directores, reparto y el botón "Calificar". Debajo, las reseñas de la comunidad junto al formulario ("Tu reseña"), "Más como esta" y, al final, "Detalles" (guion, países, idiomas y estreno). Sin poster, la cabecera es `butaca` lisa con el poster genérico (C8). En móvil, todo va en una columna y el formulario va después de las reseñas.

**Reseñas del usuario** (`/users/:userId`). Una cabecera con las iniciales, el nombre, la cantidad de reseñas y la etiqueta "Usuario activo" si corresponde. Cada reseña muestra la miniatura del poster, el título, las estrellas, la fecha y el comentario.

**`/audit`.** Herramienta interna: mismos tokens, más densa y sin cabecera con poster. Las barras del resumen van en `humo` y la fila filtrada en `marquesina`; el origen LLM va en `proyector`; la tabla usa números tabulares y filas alternadas en `butaca`. Categoría y acción van como dos elementos, sin "·", con el nombre accesible "Película duplicada, fusionado: N registros"; `font-mono` solo en el JSON de antes y después (J4).

**Estados vacíos, de error y de carga:** sin ilustraciones. Una oración que dice qué pasó y la acción que lo resuelve. La carga usa esqueletos con la forma final, con un pulso suave que se apaga con `prefers-reduced-motion`.

### 20.5 Componentes

- **Se mantienen** (rehechos sobre los tokens nuevos, sin cambiar su comportamiento): `Header`, `UserSelector`, `MovieCard`, `MovieGrid`, `Pagination`, `Stars`, `ReviewItem`, `StatusBanner`, avisos, `ErrorState` y `EmptyState`.
- **Nuevos:** `Billboard` (cabecera con poster y resplandor, compartida por la destacada y la ficha), `Row` (fila horizontal con flechas), `GenreRail`, `LanguageSwitch`, `HeaderSearch` y `ContentLanguageNotice`.

| # | Escenario | Entonces |
|---|---|---|
| V1 | Inicio con `indexed`, usuario elegido y `strategy: "personalized"` | Destacada con la primera recomendada: título, datos, motivo, sinopsis, "Ver ficha" y "Calificar". La fila empieza en la segunda. |
| V2 | Inicio sin usuario | Bienvenida con "Elegir usuario", que abre el selector; no se pide ninguna ficha para la destacada. |
| V3 | Inicio con `curation_finished` | Bienvenida con el motivo de espera de las recomendaciones (M3). |
| V4 | Inicio con `?q=matrix` | Sin destacada ni recomendaciones, con el título "Resultados para «matrix»". |
| V5 | "Calificar" en la destacada | Abre la ficha con el foco en el formulario de reseña. |
| V6 | Fila con más películas que las visibles, usando el teclado | Las flechas desplazan un ancho y el tabulador recorre todas las tarjetas. Sin más para ver, la flecha de ese lado no está. |
| V7 | Escribir "matrix" en el buscador desde una ficha | A los 300 ms se pasa a `/?q=matrix` y el foco sigue en el campo. |
| V8 | Ficha de una película con `poster: null` | La cabecera se ve lisa, con el poster genérico y sin imagen rota. |
| V9 | `prefers-reduced-motion: reduce` | Sin transición del resplandor y sin desplazamiento animado. |
| V10 | 360 px de ancho, en todas las pantallas | No hay desplazamiento horizontal de la página; las filas se deslizan. |
| V11 | Revisión visual (§14) | Se cumple la lista de la revisión en los anchos y pantallas indicados. |
