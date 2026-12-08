# `backend` â€” Cambio 01: NegociaciÃ³n de idioma, traducciÃ³n dinÃ¡mica e hidrataciÃ³n batch de reseÃ±as de usuario

**Estado:** implementado en `f373283` (traducciÃ³n multilingÃ¼e + `translator`) y `7c53a73` (hidrataciÃ³n batch de `movie` en `/api/users/{user_id}/reviews`).  
**CÃ³mo se lee.** Este documento describe **Ãºnicamente lo que cambia o se agrega** respecto de la especificaciÃ³n base ([spec.md](../../spec.md)). Todo lo no mencionado conserva exactamente los requisitos base.

---

## 1. Resumen del cambio

En la base v1 de `backend`, la traducciÃ³n (`RF-LLM-01`) habÃ­a quedado fuera de alcance y `GET /api/users/{user_id}/reviews` devolvÃ­a reseÃ±as sin el resumen de cada pelÃ­cula (`PublicReview`). Este cambio incorpora:

1. NegociaciÃ³n de idioma por cookie HTTP `lang` (`es` / `en`, inglÃ©s por defecto), con cabecera `Vary: Cookie` y `Content-Language` (`es` / `en`).
2. LocalizaciÃ³n de `GET /api/genres` devolviendo pares `{value, label}` (etiquetas fijas en espaÃ±ol cuando `lang=es`, sin invocar al LLM).
3. TraducciÃ³n dinÃ¡mica de sinopsis (`MovieDetail.plot`, `MovieDetail.fullplot`) y comentarios de reseÃ±as (`comment`) vÃ­a el microservicio interno `translator`, con degradaciÃ³n limpia a inglÃ©s (`200 OK`, `Content-Language: en`) ante fallos, errores parciales o estados previos a `curation_finished`.
4. HidrataciÃ³n en lote (*batch*) del campo `movie` en `GET /api/users/{user_id}/reviews` mediante una sola consulta `GET /v1/movies?ids=...` a `catalog-api` (evitando N+1 desde el frontend).

---

## 2. Requisitos modificados o aÃ±adidos

### Requirement: NegociaciÃ³n de idioma mediante cookie HTTP `lang` y cabeceras `Vary` / `Content-Language`
El servicio SHALL resolver el idioma de cada respuesta dependiente de idioma leyendo la cookie `lang` (`resolveRequestLanguage`): Ãºnicamente el primer valor `"es"` (recortando espacios) selecciona espaÃ±ol (`es`); la ausencia de cookie o cualquier otro valor se trata silenciosamente como inglÃ©s (`en`), sin devolver `400`. El servicio MUST emitir `Vary: Cookie` en `GET /api/genres`, `GET /api/movies/{movie_id}`, `GET /api/movies/{movie_id}/reviews` y `GET /api/users/{user_id}/reviews`, y emitir `Content-Language` (`es` o `en`) en ficha de pelÃ­cula y listados de reseÃ±as. La habilitaciÃ³n interna para traducir (`stateTracker.CanTranslate()`) es `true` en `curation_finished` e `indexed`, sin exponer un flag `translate` en `GET /api/status`.

#### Scenario: Pedido sin cookie o con cookie invÃ¡lida
- **WHEN** un cliente invoca `GET /api/movies/{movie_id}` sin cookie `lang` o con `lang=fr`
- **THEN** el servicio responde `200 OK` con `Vary: Cookie`, `Content-Language: en` y los textos originales en inglÃ©s sin invocar a `translator`

### Requirement: `GET /api/genres` localizado con estructura `{value, label}`
El servicio SHALL responder `GET /api/genres` con `Vary: Cookie` y `{"items": [{"value": "<canonico>", "label": "<localizado>"}]}` para los 25 gÃ©neros del catÃ¡logo cerrado en su orden canÃ³nico. Cuando `lang == "es"`, MUST usar el mapa estÃ¡tico `spanishLabels` sin consultar a `translator` ni al LLM; en caso contrario (`en`), `label` MUST ser igual a `value`.

#### Scenario: Consulta de gÃ©neros en espaÃ±ol
- **WHEN** un cliente invoca `GET /api/genres` con cookie `lang=es`
- **THEN** recibe los 25 gÃ©neros con `value` canÃ³nico en inglÃ©s (ej. `"Sci-Fi"`) y `label` en espaÃ±ol (ej. `"Ciencia ficciÃ³n"`), con cabecera `Vary: Cookie`

### Requirement: TraducciÃ³n dinÃ¡mica de ficha y reseÃ±as con degradaciÃ³n elegante a inglÃ©s
Cuando `lang == "es"`, `stateTracker.CanTranslate()` sea `true` y `translatorClient != nil`:
- En `GET /api/movies/{movie_id}`, MUST extraer hasta `20` tÃ©rminos a preservar (`extractMoviePreserveTerms`, deduplicados en orden: `title`, luego `directors`, luego `cast`), traducir los campos no vacÃ­os entre `plot` y `fullplot` manteniendo `title` sin traducir, e invocar `translator POST /v1/translate`.
- En `GET /api/movies/{movie_id}/reviews` y `GET /api/users/{user_id}/reviews`, MUST traducir cada campo `comment` no vacÃ­o de los Ã­tems de la pÃ¡gina.
- Si no existen textos no vacÃ­os para traducir, MUST responder `200 OK` con `Content-Language: es` sin llamar a `translator`.
- (`translateAllStrictly` + `fallbackEnglish`): Ante cualquier error de transporte/timeout (`TRANSLATOR_TIMEOUT_S`), respuesta distinta de `200`, desacuerdo de cantidad de Ã­tems o presencia de `res.Error != nil` / `res.Text` nulo o vacÃ­o en cualquier Ã­tem, el servicio MUST registrar un `warn` y devolver `200 OK` con la carga original en inglÃ©s y `Content-Language: en` (nunca `503`).

#### Scenario: CaÃ­da o error parcial de translator al pedir ficha en espaÃ±ol
- **WHEN** un cliente solicita `GET /api/movies/{movie_id}` con `lang=es` y `translator` agota `TRANSLATOR_TIMEOUT_S` o devuelve un Ã­tem con `error`
- **THEN** el backend emite un log `warn` y responde `200 OK` con `Content-Language: en` y el `plot`/`fullplot` originales sin error al usuario

### Requirement: HidrataciÃ³n batch de `movie` en `GET /api/users/{user_id}/reviews`
Tras recibir la pÃ¡gina de `catalog-api /v1/users/{user_id}/reviews`, `hydrateUserReviewsPage` MUST recolectar los `movie_id` hexagonales vÃ¡lidos sin repetir de los Ã­tems presentes, invocar una Ãºnica vez `catalog-api GET /v1/movies?ids=...` cuando exista al menos uno vÃ¡lido, normalizar `genres == nil` a `[]` en cada `MovieSummary` y asignar `"movie": <MovieSummary>` (o `null` si no aparece) en cada reseÃ±a antes de traducir comentarios y responder. Ante fallo de `catalog-api` durante la hidrataciÃ³n, MUST responder `503 dependency_unavailable` con `Retry-After`.

#### Scenario: ReseÃ±as de usuario hidratadas en una sola llamada batch
- **WHEN** un usuario tiene 10 reseÃ±as repartidas en 6 pelÃ­culas distintas y se consulta `GET /api/users/{user_id}/reviews`
- **THEN** el backend realiza una sola llamada batch `GET /v1/movies?ids=...` con los 6 IDs Ãºnicos y devuelve cada reseÃ±a con su campo `movie` hidratado

### Requirement: Variables de entorno de `translator`
El servicio SHALL leer `TRANSLATOR_URL` (por defecto `http://translator:8000`) y `TRANSLATOR_TIMEOUT_S` (entero positivo en segundos, por defecto `25` en cÃ³digo; ajustado en `docker-compose.yml` en Cambio 02).
