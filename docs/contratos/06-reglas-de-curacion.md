# 06 — Reglas de curación y normalización

**Estado:** borrador compartido para revisión entre `catalog-api` y `sanitizer`.  
- **§1 y §2 (normalización determinística de campos):** definidas para alinear la lectura tolerante de `catalog-api` y la limpieza de `sanitizer`, verificadas con [normalization-test-cases.json](normalization-test-cases.json).  
- **§3 (reglas exclusivas de curación del `sanitizer`):** decididas el 2026-12-04. El orden de las fases, los registros de auditoría y los casos de prueba están en [docs/sdd/sanitizer/spec.md](../sdd/sanitizer/spec.md).

---

## 1. Alcance: qué es compartido y qué es exclusivo del `sanitizer`

Según [01-modelo-canonico.md](01-modelo-canonico.md) §5, `catalog-api` debe servir datos crudos durante el *Cold Start* sin devolver errores `500`, normalizando al vuelo lo que es seguro normalizar con **las mismas reglas** que aplica el `sanitizer`. Como cada servicio elige su lenguaje, no hay código compartido: la fuente de verdad son las reglas de la §2 y el archivo de casos de prueba comunes [normalization-test-cases.json](normalization-test-cases.json), que ambos servicios ejecutan en sus tests.

| Tipo de regla | `catalog-api` (lectura en vuelo, sin persistir) | `sanitizer` (curación en Mongo + auditoría) |
|---|---|---|
| Normalización determinística de campos (§2) | ✅ Aplica | ✅ Aplica |
| Comentarios basura (`reviews.comment` → `null`) | ❌ **No aplica**: devuelve el texto tal cual viene de Mongo hasta que `sanitizer` lo limpie | ✅ Aplica (§3) |
| Deduplicación de películas, películas sin título, reseñas huérfanas, anónimas o de usuarios inexistentes y votos duplicados | ❌ No aplica (tolerado en *Cold Start*) | ✅ Aplica (§3) |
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

**En el `sanitizer`:** `genres` ausente o `null` se guarda como `[]` y se audita como `malformed_genres` (con `before: null`). Es el único campo ausente que la curación agrega a la base (§2.7).

### 2.5 `movies.imdb.rating` (`invalid_imdb_rating`)

Rango válido: `0.0 ≤ x ≤ 10.0`, redondeado a 1 decimal.

Orden de evaluación:
1. **Extracción numérica:** aceptar `int`, `float` (excluyendo `NaN`/`Inf`) o `string` no vacío parseable como número decimal (tras `trim`). String vacío `""` o no numérico → `null`.
2. **En rango (`0.0 ≤ x ≤ 10.0`):** redondear a 1 decimal (`round(x, 1)`).
3. **Escalado por 10 (`10.0 < x ≤ 100.0` y parte decimal nula, es decir `x == floor(x)`):** dividir por 10 y redondear a 1 decimal (p. ej. `70.0` → `7.0`, `65.0` → `6.5`, `84` → `8.4`).
4. **Centinelas y fuera de rango:** valores negativos (`-1`), valores `> 10` con parte fraccionaria (p. ej. `14.5`, que aparece 61 veces como centinela en el dataset) o `> 100` → `null`.

**En el `sanitizer`:** el resultado se guarda siempre como BSON `double`. Un entero en rango (`7`, 1.892 películas en el dataset) pasa a `7.0` y cuenta como cambio auditado, aunque el valor numérico sea el mismo.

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

**Los campos ausentes no se materializan.** La curación no agrega a la base los campos que faltan (no escribe `cast: []` ni `fullplot: null`): si faltan en el dataset, siguen faltando después de curar, y quien lee los completa como dice esta sección. Así se evitan unas 70.000 escrituras que no corrigen ninguna anomalía. La única excepción es `genres` (§2.4). Lo mismo vale para `rating_source` (§2.10).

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
- **`rating_source`:** si falta, se expone explícitamente como `null` (decisión D6). Falta en todas las reseñas del dataset, y la curación solo lo escribe en las que imputa el LLM (`"llm"`); en las demás sigue faltando (§2.7).
- **`user_email`:** nunca se incluye en las lecturas (`PublicReview`).

---

## 3. Reglas exclusivas del `sanitizer`

Decididas el 2026-12-04. Esta sección fija las reglas; el orden en que se aplican, el registro de auditoría de cada una y los casos de prueba están en [docs/sdd/sanitizer/spec.md](../sdd/sanitizer/spec.md). Las categorías y acciones son las de [01-modelo-canonico.md](01-modelo-canonico.md) §3.4.1.

1. **Usuarios inválidos (`anonymous_review`).** Se eliminan las reseñas cuyo `user_id` no está entre `usr_0001` y `usr_2000`: las anónimas (`usr_0000` y `""`, 459 en el dataset) y cualquier otro ID fuera de rango (0 en el dataset).
2. **Películas sin título (`missing_title`).** Si el `title` normalizado (§2.1) es `null` y ninguna otra copia con el mismo `imdb.id` tiene título, la película se elimina, y sus reseñas se eliminan como huérfanas. Si alguna copia tiene título, lo resuelve la deduplicación (regla 3). 0 casos en el dataset.
3. **Deduplicación de películas (`duplicate_movie`, 651 grupos por `imdb.id`).**
   - La película canónica de cada grupo es la de menor `_id`.
   - Los campos de la canónica cuyo valor normalizado es `null` o `[]` se completan con el primer valor normalizado no vacío de las otras copias, en orden de `_id`. Cada campo completado se audita (`merged`, con `field`).
   - Si dos copias tienen valores no vacíos distintos (559 grupos, sobre todo en `imdb.votes`), gana la canónica.
   - Las reseñas de las copias se reasignan a la canónica antes de eliminar cada copia.
4. **Comentarios basura (`spam_comment`).** Lista cerrada: un comentario es basura si, después de `trim` y pasarlo a minúsculas, es uno de `""`, `"..."`, `"???"`, `"1234"`, `"none"`, `"ok"`, `"no comment"`, `"idk"`, `"asdf"`, `"nice"`, `"good"`, `"movie"`, `"asdfghjkl"`, `"n/a"` o `"test"`. Cubre los 17 valores medidos (incluidos `"   "` y `"N/A"`), 1.576 reseñas. Pasa a `comment = null` y se conserva el rating (D3).
5. **Ratings fuera de rango (`rating_out_of_range`, 1.211 casos).** Todos se imputan con `llm-adapter`, sin reescalar, igual que los `missing_rating` (928). Quedan con `rating_source = "llm"`.
6. **Votos duplicados (`duplicate_vote`).** Se agrupan las reseñas por `user_id` y película **canónica** (regla 3), así que también se resuelven las colisiones que aparecen al reasignar: 471 grupos y 472 eliminaciones en el dataset. Se conserva una por grupo, con estos criterios en orden:
   1. `date` más reciente (normalizada con §2.9 y ajustada según la regla 7); una fecha irrecuperable pierde contra cualquier fecha válida;
   2. `rating` válido (§2.8) sobre uno que necesita el LLM;
   3. comentario que no es basura (regla 4);
   4. mayor `_id`.
7. **Fechas futuras (`invalid_date`).** Una `date` posterior al momento en que arranca la curación se reemplaza por ese momento (23 reseñas en el dataset, hasta `2027-04-11`). Si no, `catalog-api` descartaría el voto nuevo de ese usuario sobre esa película, porque la reseña guardada parecería más reciente (01 §3.2).
8. **Respuestas del LLM.** `llm-adapter` no decide nada sobre los datos: devuelve una nota o informa que no pudo resolver la reseña. El `sanitizer` hace **un solo intento** por reseña y **la elimina** (con la misma categoría y acción `deleted`) si:
   - el adaptador responde `error: "invalid_output"`;
   - la reseña falta en la respuesta;
   - la respuesta trae un `rating` que no es un entero de 1 a 5, o no trae `justification`;
   - la reseña no tiene texto útil (`comment` nulo, ausente o basura según la regla 4). En este caso no se envía al LLM.

   Si el adaptador no responde o responde `503`, no es una salida inválida: se reenvía el mismo lote, sin límite, sin pasar al siguiente y sin eliminar ninguna de sus reseñas ([02-maquina-de-estados.md](02-maquina-de-estados.md), V2). Ante un `503` la espera es fija, de 5 s (`LLM_ADAPTER_RETRY_S`); ante un timeout o un error de red, con backoff ([03-convenciones.md](03-convenciones.md) §6).
9. **Validador `$jsonSchema`.** Ver §3.1.

### 3.1 Validador `$jsonSchema`

Lo aplica el `sanitizer` al terminar la curación, con `collMod`, `validationLevel: "strict"` y `validationAction: "error"`. Desde ese momento Mongo rechaza cualquier inserción o actualización cuyo documento resultante no cumpla el esquema, **incluidas las de `catalog-api`**. No revisa los documentos que ya estaban.

Se deriva de las tablas de [01-modelo-canonico.md](01-modelo-canonico.md) §3.1 y §3.2 con estas reglas:
- **Tipos:** el de 01 para cada campo; `null` solo donde la columna "Nulo" de 01 dice "sí".
- **`required`:** solo los campos que 01 declara no nulos **y** que están en todos los documentos curados. Como los campos ausentes no se materializan (§2.7), las listas opcionales (`cast`, `directors`, `writers`, `countries`, `languages`) no son `required`: si están, tienen que ser arreglos de strings.
- **Enteros:** se aceptan `int` y `long`, porque cada lenguaje escribe los enteros con un tamaño distinto (por ejemplo, Go escribe `long`).
- **Patrones:** terminan en `\z` (fin del texto) y no en `$`, porque en los regex de Mongo `$` también acepta un salto de línea final: con `$`, `"usr_0001\n"` pasaría el validador.
- **Lo que no se puede expresar** queda garantizado por las reglas y por las postcondiciones del `sanitizer`: el máximo de `year` (el validador es estático y no conoce el "año actual"), el decimal único de `imdb.rating`, y que nombre y email sean los mismos en todas las reseñas de un usuario.
- Los campos fuera del contrato (D8) se permiten sin restricciones.

`movies`:

```json
{
  "$jsonSchema": {
    "bsonType": "object",
    "required": ["_id", "title", "genres", "plot", "type", "imdb"],
    "properties": {
      "_id":       { "bsonType": "objectId" },
      "title":     { "bsonType": "string", "pattern": "^\\S+( \\S+)*\\z" },
      "year":      { "bsonType": ["int", "long", "null"], "minimum": 1870 },
      "runtime":   { "bsonType": ["int", "long", "null"], "minimum": 1 },
      "genres":    {
        "bsonType": "array",
        "uniqueItems": true,
        "items": { "enum": ["Action", "Adventure", "Animation", "Biography", "Comedy", "Crime",
                            "Documentary", "Drama", "Family", "Fantasy", "Film-Noir", "History",
                            "Horror", "Music", "Musical", "Mystery", "News", "Romance", "Sci-Fi",
                            "Short", "Sport", "Talk-Show", "Thriller", "War", "Western"] }
      },
      "plot":      { "bsonType": "string" },
      "fullplot":  { "bsonType": ["string", "null"] },
      "poster":    { "bsonType": ["string", "null"] },
      "cast":      { "bsonType": "array", "items": { "bsonType": "string" } },
      "directors": { "bsonType": "array", "items": { "bsonType": "string" } },
      "writers":   { "bsonType": "array", "items": { "bsonType": "string" } },
      "countries": { "bsonType": "array", "items": { "bsonType": "string" } },
      "languages": { "bsonType": "array", "items": { "bsonType": "string" } },
      "released":  { "bsonType": ["date", "null"] },
      "rated":     { "bsonType": ["string", "null"] },
      "type":      { "enum": ["movie", "series"] },
      "imdb": {
        "bsonType": "object",
        "required": ["id"],
        "properties": {
          "id":     { "bsonType": ["int", "long"] },
          "rating": { "bsonType": ["double", "null"], "minimum": 0, "maximum": 10 },
          "votes":  { "bsonType": ["int", "long", "null"], "minimum": 0 }
        }
      }
    }
  }
}
```

`reviews`:

```json
{
  "$jsonSchema": {
    "bsonType": "object",
    "required": ["_id", "movie_id", "user_id", "user_name", "user_email", "rating"],
    "properties": {
      "_id":           { "bsonType": "objectId" },
      "movie_id":      { "bsonType": "objectId" },
      "user_id":       { "bsonType": "string",
                         "pattern": "^usr_(000[1-9]|00[1-9][0-9]|0[1-9][0-9]{2}|1[0-9]{3}|2000)\\z" },
      "user_name":     { "bsonType": "string" },
      "user_email":    { "bsonType": "string" },
      "rating":        { "bsonType": ["int", "long"], "minimum": 1, "maximum": 5 },
      "rating_source": { "enum": ["llm", "user", null] },
      "comment":       { "bsonType": ["string", "null"] },
      "date":          { "bsonType": ["date", "null"] }
    }
  }
}
```

**Para `catalog-api`:** las reseñas nuevas que guarda (01 §3.2) tienen que cumplir este esquema: `rating` entero de 1 a 5, `rating_source: "user"`, `comment` string y `date` como fecha BSON, no como string.

---

## 4. Casos de prueba compartidos

El archivo [normalization-test-cases.json](normalization-test-cases.json) codifica casos de entrada y salida esperada para todas las funciones de la §2 (`title`, `year`, `runtime`, `genres`, `imdb_rating`, `imdb_votes`, `review_rating`, `review_date`).

Convenciones del archivo:
- `reference_year`: año de referencia (`2026`) que los tests deben inyectar en `year` para que el límite superior sea determinista independientemente de la fecha del reloj del sistema.
- En `year`, cada caso incluye `released` como string ISO-8601 UTC (que los tests convierten a fecha nativa) o `null`.
- En `review_date`, `expected` es un string ISO-8601 UTC con `Z` o `null`.
- Tanto `catalog-api` como `sanitizer` deben cargar este archivo en su suite de tests unitarios y verificar que el 100% de los casos pase.
