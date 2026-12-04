# 06 — Reglas de curación y normalización

**Estado:** borrador compartido para revisión entre `catalog-api` y `sanitizer`.  
- **§1 y §2 (normalización determinística de campos):** definidas para alinear la lectura tolerante de `catalog-api` y la limpieza de `sanitizer`, verificadas con [normalization-test-cases.json](normalization-test-cases.json).  
- **§3 (reglas exclusivas de curación del `sanitizer`):** pendientes de cierre por el equipo de `sanitizer`.

---

## 1. Alcance: qué es compartido y qué es exclusivo del `sanitizer`

Según [01-modelo-canonico.md](01-modelo-canonico.md) §5, `catalog-api` debe servir datos crudos durante el *Cold Start* sin devolver errores `500`, normalizando al vuelo lo que es seguro normalizar con **las mismas reglas** que aplica el `sanitizer`. Como cada servicio elige su lenguaje, no hay código compartido: la fuente de verdad son las reglas de la §2 y el archivo de casos de prueba comunes [normalization-test-cases.json](normalization-test-cases.json), que ambos servicios ejecutan en sus tests.

| Tipo de regla | `catalog-api` (lectura en vuelo, sin persistir) | `sanitizer` (curación en Mongo + auditoría) |
|---|---|---|
| Normalización determinística de campos (§2) | ✅ Aplica | ✅ Aplica |
| Comentarios basura (`reviews.comment` → `null`) | ❌ **No aplica**: devuelve el texto tal cual viene de Mongo hasta que `sanitizer` lo limpie | ✅ Aplica (§3) |
| Deduplicación de películas, reseñas huérfanas, anónimas y votos duplicados | ❌ No aplica (tolerado en *Cold Start*) | ✅ Aplica (§3) |
| Imputación semántica con LLM (`rating: null` / fuera de rango) | ❌ No aplica (devuelve `rating: null`) | ✅ Aplica vía `llm-adapter` (§3) |

---

## 2. Reglas determinísticas de normalización (compartidas)

Las entradas pueden llegar con cualquiera de los tipos BSON/JSON presentes en el dataset crudo (números, strings, arreglos, fechas, `null` o campo ausente). Salvo donde se indique lo contrario, los valores booleanos (`true`/`false`) nunca se tratan como enteros ni floats.

### 2.1 `movies.title` (`title_whitespace`)

- **Entrada válida:** `string`.
- **Regla:** eliminar espacios en blanco al inicio y al final, y colapsar cualquier secuencia interna de espacios en blanco (`\s+`) a un único espacio `" "`.
- **Casos borde:** si el resultado queda vacío (o la entrada no es `string`), devuelve `null` (en `catalog-api`, un documento sin título o sin `_id` se descarta con log de advertencia si no puede cumplir el contrato mínimo).

### 2.2 `movies.year` (`invalid_year`)

Rango válido: `1870 ≤ year ≤ año_actual` (en los tests deterministas se fija `reference_year = 2026`).

Orden de evaluación:
1. **Entero en rango** (`1870 ≤ v ≤ año_actual`): se conserva tal cual.
2. **Entero negativo recuperable** (`v < 0` y `1870 ≤ -v ≤ año_actual`, p. ej. `-2004`): se toma el valor absoluto (`2004`). En el dataset los 90 casos negativos corresponden a años válidos negados (`-2015` a `-1938`).
3. **String con año de 4 dígitos** (p. ej. `"2008"`, `"2010è"`, `"circa 2013"`): se busca la primera secuencia aislada de exactamente 4 dígitos (`(?<!\d)(\d{4})(?!\d)`); si cae en `1870..año_actual`, se usa ese entero.
4. **Fallback con `movies.released`:** si los pasos anteriores no producen un año válido (p. ej. `year: null` o ausente) y el documento posee una fecha `released` válida (BSON Date, incluidas fechas anteriores a 1970), se extrae su año en UTC si cae en `1870..año_actual`.
5. **Irrecuperable:** `null`.

### 2.3 `movies.runtime` (`invalid_runtime`)

Rango válido: entero estrictamente positivo (`> 0`, en minutos).

Orden de evaluación:
1. **Entero positivo** (`v > 0`): se conserva.
2. **Entero negativo** (`v < 0`, p. ej. `-104`): se toma el valor absoluto (`104`). En el dataset los 78 casos son duraciones válidas negadas (`-180` a `-17`). El `0` devuelve `null`.
3. **String** (tras `trim` y pasar a minúsculas):
   - Formato horas y minutos `^(\d+)\s*h(?:\s*(\d+)\s*m)?$` (p. ej. `"1h 30m"` → `90`, `"2h"` → `120`): `horas * 60 + minutos`, válido si `> 0`.
   - Formato minutos `^(\d+)\s*(?:min|m)?$` (p. ej. `"100 min"` → `100`, `"122"` → `122`): válido si `> 0`.
4. **Irrecuperable** (`null`, ausente, `0`, string vacío o formato desconocido): `null`.

### 2.4 `movies.genres` (`malformed_genres`)

Catálogo cerrado de 25 géneros ([01-modelo-canonico.md](01-modelo-canonico.md) §3.1.1):
`Action`, `Adventure`, `Animation`, `Biography`, `Comedy`, `Crime`, `Documentary`, `Drama`, `Family`, `Fantasy`, `Film-Noir`, `History`, `Horror`, `Music`, `Musical`, `Mystery`, `News`, `Romance`, `Sci-Fi`, `Short`, `Sport`, `Talk-Show`, `Thriller`, `War`, `Western`.

Regla:
1. **Si es arreglo:** tomar cada elemento que sea `string` y aplicar `trim`. (Si algún elemento dentro del arreglo contiene delimitadores `,`, `|`, `/`, puede partirse igual que un string.)
2. **Si es string:** partir por cualquiera de los delimitadores `,`, `|` o `/` y aplicar `trim` a cada token.
3. **Filtrado y deduplicación:** conservar solo los tokens que pertenezcan exactamente al catálogo cerrado de 25 géneros, eliminando duplicados y preservando el orden de primera aparición.
4. **Si es `null`, ausente o tipo inválido:** devolver lista vacía `[]`.

### 2.5 `movies.imdb.rating` (`invalid_imdb_rating`)

Rango válido: `0.0 ≤ x ≤ 10.0`, redondeado a 1 decimal.

Orden de evaluación:
1. **Extracción numérica:** aceptar `int`, `float` (excluyendo `NaN`/`Inf`) o `string` no vacío parseable como número decimal (tras `trim`). String vacío `""` o no numérico → `null`.
2. **En rango (`0.0 ≤ x ≤ 10.0`):** redondear a 1 decimal (`round(x, 1)`).
3. **Escalado por 10 (`10.0 < x ≤ 100.0` y parte decimal nula, es decir `x == floor(x)`):** dividir por 10 y redondear a 1 decimal (p. ej. `70.0` → `7.0`, `65.0` → `6.5`, `84` → `8.4`).
4. **Centinelas y fuera de rango:** valores negativos (`-1`), valores `> 10` con parte fraccionaria (p. ej. `14.5`, que aparece 61 veces como centinela en el dataset) o `> 100` → `null`.

### 2.6 `movies.imdb.votes` (`invalid_imdb_votes`)

Rango válido: entero `≥ 0`.

Orden de evaluación:
1. **Entero `≥ 0`:** se conserva. Entero negativo → `null`.
2. **String:** aplicar `trim`, quitar comas `,` usadas como separador de miles (p. ej. `"1,208"` → `"1208"`, `"42,789"` → `"42789"`). Si el resultado cumple `^\d+$`, parsear como entero `≥ 0`.
3. **Irrecuperable** (`""`, `null`, ausente, no numérico): `null`.

### 2.7 Listas opcionales y campos nulos de `movies`

- `cast`, `directors`, `writers`, `countries`, `languages`: si faltan o son `null`, se devuelven como `[]` (nunca `null`). Elementos no string se descartan.
- `fullplot`, `poster`, `released`, `rated`: si faltan, se devuelven explícitamente como `null`.
- `awards`, `tomatoes`, `metacritic`, `lastupdated`, `num_mflix_comments`: fuera del contrato ([01-modelo-canonico.md](01-modelo-canonico.md) D8); nunca se exponen.

### 2.8 `reviews.rating` (`rating_wrong_type`, `rating_out_of_range`, `missing_rating`)

Rango válido: entero `1..5`.

1. **Entero en `1..5`:** se conserva.
2. **String:** aplicar `trim`; si cumple `^[1-5]$`, convertir a entero (`"4"` → `4`).
3. **Fuera de rango o ausente** (`null`, `-1`, `0`, `6`, `10`, `100`, `999`, string no válido): devuelve **`null`** en esta capa determinística.
   - En `catalog-api` (lectura durante *Cold Start*), se expone `"rating": null`.
   - En `sanitizer`, estos casos pasan a la fase de imputación con `llm-adapter`.

### 2.9 `reviews.date` (`invalid_date`)

Salida objetivo: fecha UTC (`BSON Date` en Mongo; string ISO-8601 con `Z`, p. ej. `"2024-03-10T00:01:43Z"`, en JSON).

Orden de evaluación:
1. **BSON Date nativa:** se conserva normalizada en UTC.
2. **Entero (epoch en milisegundos, p. ej. `1707057516000`):** se convierte a UTC interpretándolo como milisegundos desde Unix epoch (`1970-01-01T00:00:00Z`).
3. **String** (tras `trim`):
   - **ISO-8601 / RFC3339 completo** con fecha y hora (p. ej. `"2024-03-10T00:01:43Z"` o con offset): convertir a UTC.
   - **`YYYY-MM-DD`** (p. ej. `"2026-02-18"`): interpretar como fecha calendario válida a las `00:00:00Z` (`"2026-02-18T00:00:00Z"`).
   - **`DD/MM/YYYY`** (p. ej. `"06/04/2024"` — formato día/mes verificado en el dataset): interpretar como fecha calendario válida a las `00:00:00Z` (`"2024-04-06T00:00:00Z"`).
4. **Irrecuperable** (`"yesterday"`, `"circa 2023"`, fechas de calendario imposibles como `"31/02/2024"`, `null`, ausente): devuelve `null` (decisión D4).

### 2.10 `reviews.comment`, `rating_source` y `user_email`

- **`comment`:** en la normalización compartida de lectura no se altera (se devuelve el string tal cual viene de Mongo, o `null` si es `null`/ausente). La clasificación y limpieza de comentarios basura (`comment = null`) es responsabilidad exclusiva del `sanitizer`.
- **`rating_source`:** si falta en documentos crudos, se expone explícitamente como `null` (decisión D6).
- **`user_email`:** nunca se incluye en las lecturas (`PublicReview`).

---

## 3. Reglas exclusivas del `sanitizer` *(pendientes de cierre)*

Quedan abiertas para acordar y documentar en esta sección antes de finalizar el `sanitizer`:

1. **Deduplicación de películas (`duplicate_movie`, 651 grupos por `imdb.id`):** criterio para elegir el documento canónico del grupo (p. ej. el más completo / menor `_id`) y si se fusionan campos faltantes desde los duplicados antes de reasignar reseñas y eliminar.
2. **Comentarios basura (`spam_comment`, 1.397 casos):** lista definitiva y/o heurística de detección para pasar `comment` a `null` conservando el rating (decisión D3). En el dataset se midieron 17 valores exactos: `""`, `"   "`, `"..."`, `"???"`, `"1234"`, `"none"`, `"ok"`, `"no comment"`, `"idk"`, `"asdf"`, `"nice"`, `"good"`, `"movie"`, `"asdfghjkl"`, `"n/a"`, `"N/A"`, `"test"`.
3. **Ratings fuera de rango (`rating_out_of_range`, 1.211 casos):** confirmar que todos se imputan vía `llm-adapter` (junto con los 928 `missing_rating`, total 2.139 llamadas) y quedan con `rating_source = "llm"`.
4. **Votos duplicados (`duplicate_vote`, 458 pares por `(user_id, movie_id)`):** criterio determinista de desempate (p. ej. conservar la reseña con `date` más reciente, y ante empate la que tenga comentario válido / rating no imputado / `_id` mayor).
5. **Fechas futuras en `reviews.date` (23 casos hasta `2027-04-11`):** decidir si se conservan tal cual o si se consideran anomalía (`date = null`).
6. **Fallos repetidos de `llm-adapter`:** cuántos reintentos hace `sanitizer` ante `error: "invalid_output"` y cuál es la acción de fallback si el LLM no logra emitir un `1..5` válido.
7. **Validador `$jsonSchema`:** definición exacta del esquema aplicado con `collMod` (`validationLevel: "strict"`) sobre `movies` y `reviews` al finalizar la curación.

---

## 4. Casos de prueba compartidos

El archivo [normalization-test-cases.json](normalization-test-cases.json) codifica casos de entrada y salida esperada para todas las funciones de la §2 (`title`, `year`, `runtime`, `genres`, `imdb_rating`, `imdb_votes`, `review_rating`, `review_date`).

Convenciones del archivo:
- `reference_year`: año de referencia (`2026`) que los tests deben inyectar en `year` para que el límite superior sea determinista independientemente de la fecha del reloj del sistema.
- En `year`, cada caso incluye `released` como string ISO-8601 UTC (que los tests convierten a fecha nativa) o `null`.
- En `review_date`, `expected` es un string ISO-8601 UTC con `Z` o `null`.
- Tanto `catalog-api` como `sanitizer` deben cargar este archivo en su suite de tests unitarios y verificar que el 100% de los casos pase.
