# `frontend` — Cambio 01: interfaz en dos idiomas y rediseño visual

**Estado:** implementada el 2026-12-06 (T15–T21; T22 parcial, ver [tasks.md](tasks.md)) e incorporada a [spec.md](../../spec.md) el 2026-12-06. Este documento queda como historial: vale lo que dice `spec.md`. Las decisiones F21, F26, F27 y F31 las tomó el usuario (§12). Lo que se resolvió al implementar está en la §14.

**Cómo se lee.** Este documento describe **solo lo que cambia** respecto de [spec.md](../../spec.md), que está implementada. Todo lo que no se menciona acá sigue igual, incluidos sus casos (N, E, U, C, D, R, M, A) y sus tests. Los casos nuevos usan las letras L (idioma de la interfaz), B (idioma de los datos) y V (diseño visual). Las decisiones siguen la numeración de la base, a partir de F20. Cuando el cambio esté implementado, se incorpora a `spec.md` y esta carpeta queda como historial.

| Fuente | Qué toma este cambio |
|---|---|
| [ENUNCIADO](../../../docs/ENUNCIADO_PROYECTO_FINAL_TADW_2026.md) §8 y rúbrica | Traducción multilingüe deseable; el criterio "Frontend, UX y funciones LLM" pide una interfaz pulida y funciones con LLM. |
| [REQUERIMIENTOS_FUNCIONALES.md](../../../docs/REQUERIMIENTOS_FUNCIONALES.md) RF-LLM-01 | Traducir sinopsis y reseñas, conservando títulos y nombres propios. |
| [DECISIONES_ARQUITECTURA.md](../../../docs/DECISIONES_ARQUITECTURA.md) | Las funciones LLM se agregan como endpoints del `llm-adapter` que llama el `backend`. |
| [05-apis.md](../../../docs/contratos/05-apis.md) §1 y [03-convenciones.md](../../../docs/contratos/03-convenciones.md) §4 | API pública y validación de parámetros. |
| Código del backend (`backend/internal/httpapi`) y el sistema levantado | Hoy el backend ignora un parámetro `lang` desconocido y responde `200` en inglés (comprobado en todas las rutas el 2026-12-06); tampoco lee cookies. `GET /api/genres` devuelve strings. El catálogo sin búsqueda viene en orden alfabético: la primera página empieza con "!Women Art Revolution" y "$". |

---

## 1. Qué cambia y por qué

1. **La interfaz se puede usar en inglés o en español.** El idioma se elige con el selector y se guarda en la cookie `lang`: sin cookie, inglés; con `lang=es`, español. Cada componente sigue siendo uno solo: sus textos vienen en los dos idiomas, y el comportamiento no se duplica.
2. **Los datos se piden en el idioma de la interfaz.** Con la interfaz en español, todos los pedidos al backend llevan la cookie `lang=es`; en inglés no la llevan. El backend la lee, traduce si puede y responde `Content-Language` con el idioma en que mandó el contenido. Así el backend puede devolver traducidos con el LLM las sinopsis, las reseñas (RF-LLM-01) y las etiquetas de los géneros. Eso cubre la mitad "funciones LLM" del criterio de la rúbrica que la base dejaba fuera (F10).
3. **La interfaz se rediseña con la estética de un servicio de streaming.** Hay una película destacada, filas horizontales, una ficha con el poster como fondo y búsqueda en el encabezado. La identidad visual es propia (§5).

El comportamiento de la base no cambia: estados del sistema, desbloqueo, validaciones, errores, URL del catálogo y de `/audit`, usuario activo. Lo que cambia es cómo se ve y en qué idioma se muestra.

## 2. Alcance

**Incluye:** idioma de la interfaz (§3), la cookie del idioma en los pedidos y aviso del idioma del contenido (§4), rediseño de todas las pantallas (§5), y una propuesta de contrato para el backend (§9).

**No incluye:**
- La traducción en sí. La hacen el `backend` y el `llm-adapter`, que la implementan en sus propias specs. Este cambio funciona igual mientras no exista (§4.4).
- El chat cinéfilo (RF-LLM-02).
- Más de dos idiomas. La estructura los admite (§3.3), pero no se agregan.
- Recordar el idioma elegido o detectarlo del navegador (F22).
- Un botón "Ver original" en los textos traducidos.
- Renderizado en el servidor, SEO, `hreflang`.

---

## 3. Idioma de la interfaz

### 3.1 El idioma se guarda en una cookie (F21)

Cambió el 2026-12-06: antes el idioma iba en la URL (`?lang=es`) y la cookie solo se usaba para los pedidos.

- **La cookie `lang` es la única fuente del idioma** (F22). Con `lang=es`, español. Sin la cookie, o con cualquier otro valor, inglés. No se mira el idioma del navegador.
- **La URL no lleva el idioma.** Cada pantalla tiene una sola URL, igual en los dos idiomas: `/`, `/movies/:movieId`, `/users/:userId`, `/audit`. Un `lang` en la query de la URL se ignora.
- **La cookie la escribe solo el selector de idioma** (§3.2): `lang=es; Path=/; Max-Age=31536000; SameSite=Strict` (un año), o se borra al elegir inglés. Es la misma cookie que viaja al backend (§4.1).
- **Todas las pestañas comparten el idioma.** Una pestaña que vuelve a primer plano relee la cookie y, si cambió, pasa al idioma nuevo.
- nginx no cambia.
- `<html lang>` vale `en` o `es` según el idioma. El título de la pestaña mantiene la forma de la base ("<título> · DCIC-Flix26") en los dos idiomas.

### 3.2 Selector de idioma

- Está en el encabezado, en todas las pantallas: dos botones, "English" y "Español", cada uno en su propio idioma, con el actual marcado (`aria-pressed`). El grupo se llama "Language" o "Idioma".
- **Cambiar de idioma no navega:** escribe la cookie y la interfaz cambia en el lugar. Se conservan la URL, la posición en la página, la página de reseñas de la ficha y lo escrito en el formulario de reseña y en el buscador. No se agrega una entrada al historial.
- **El estado de la sesión no se toca.** El estado más alto visto (F19), el usuario activo y los avisos se conservan, y los avisos de desbloqueo no se repiten.

### 3.3 Textos de la interfaz: un componente, dos idiomas (F23)

Son textos de la interfaz todos los que no vienen del backend:
- etiquetas y botones;
- avisos y errores;
- estados vacíos;
- textos para lectores de pantalla (`aria-label`, textos ocultos);
- `placeholder`;
- títulos de pestaña;
- etiquetas de vocabulario cerrado (§3.5).

**Requisitos:**
- **Un solo componente por pieza de interfaz.** El componente no sabe en qué idioma está: pide sus textos y los usa. No hay `if (idioma === "es")` en los componentes, ni dos versiones de un componente.
- **Cada texto tiene sus dos versiones juntas**, en un módulo de mensajes al lado del componente o de la pantalla que lo usa. Así se ven y se revisan una al lado de la otra, y borrar un componente borra sus textos.
- **No compila si a un texto le falta un idioma.** La verificación de tipos (`npm run typecheck`) falla.
- **Oraciones completas por idioma.** No se arman oraciones pegando fragmentos traducidos, porque el orden de las palabras cambia entre idiomas. Los textos con datos ("Página 2 de 798", "Elegidas para Ana") reciben los datos como parámetros, y los plurales se resuelven dentro de cada idioma.
- **No queda texto visible escrito directo en un componente.** Lo verifica un chequeo automático (§8).
- **Español con voseo**, como la base. Inglés estadounidense, en oraciones con mayúscula inicial y voz activa.

### 3.4 Formatos según el idioma (F24)

| Dato | Inglés (`en-US`) | Español (`es-AR`) |
|---|---|---|
| `released` (UTC, F15) | October 1, 2002 | 1 de octubre de 2002 |
| Fecha de reseña (hora local) | Oct 1, 2002 | 1 oct 2002 |
| Fecha y hora de auditoría (hora local) | Dec 6, 2026, 3:17 AM | 6 dic 2026, 03:17 |
| `runtime` 90 | 1h 30m | 1 h 30 min |
| `imdb.rating` 6.5 | 6.5 | 6,5 |
| Cantidades | 14,245 | 14.245 |

Las zonas horarias siguen las reglas de la base (F15, Q4). El formato exacto de las fechas es el de `Intl` para cada idioma, así que los ejemplos son orientativos. **Los dos idiomas usan las mismas opciones de `Intl`**: para la fecha y hora de auditoría, fecha media y hora corta, así que el español deja el formato numérico de la base, `6/12/26, 3:17:44 a. m.` (resuelto en T15).

### 3.5 Vocabulario cerrado

Son valores que vienen de la base pero pertenecen a un catálogo fijo del contrato. **El valor no se traduce: se traduce su etiqueta.** El valor original es el que va en la URL y en los pedidos.

**Géneros: las etiquetas las da el backend (F26).**
- La lista de `GET /api/genres` trae cada género con su valor y su etiqueta en el idioma pedido (§9.2), por ejemplo `{ "value": "Sci-Fi", "label": "Ciencia ficción" }`.
- **El frontend muestra siempre la etiqueta de esa lista**, en todos los lugares donde aparece un género: la fila de géneros, la destacada, la ficha y el título de los resultados.
- **El valor va en la URL y en los pedidos** (`genre=Sci-Fi`), así un enlace con filtro funciona en los dos idiomas. En las vistas de películas, `genres` también trae valores: la etiqueta sale de la lista.
- Un valor que no está en la lista se muestra tal cual. Mientras la lista no llegó, también se muestra el valor.
- La lista se pide una vez por idioma y por sesión, igual que en la base. El género de la URL se valida contra los valores.

**El resto del vocabulario cerrado lo traduce el frontend:**

| Vocabulario | Dónde | Etiquetas |
|---|---|---|
| `category` y `action` de auditoría | `/audit` | Las de la base §11 en español; en inglés, las equivalentes ("Duplicate movie", "Merged"). |
| `type` | Ficha | `series`: "Series" / "Serie". |
| `state` del sistema | Banda y motivos | Los textos de la base §5, en los dos idiomas. |
| `source` | `/audit` | `rule`: "Rule" / "Regla". `llm`: "LLM" en los dos idiomas, porque `/audit` es una herramienta interna y el enunciado usa ese término (resuelto en T15). |
| `rating_source` | Reseñas | `llm`: la etiqueta "Rating inferred by AI" / "Nota inferida por IA" del glosario. |

Un valor desconocido se muestra tal cual vino, como en la base. `rated` (`PG-13`, `NOT RATED`) es un código de clasificación: se muestra tal cual en los dos idiomas.

### 3.6 Glosario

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
| L7 | Abrir `/movies/{id}?lang=es` sin la cookie | Interfaz en inglés: el `lang` de la URL se ignora. |
| L8 | Abrir `/inventada` en inglés y en español | "Page not found" o "Página no encontrada", respectivamente. |
| L9 | Con el estado `indexed` ya visto y un usuario elegido, cambiar de idioma | No aparece la banda ni los avisos de desbloqueo, y el usuario sigue elegido. |
| L10 | Los datos de la tabla de la §3.4 | Se ven con el formato de cada idioma. |
| L11 | En español y con `GET /api/genres` con pares en español, filtrar por "Ciencia ficción" | La URL y el pedido llevan `genre=Sci-Fi`. La fila de géneros, el título de los resultados y la ficha dicen "Ciencia ficción". |
| L12 | `/audit` en inglés y en español | Etiquetas de categoría, acción y origen en cada idioma; un código desconocido se ve tal cual. |
| L13 | Un texto agregado en un solo idioma | `npm run typecheck` falla. |
| L14 | Cada pantalla, en los dos idiomas | No aparece texto de la interfaz en el otro idioma. |
| L15 | Con la cookie `lang=fr` | Interfaz en inglés. |
| L16 | Elegir "Español" en una pestaña y volver a otra abierta en inglés | Al volver a primer plano, la otra pestaña pasa a español. |

---

## 4. Idioma de los datos

### 4.1 Qué manda el frontend (F25)

El idioma viaja en la misma cookie que guarda la elección del usuario (§3.1), no en la query.

- **Interfaz en español:** todos los pedidos a `/api` llevan la cookie `lang=es`, porque el navegador la manda sola al mismo origen: `GET` y `POST`, `/api/status`, `/api/users` y `/api/audit/*`. La URL y el cuerpo no llevan el idioma.
- **Interfaz en inglés:** no hay cookie, así que ningún pedido la lleva.
- **El cliente de la API no escribe la cookie:** la escribe solo el selector. Así una pestaña vieja no puede pisar la elección hecha en otra.
- **Fuera del navegador** (los tests corren en Node, donde `fetch` no manda las cookies del documento), el cliente manda el mismo valor en el encabezado `Cookie`, según el idioma de la interfaz. El navegador descarta ese encabezado, que es de los prohibidos.
- **El backend la lee, traduce si puede y responde `Content-Language`** (§4.3, §9). nginx pasa los dos encabezados sin cambios (N10).
- La query al backend se arma con valores ya leídos (base §7) y nunca lleva `lang`.

### 4.2 Cambio de idioma y caché

- Las respuestas se guardan en caché **por idioma**. Al cambiar de idioma se piden los datos en el idioma nuevo: mientras llegan, se ve lo que había, atenuado, como al cambiar de página (base §7).
- Al volver a un idioma ya visto, se muestra enseguida lo que estaba en caché y se actualiza en segundo plano (Q3).
- **El estado del sistema no depende del idioma.** El estado más alto visto en la sesión (F19) es uno solo para los dos idiomas.

### 4.3 Aviso del idioma del contenido (F27)

Traducir con un modelo local puede fallar o tardar. Por ejemplo, durante el cold start el `llm-adapter` está ocupado infiriendo notas. Por eso la interfaz tiene que decir la verdad sobre en qué idioma está cada texto.

- **El frontend lee el encabezado `Content-Language` de la respuesta**: es la propuesta de contrato de la §9. Lo mira solo en las respuestas que traen texto libre traducible:
  - la ficha (`plot`, `fullplot`);
  - las reseñas de la ficha;
  - las reseñas del usuario.

  Los géneros no llevan aviso: son etiquetas cortas y su falta de traducción se nota sola.
- **Interfaz en español y `Content-Language: es`:** junto a la sinopsis, y arriba de la lista de reseñas, una etiqueta discreta "Traducido con IA", con el color de la IA (§5.3).
- **Interfaz en español y `Content-Language` ausente o distinto de `es`:** en el mismo lugar, "Se muestra en inglés: la traducción no está disponible en este momento." No es un error y no bloquea nada.
- **Interfaz en inglés:** no hay aviso.

### 4.4 Con el backend actual

Hoy el backend no lee la cookie, no manda `Content-Language` y `GET /api/genres` devuelve strings. **El frontend no espera al backend para salir:**
- Con la interfaz en español, sinopsis y reseñas se ven en inglés con el aviso de la §4.3, y todo lo demás funciona.
- **El frontend acepta las dos formas de `GET /api/genres`**: strings (la etiqueta es el valor) o pares `{ value, label }`. Cuando el contrato se actualice y el backend lo implemente, se quita la forma vieja.
- Cuando el backend implemente la traducción, el español se completa solo, sin cambios en el frontend.

| # | Escenario | Entonces |
|---|---|---|
| B1 | Recorrer todas las pantallas en español | Todos los pedidos llevan la cookie `lang=es` y ninguno lleva `lang` en la query. En inglés, ninguno la lleva. Elegir inglés borra la cookie. |
| B2 | Publicar una reseña en español | `POST /api/movies/{id}/reviews` (sin query) con la cookie `lang=es` y el mismo cuerpo de R3. |
| B3 | En una ficha en inglés, cambiar a español y volver | La ficha y las reseñas se piden con la cookie `lang=es`. Al volver, el inglés se ve enseguida, desde la caché. |
| B4 | Ficha en español contra el backend actual | Sinopsis y reseñas en inglés, con "Se muestra en inglés…". |
| B5 | Ficha en español con `Content-Language: es` | Sinopsis y reseñas como vienen, con "Traducido con IA". |
| B6 | Buscar "matrix" en español | Mismos resultados que en inglés: los títulos no se traducen. |
| B7 | Con la cookie `lang=es`, abrir `/?q=matrix&lang=en` | Interfaz en español y un solo pedido `GET /api/movies` con `q=matrix`, sin `lang` en la query y con la cookie `lang=es`. |
| B8 | Nivel 4: cada ruta de 05 §1 con la cookie `lang=es` | Responde con la misma forma que sin la cookie. Para `/api/genres`, cualquiera de las dos formas de la §4.4. |
| B9 | `GET /api/genres` devuelve strings (backend actual) | El filtro funciona; las etiquetas son los valores. |
| B10 | `GET /api/genres` devuelve pares | Se muestran las etiquetas, se filtra por el valor y un `genre` de la URL que no es un valor de la lista se ignora (C5). |

---

## 5. Rediseño visual

### 5.1 Brief

- **Qué es:** un catálogo de películas para descubrir, leer reseñas, calificar y recibir recomendaciones. No hay video.
- **Para quién:**
  - quien explora películas y elige un usuario simulado;
  - los docentes que evalúan el cold start, las recomendaciones y `/audit`.
- **Trabajo principal:** encontrar una película que dé ganas de ver, entender de qué se trata y qué opinan los demás, y calificarla.
- **Pedido:** estética de servicio de streaming profesional, limpia. La interfaz oscura y la película como protagonista quedan fijadas por el pedido. **No se copia la identidad de ningún servicio real**, ni su nombre, logo, colores o tipografía.

### 5.2 Dirección: "la sala se apaga"

En un cine, la sala se oscurece y la única luz es la pantalla. La interfaz hace lo mismo: es oscura, cálida y callada, y **la luz la ponen los posters**.

**Principios:**
1. **El poster ilumina la sala.** Es el único gesto memorable. En la destacada del inicio y en la cabecera de la ficha, el poster se ve nítido y, detrás, el mismo poster ampliado y muy desenfocado, que se funde con el fondo. Ningún otro lugar lleva degradados ni fondos decorativos.
2. **Tipografía de cartelera.** Los títulos de películas van estrechos y de peso alto, como en un afiche. Todo lo demás va en ancho normal y sin estridencias.
3. **Lo que hace la IA se ve en azul proyector:**
   - "Nota inferida por IA";
   - "Traducido con IA";
   - el origen LLM en `/audit`.
   Es el único uso de ese color, así que reconocerlo es aprender algo del sistema.
4. **La estructura informa.** Bordes, etiquetas y separadores aparecen solo si dicen algo. Las tarjetas no tienen caja: el poster es la tarjeta.
5. **Nada promete lo que no hay.** Las acciones dicen lo que hacen ("Ver ficha", "Calificar").
6. **Movimiento con motivo.** Hay un solo momento orquestado: al cargar la destacada, el resplandor aparece cuando el poster termina de cargar, como una pantalla que se enciende. El resto del movimiento responde a acciones del usuario: abrir un menú, desplazar una fila, expandir un registro, confirmar un envío.

### 5.3 Tokens (F29, F30)

**Color.** Seis colores base con nombre propio, más dos de estado:

| Token | Hex | Uso |
|---|---|---|
| `sala` | `#15110E` | Fondo. Negro cálido, como el terciopelo de una sala. |
| `butaca` | `#221C18` | Superficies: paneles, menús, campos. Un segundo nivel, `#2D2520`, para *hover* y elementos activos. |
| `pantalla` | `#F4EEE6` | Texto principal. |
| `humo` | `#B3A89C` | Texto secundario. Contraste AA sobre `sala` y `butaca`. |
| `marquesina` | `#F2B33D` | Acento: acción principal, foco, elemento activo y estrellas. Es la luz de las marquesinas de cine. El texto sobre este color va en `sala`. |
| `proyector` | `#8FB3FF` | Solo lo que hace la IA (principio 3). |
| `alerta` / `bien` | `#F28B7D` / `#7DD3A8` | Errores y confirmaciones. |

**Tipografía:**
- Una sola familia: **Archivo** variable, con ejes de peso y de ancho. Se sirve desde el mismo origen: el subconjunto latino pesa unos 90 KB en woff2 y tiene licencia OFL. Se usa `font-display: swap`.
- La familia es una sola, pero se usa con dos voces:
  - **Cartelera:** títulos de películas y de sección, estrechos (ancho 62–75) y de peso alto (700–800).
  - **Lectura:** el resto, en ancho normal (100), de peso 400 a 600.
- Escala clásica de Bringhurst, en px: 12, 14, 16, 18, 21, 24, 36, 48 y 72.

| Rol | Tamaño | Voz |
|---|---|---|
| Título de la destacada y de la ficha | 36 (móvil), 48 y 72 (≥ 1280 px); interlineado 0,95; `text-wrap: balance` | Cartelera, 800 |
| Título de sección | 24 | Cartelera, 700 |
| Sinopsis | 18, interlineado 1,6, máximo 65 caracteres por línea | Lectura, 400 |
| Cuerpo y reseñas | 16, interlineado 1,55, máximo 70 caracteres por línea | Lectura, 400 |
| Título de tarjeta | 14 (móvil) y 16 | Lectura, 600 |
| Datos secundarios | 14; 12 solo en etiquetas | Lectura, 500 |

Las cifras de ratings, cantidades, fechas y la auditoría van con números tabulares. No hay etiquetas en mayúsculas. Los códigos `rated` vienen así de la base y se muestran tal cual.

**Espacio, formas y profundidad:**
- **Márgenes laterales:** `clamp(16px, 4vw, 64px)`. El contenido se alinea a la izquierda, como en los servicios de streaming. Entre secciones hay de 48 a 64 px.
- **Radios según jerarquía, no uno para todo:**
  - posters: 4 px, como un afiche impreso;
  - botones y campos: 8 px;
  - paneles y menús: 12 px;
  - géneros: forma de píldora, porque son filtros.
- **Profundidad:** se marca con los escalones de tono (`sala`, `butaca`, `#2D2520`), no con sombras. La única sombra es la del poster de la destacada y de la ficha.
- **Foco:** anillo de 2 px en `marquesina` con 2 px de separación, en todo elemento interactivo. *Hover* en tarjetas: el mismo anillo, sin desplazamientos ni sombras.
- **Movimiento:** con `prefers-reduced-motion`, el resplandor aparece sin transición y las filas se desplazan sin animación.

### 5.4 Revisión contra lo genérico

El primer borrador repetía decisiones que cualquier página de este tipo tomaría. Esto es lo que se cambió:

| Primer borrador (y la base) | Problema | Ahora |
|---|---|---|
| Negro azulado `#0b0b10` con acento rojo-rosa `#e11d48` | Es la combinación de un servicio de streaming conocido, y el cliché de "fondo casi negro con un acento saturado". | Negro cálido `sala` y acento `marquesina`, que salen del cine: terciopelo y luces de marquesina. |
| Metadatos unidos con puntos medios ("2002 · Animación, Ciencia ficción") | Es un tic de plantilla. | Cada dato es un elemento propio, separados por espacio y diferenciados por peso o color. |
| Tarjetas que suben y proyectan sombra al pasar el mouse | Es la animación por defecto en toda grilla. | El anillo de foco también como *hover*: responde a la acción y no decora. |
| Etiquetas en mayúsculas espaciadas arriba de cada sección | No informan nada. | El título de la sección es la única etiqueta. |
| Una sans genérica para todo | No tiene personalidad de cine. | Archivo con su eje de ancho: estrecha para la cartelera, normal para leer. |
| Géneros en cada tarjeta | Ensucian la grilla. | La tarjeta muestra poster, título, año y rating (F33). Los géneros quedan en la fila de filtros, en la destacada y en la ficha. |

### 5.5 Pantallas

**Encabezado** (todas las pantallas). Es fijo arriba. Sobre la destacada y la cabecera de la ficha es transparente, con un degradado oscuro para que se lea. Al desplazarse, o en pantallas sin poster de fondo, pasa a `sala` sólido.

```text
┌───────────────────────────────────────────────────────────────────────────────┐
│ DCIC-Flix26   Inicio   Mis reseñas         [⌕ Buscar películas…]  ES ▾  (AR) Ana │
└───────────────────────────────────────────────────────────────────────────────┘
 Móvil (360 px):  DCIC-Flix26                           ⌕   ES   (AR)
```

- **Búsqueda (F32):** está en todas las pantallas. Escribir lleva a los resultados del catálogo (`/?q=matrix`) con la misma espera de 300 ms de la base, y el foco sigue en el campo. En móvil, la lupa abre el campo a todo el ancho.
- **Usuario:** un botón con las iniciales y el nombre (en móvil, solo las iniciales) que abre el selector de la base §6. Sin usuario, dice "Elegir usuario".

**Inicio sin búsqueda ni filtro, página 1** (F31):

```text
┌───────────────────────────────────────────────────────────────────────────────┐
│ [encabezado transparente]                                                     │
│   ░░░ fondo: el poster de la destacada, ampliado y desenfocado ░░░░░░░░░░░░░░ │
│   ┌─────────┐                                                                 │
│   │         │   THE DARK KNIGHT              ← cartelera, 72 px              │
│   │ poster  │   2008   2h 32m   ★ 9.0   Action  Crime  Drama                  │
│   │   2:3   │   Elegida para Ana según sus reseñas                            │
│   │         │   When the menace known as the Joker wreaks havoc…  (3 líneas)  │
│   └─────────┘   [ Ver ficha ]   [ ☆ Calificar ]                               │
│ ─ el fondo se funde con la sala ───────────────────────────────────────────── │
│ Recomendadas para vos                                                ‹   ›    │
│ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯▯  ← fila horizontal, cortada en el borde derecho     │
│ Explorar por género                                                           │
│ (Todos) (Acción) (Aventura) (Animación) (Biografía) (Comedia) …  ← desliza    │
│ Todo el catálogo, de la A a la Z                                              │
│ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯                                                               │
│ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯                    ← grilla de 2 a 8 columnas (F34)           │
│ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯                                                               │
│                 ‹ Anterior     Página 1 de 798     Siguiente ›                │
└───────────────────────────────────────────────────────────────────────────────┘
```

- **La destacada es la primera película de "Recomendadas para vos"** (personalizadas o populares). Muestra:
  - poster, título, año, duración, rating y hasta tres géneros;
  - el motivo ("Elegida para Ana según sus reseñas", o "Popular en DCIC-Flix26" con `popular_fallback`);
  - las tres primeras líneas de la sinopsis;
  - "Ver ficha" y "Calificar". "Calificar" abre la ficha con el foco en el formulario.

  Para la sinopsis y la duración se pide la ficha de esa película (`GET /api/movies/{id}`), que queda en caché para cuando se abra.
- **Sin destacada:** si no hay usuario, si las recomendaciones no están habilitadas, si están cargando o si fallaron, la cabecera es una **bienvenida**. Tiene una frase sobre qué se puede hacer y la acción que corresponda: "Elegir usuario", o el motivo de espera según el estado (base §10). El fondo es un mosaico tenue con los posters de la primera página del catálogo, que ya están pedidos.
- **Las filas** son listas que se pueden recorrer con el teclado: el tabulador pasa por cada tarjeta. En escritorio tienen flechas, que son botones reales y desplazan un ancho visible; se ocultan si no hay más para ver. En pantallas táctiles se desliza. "Recomendadas para vos" mantiene todos sus estados de la base §10.
- **Explorar por género** es una fila de enlaces a `?genre=X`, con las etiquetas de la §3.5 y el actual marcado (`aria-current`). Reemplaza al `<select>` de la base.

**Inicio con búsqueda, género o página > 1:** sin destacada ni recomendaciones (F14). El título dice lo que se ve, con la etiqueta del género:
- "Resultados para «matrix»";
- "Ciencia ficción";
- "Ciencia ficción: resultados para «matrix»".

Debajo, la fila de géneros y la grilla. Los estados vacíos y fuera de rango son los de la base (C6, C7).

**Ficha:**

```text
┌───────────────────────────────────────────────────────────────────────────────┐
│ [encabezado transparente]  ░░ fondo: poster desenfocado ░░░░░░░░░░░░░░░░░░░░ │
│   ┌──────────┐  ARMITAGE: DUAL MATRIX                                         │
│   │          │  2002   1h 30m   NOT RATED                                     │
│   │  poster  │  ★ 6.5  767 IMDb votes                                         │
│   │   2:3    │  (Animation) (Sci-Fi) (Thriller)   ← enlaces al catálogo        │
│   │          │  Five years after the OAV series…   [Read full synopsis]       │
│   │          │  ◆ Traducido con IA   (solo en español; §4.3)                 │
│   └──────────┘  Directed by  Katsuhito Akiyama                                │
│                 Cast         Ryèka Yuzuki, Hikaru Hanada…                     │
│                 [ ☆ Rate it ]                                                 │
├───────────────────────────────────────────────────────────────────────────────┤
│ Community reviews  25                    [Refresh] │ Your review              │
│  (SR) Stella Rivera  ★★★★☆  Dec 6, 2026            │ ☆☆☆☆☆                    │
│  Comentario…                                       │ [comentario]   143/2000  │
│  ‹ Previous   1 of 3   Next ›                      │ [ Publish review ]       │
├───────────────────────────────────────────────────────────────────────────────┤
│ More like this                                                        ‹   ›   │
│ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯ ▯▯                                                      │
├───────────────────────────────────────────────────────────────────────────────┤
│ Details   Writers · Countries · Languages · Released   (lista de definiciones) │
└───────────────────────────────────────────────────────────────────────────────┘
```

- Se ven los mismos campos que en la base §8. Los principales van en la cabecera; guion, países, idiomas y estreno van en "Detalles", al final. Sin poster, la cabecera es `butaca` lisa con el poster genérico (C8), sin imagen rota.
- En móvil, todo va en una columna: poster centrado de unos 160 px, título, datos y botones a todo el ancho. El formulario va después de las reseñas.

**Reseñas del usuario** (`/users/:userId`). Una cabecera con las iniciales, el nombre, la cantidad de reseñas y la etiqueta "Usuario activo" si corresponde. Cada reseña muestra la miniatura del poster, el título (de la ficha que ya se pide, base §6.1), las estrellas, la fecha y el comentario.

**`/audit`.** Es una herramienta interna: mismos tokens, más densa y sin cabecera con poster.
- Las barras del resumen van en `humo`, y la fila filtrada en `marquesina`.
- El origen LLM va en `proyector`.
- La tabla usa números tabulares y filas alternadas en `butaca`.
- El comportamiento es el de la base §11.

**Estados vacíos, de error y de carga:**
- **Vacíos y error:** sin ilustraciones. Una oración que dice qué pasó, y la acción que lo resuelve.
- **Carga:** esqueletos con la forma final (poster 2:3, líneas de texto), con un pulso suave que se apaga con `prefers-reduced-motion`.

### 5.6 Componentes

Se rehacen sobre los tokens nuevos, sin cambiar su comportamiento:
- **Se mantienen:** `Header`, `UserSelector`, `MovieCard`, `MovieGrid`, `Pagination`, `Stars`, `ReviewItem`, `StatusBanner`, avisos y `ErrorState`/`EmptyState`.
- **Nuevos:**
  - `Billboard`, la cabecera con poster y resplandor que comparten la destacada y la ficha;
  - `Row`, la fila horizontal con flechas que reemplaza a `MovieRow`;
  - `GenreRail`;
  - `LanguageSwitch`;
  - `HeaderSearch`.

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
| V11 | Revisión visual (§8) | Se cumple la lista de la §8 en los anchos y pantallas indicados. |

---

## 6. Cambios a la spec base

| Base | Cambio |
|---|---|
| §4 Pantallas | El idioma sale de la cookie `lang` (§3.1); las rutas no cambian. El último párrafo pasa a decir que la interfaz está en inglés o en español según la URL (antes decía que estaba en español). Se agrega el selector de idioma al encabezado. |
| §6 Usuario activo | Mismo comportamiento. El selector se abre desde un botón con iniciales (§5.5). |
| §7 Catálogo | La búsqueda pasa al encabezado (F32) y el filtro de género pasa a la fila de géneros (§5.5). Las etiquetas de los géneros vienen de `GET /api/genres` (F26), y el `genre` de la URL se valida contra los valores de esa lista. La tarjeta deja de mostrar géneros (F33). La grilla va de 2 a 8 columnas (F34). C1–C9 se mantienen; C2 se escribe en el buscador del encabezado. |
| §8 Ficha | Mismos campos, en la cabecera y en "Detalles" (§5.5). Los géneros muestran la etiqueta de la lista (§3.5). D8 depende del idioma (L10). Se agrega el aviso de idioma del contenido (§4.3). |
| §9 Voto y reseña | Mismo comportamiento y textos en los dos idiomas. "Calificar" lleva al formulario (V5). |
| §10 Recomendaciones | Filas horizontales (§5.5). La primera recomendada pasa a la destacada del inicio (F31). M1–M8 se mantienen. |
| §11 Auditoría | Etiquetas en los dos idiomas (L12); los datos se muestran como están guardados (F28). Las URL no llevan el idioma (L6). |
| §12 Errores | Mismo criterio (`code` y `field`), en los dos idiomas. |
| Q1 | La grilla va de 2 a 8 columnas. |
| Q2 | `lang` según el idioma (L1, L2); `prefers-reduced-motion` (V9). |
| Q4 | Formato `en-US` o `es-AR` según el idioma (§3.4). Las reglas de zona horaria no cambian. |
| §15 Fuera de alcance | Salen "Traducir la interfaz a otros idiomas" y, del lado del frontend, la traducción de contenidos (RF-LLM-01). El chat sigue afuera. |
| F4 | Sigue Tailwind con componentes propios; el tema pasa a ser el de la §5.3. |
| F10 | Cambia: el frontend cubre su parte de RF-LLM-01 (§4); la traducción depende del backend (§9). |

## 7. Requisitos no funcionales

| # | Requisito |
|---|---|
| Q3 (se mantiene) | El JavaScript inicial sigue en 250 KB con gzip como máximo, con los textos de los dos idiomas incluidos. La fuente no cuenta para ese límite, pero el subconjunto latino no pasa de 100 KB. Se precarga solo el archivo principal. |
| Q8 | **Contraste:** todo texto cumple WCAG AA sobre su fondo, incluido el texto sobre el resplandor del poster: el degradado de la cabecera garantiza el contraste con cualquier poster. |
| Q9 | **Sin saltos de diseño:** la destacada reserva su alto antes de que llegue la ficha, y la fuente se carga sin mover el texto más de lo que mueve `font-display: swap`. |

## 8. Tests

Mismos niveles que la base (§14). Esto es lo que se agrega:

| Nivel | Qué se agrega |
|---|---|
| 1. Unitarios | Lectura y escritura de la cookie del idioma (L7, L15). Formatos por idioma (L10). El cliente manda el idioma solo como cookie, nunca `lang` en la query ni `lang=en` (B1, B2, B7). Lectura de las dos formas de `GET /api/genres` (B9, B10). Todo texto tiene sus dos versiones no vacías, y los textos con parámetros devuelven algo no vacío para datos de ejemplo (L13, L14). |
| 2. Aplicación | Los casos de la base siguen verificándose con sus textos en español, ahora con la cookie `lang=es`. Cada pantalla tiene además al menos un test en inglés. Casos L, B (contra el backend simulado, con y sin `Content-Language`, y con las dos formas de géneros) y V1–V8. |
| 3. Contenedor | N10: la cookie `lang=es` llega al backend y su `Content-Language` llega al navegador. |
| 4. Sistema real | B8: las respuestas con la cookie `lang=es` tienen la misma forma. |
| Chequeo de textos | Un chequeo automático falla si un componente tiene texto visible escrito directo (L14). El plan elige cómo: una regla de lint, si oxlint la tiene, o un test que recorra el JSX. |
| Revisión visual (manual, F11) | Capturas con Chrome sin interfaz en 360, 768, 1280 y 1920 px, en inglés y en español, de: inicio (con destacada, bienvenida y búsqueda), ficha (con poster y sin poster), reseñas del usuario y `/audit`. Lista: contraste, foco visible, sin desbordes ni desplazamiento horizontal, títulos largos cortados sin romper el diseño, y nada que diga "Reproducir". |



## 9. Lo que este cambio necesita de otros servicios

El frontend funciona sin esto (§4.4). **Quedó escrito en el contrato, [05-apis.md](../../../docs/contratos/05-apis.md) §1.1, el 2026-12-06**, marcado como pendiente en el `backend` y el `llm-adapter`. Esta sección es el resumen; si difieren, vale el contrato:

1. **Cookie `lang` opcional en todas las rutas de `/api`** (F25).
   - Sin la cookie, los datos van como están guardados, en inglés.
   - Con `lang=es`, los textos traducibles van en español, si se pueden traducir.
   - Otro valor se trata como inglés, sin error: es una preferencia, no un parámetro del pedido.
   - Las respuestas que cambian según la cookie deberían llevar `Vary: Cookie`, por si algún día hay una caché en el medio.
2. **Géneros (F26).** `GET /api/genres` pasa a devolver pares, con la etiqueta en el idioma pedido:

   ```json
   { "items": [ { "value": "Sci-Fi", "label": "Ciencia ficción" } ] }
   ```

   - **El filtro sigue usando el valor:** `GET /api/movies?genre=Sci-Fi`, con la cookie `lang=es`.
   - **`genres` de `MovieSummary` y `MovieDetail` sigue trayendo valores.** Son los que se usan para filtrar y enlazar al catálogo; la etiqueta sale de esta lista.
   - Es un cambio de forma. Su único cliente es el frontend (03 §4), que acepta las dos formas mientras dure la transición (§4.4).
3. **Qué se traduce** (RF-LLM-01): `plot` y `fullplot` de `MovieDetail`, `comment` de `PublicReview`, y las etiquetas de los géneros (punto 2).

   **Qué no se traduce:**
   - identificadores;
   - títulos y nombres propios: `title`, `cast`, `directors`, `writers`, `user_name`;
   - valores de vocabulario cerrado: `genres` (como valor), `type`, `rated`, `state`, `strategy`, `category`, `action`, `source`, `rating_source`. El frontend traduce las etiquetas de los que no son géneros (§3.5);
   - los datos de auditoría (`before`, `after`, `justification`), que son evidencia (F28).
4. **`Content-Language`** en las respuestas que traen texto libre traducible (F27). Vale `es` si todos esos textos están en español, y `en` si alguno se devolvió en el original.
5. **Una lectura nunca falla por la traducción.** Si el LLM no responde a tiempo, el backend devuelve el original con `Content-Language: en`. Durante el cold start, el `llm-adapter` está saturado infiriendo notas: sin esta regla, la interfaz en español dejaría de funcionar justo cuando más se la evalúa.
6. **Las traducciones se guardan**, por documento, campo e idioma. Con un modelo local, traducir cada vez tarda segundos por texto, y el proxy de nginx corta a los 30 s (`proxy_read_timeout`). Las 25 etiquetas de géneros son fijas: conviene tenerlas escritas, no generarlas con el LLM.

## 10. Riesgos

| Riesgo | Cómo se maneja |
|---|---|
| **Pasar todos los textos a los módulos de mensajes es un cambio grande:** son cientos de textos en todas las pantallas. | Se hace por pantalla, con los tests de nivel 2 en verde después de cada una. El chequeo de textos (§8) encuentra lo que quede sin pasar. |
| **Los tests de la base buscan textos en español.** | Se mantienen en español, con la cookie `lang=es`. Los nuevos tests en inglés cubren el otro idioma. |
| **La cookie es una sola para todas las pestañas:** una pestaña que quedó en segundo plano sigue mostrando el idioma anterior. | Relee la cookie al volver a primer plano (L16). Mientras está oculta, sus consultas periódicas están pausadas (base §5), y `Content-Language` deja ver si una respuesta llegó en otro idioma. |
| **La traducción del backend es lenta o se cae.** | §4.3 y §9.5: el frontend dice la verdad y nunca se bloquea. |
| **La forma de `GET /api/genres` cambia (F26).** | El frontend acepta las dos formas hasta que el contrato se actualice (§4.4, B9, B10). |
| **La destacada agrega un pedido** (la ficha de la primera recomendada). | Va solo con recomendaciones habilitadas y queda en caché para la ficha. |
| **El orden alfabético hace poco atractivo "Todo el catálogo".** | Se titula honestamente ("de la A a la Z"). Un orden por rating sería una mejora futura del `catalog-api`; no se pide en este cambio (F31). |
| **El resplandor usa la imagen del poster como fondo.** | Es CSS sobre la misma URL de la imagen, que la CSP ya permite (`img-src https:`). No se lee el color con un `canvas`, porque las imágenes de otro origen no lo permiten. |

## 11. Fuera de alcance

- La implementación de la traducción en el `backend` y el `llm-adapter` (§9).
- El chat cinéfilo (RF-LLM-02).
- Un tercer idioma, recordar el idioma o detectarlo del navegador.
- "Ver original" en un texto traducido.
- Un orden del catálogo distinto del alfabético.
- Tests con navegador real (F11 se mantiene; la revisión visual es manual).

## 12. Decisiones

| # | Tema | Propuesta | Estado | Sección |
|---|---|---|---|---|
| F20 | Idiomas | Inglés (por defecto) y español. | Tomada | §3 |
| F21 | Dónde se guarda el idioma | En la cookie `lang` (un año), que escribe solo el selector; la URL no lleva el idioma. Cambió el 2026-12-06: antes era `?lang=es` en la URL. | Tomada | §3.1 |
| F22 | Fuente del idioma | Solo la cookie, sin detección del navegador; sin cookie, inglés. | Tomada | §3.1 |
| F23 | Textos estáticos | Módulos de mensajes al lado de cada componente o pantalla, con los dos idiomas por texto y completitud controlada por tipos. Sin librería: `Intl` cubre plurales y formatos, y la rúbrica penaliza las dependencias de más. Alternativas descartadas: un archivo por idioma, que separa las dos versiones de cada texto, y `react-i18next`, que suma peso y claves sin tipos. | Propuesta | §3.3 |
| F24 | Formatos | `Intl` con `en-US` y `es-AR`. | Propuesta | §3.4 |
| F25 | Idioma de los datos | La cookie `lang=es`, que el navegador manda en todos los pedidos; el cliente no la escribe. El backend responde `Content-Language`. Cambió el 2026-12-06: antes era `?lang=es` en la query. | Tomada | §4.1 |
| F26 | Géneros | Los traduce el backend: `GET /api/genres` devuelve pares `{ value, label }`. El valor va en la URL, en el filtro y en las vistas de películas; el frontend muestra la etiqueta. | Tomada | §3.5, §9.2 |
| F27 | Aviso del idioma del contenido | Se propone al equipo `Content-Language` en la respuesta. La interfaz muestra "Traducido con IA" o "Se muestra en inglés…". | Tomada | §4.3, §9.4 |
| F28 | Datos de `/audit` | Se muestran como están guardados en los dos idiomas; solo se traducen las etiquetas. | Propuesta | §3.5 |
| F29 | Dirección visual | "La sala se apaga", con los tokens de la §5.3. | Propuesta | §5 |
| F30 | Tipografía | Archivo variable (peso y ancho), servida desde el mismo origen. | Propuesta | §5.3 |
| F31 | Inicio | La destacada es la primera recomendada. Sin recomendaciones, hay una bienvenida con un mosaico de posters. No se pide otro orden al catálogo. | Tomada | §5.5 |
| F32 | Búsqueda | En el encabezado, disponible en todas las pantallas; lleva a los resultados del catálogo. | Propuesta | §5.5 |
| F33 | Tarjeta | Poster, título, año y rating, sin géneros. | Propuesta | §5.4 |
| F34 | Columnas de la grilla | 2, 3, 4, 6 y 8 según el ancho: divisores de 24, así no quedan filas incompletas. | Propuesta | §5.5 |

## 13. Trazabilidad

| Requisito | Dónde |
|---|---|
| RF-LLM-01 (traducción de sinopsis y reseñas desde la interfaz) | §4, §9; B1–B10 |
| Rúbrica "Frontend, UX y funciones LLM" | §4, §5 |
| Enunciado §8 (traducción a un idioma seleccionable desde la interfaz) | §3.2, §4 |
| RF-FE-01 a RF-FE-08 | Sin cambios de comportamiento (§6) |
| 03 §4.1 (parámetros inválidos): el idioma ya no es un parámetro | §9.1 |

## 14. Resuelto durante la implementación

| # | Tema | Cómo quedó |
|---|---|---|
| J1 | Bienvenida y recomendaciones | La sección "Recomendadas para vos" va dentro del marco de la bienvenida, y su aviso ("Elegir usuario" o el motivo de espera) es el único que lo dice: no se repite. El marco es el mismo con destacada o con bienvenida, así la sección no se remonta. |
| J2 | Datos de la destacada | Título, poster, año, rating y géneros salen de la recomendación; duración y sinopsis, de la ficha. Si la destacada es la única recomendada, la fila no se muestra. La destacada no lleva el aviso de idioma del contenido (§4.3 no lo pide ahí). |
| J3 | Cabecera de la ficha | `Billboard` alinea el poster arriba en la ficha (el texto es más alto que el poster) y abajo en la destacada. |
| J4 | Resumen de `/audit` | Categoría y acción como dos elementos, sin "·"; nombre accesible "Película duplicada, fusionado: N registros". Sin el rótulo "Vista interna". `font-mono` solo en el JSON de antes y después. |
| J5 | Selector de idioma | Dos botones con `aria-pressed` ("English" y "Español"; "EN" y "ES" en pantallas chicas), no un menú. Eran enlaces hasta que el idioma pasó a la cookie (T25). |
| J6 | Textos del formulario | "Publicar reseña" / "Publish review". Confirmación: "Reseña enviada: aparece en unos segundos. Tocá «Actualizar» para verla." / "Review sent. It will show up in a few seconds. Select “Refresh” to see it." "Publicás como" muestra nombre e ID como elementos separados. |
| J7 | Aviso de idioma del contenido | No aparece si no hay sinopsis o si la página de reseñas está vacía, ni mientras se ve el idioma anterior (`isPlaceholderData`). |
| J8 | Buscador del encabezado | Un `genre` inválido en la URL se conserva al escribir (el catálogo lo sigue ignorando, C5). |
| J9 | Casos sin test con su ID | L3 (recargar en español) y B6 (búsqueda en español) quedan cubiertos por todos los tests de nivel 2, que corren en español por defecto, y por C2. V4 está cubierto en `HomePage.test.tsx` y M8. V10 y V11 se verificaron con la revisión visual (T21): 72 capturas, sin desplazamiento horizontal en 360 px. |

