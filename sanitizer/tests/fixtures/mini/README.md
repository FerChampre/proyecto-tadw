# Mini-dataset de la curación

21 películas y 50 reseñas en Extended JSON (un documento por línea), con `_id` legibles. Notación de este README: `Mxx` es la película `573a0000000000000000 00xx` (los dos últimos dígitos del `_id`) y `Rxxxx` la reseña `6af30000000000000000xxxx`. Todos los usuarios válidos (`usr_0001`...`usr_2000`) tienen nombre y email; las anónimas llevan `user_email: ""`.

- `movies.json`, `reviews.json`: estado crudo. (`M11` está antes que `M10` a propósito: la canónica es la de menor `_id`, no la primera del archivo.)
- `llm.json`: qué responde el `llm-adapter` falso para cada reseña que llega al LLM (8 reseñas). Se aplica con `tests/support/fixtures.py::apply_llm_plan`.
- `expected.json`: resultado tras F1 a F9 con año de referencia 2026: `movies` y `reviews` finales, y `records` como `[category, action, collection, document_id, field]` (`field: null` si se eliminó el documento). Derivado a mano de la spec, sin leer el código de las fases.

## Qué documento cubre qué caso

| Caso | Documentos |
|---|---|
| F1.1 / F1.2 / F1.3 / F1.4 | R0001 (`usr_0000`) / R0002 (`""`) / R0003 (`usr_4000`) / R0004 (`usr_0001`, sin cambios) |
| F2.1 | `M20` (título `"   "`, sin copias): se elimina; sus reseñas R0026-R0028 son huérfanas |
| F2.2 | Grupo `M14` (título `""`) y `M15` (`" Heat "`): `M14` recibe `"Heat"` |
| F2.3 | Grupo `M16` (título) y `M17` (`null`): `M17` se elimina como copia |
| F2.4 | Grupo `M18` (sin `title`) y `M19` (`"  "`): se eliminan las dos como `missing_title` |
| F3.1 / F3.2 / F3.3 | R0005 / R0011, R0023, R0024, R0025 (sobre copias, se reasignan) / R0026-R0028 (sobre `M20`) |
| F4.1 | R0006 gana, R0007 pierde (fecha más reciente; la perdedora tiene mayor `_id`) |
| F4.2 | R0008 gana; R0009 (`"yesterday"`) pierde |
| F4.3 | R000a gana (`rating` 4); R000b (`rating: null`) pierde |
| F4.4 | R000c gana; R000d (`comment: "ok"`) pierde |
| F4.5 | R000e (BSON) y R000f (`"2024-05-05"`, misma fecha normalizada): queda R000f, la de mayor `_id`, y F8 le normaliza la fecha |
| F4.6 | R0010 (sobre `M10`) y R0011 (sobre `M11`): queda R0011 y F6 la reasigna a `M10`. R0012 (sobre `M10`) y R0013 (sobre `M11`): queda R0012, R0013 se elimina sin reasignarse |
| F4.7 | R0014, R0015, R0016: queda R0015 (la más reciente) |
| F4 + F5/F8 | R0017 (`rating: "3"`) gana a R0018 (`rating: 999`, que necesitaría el LLM); el ganador pasa por F8 |
| F5.1 / F5.2 | R0019 (`null`, LLM 4) / R001a (`999`, LLM 2) |
| F5.3 / F5.4 / F5.5 | R001b (`invalid_output`) / R001c (omitida, `rating: 0`) / R001d (LLM `rating: 7`) y R001e (LLM sin `justification`) |
| F5.6 | R001f (`rating: 6`, `comment: "..."`), R0020 (`rating: null`, sin `comment`): se eliminan sin llamar al LLM |
| (F5.8, eliminado con A16) | R0022 (`rating: 3`, `rating_source: "llm"` ya puesto): no va al LLM porque su rating es válido; sin registro |
| F5.9 / F8.1 | R002a (`"4"`), R002b (`" 5 "`), R0017 (`"3"`) |
| F6.1 | `M11` → `M10`; reseñas R0011, R0025 reasignadas; `M11` eliminada. También `M15` → `M14` (R0023) y `M17` → `M16` (R0024) |
| F6.2 / F6.3 | `M10` recibe `fullplot` (ausente en `M10`) y `runtime` 90 (`null` en `M10`, `"1h 30m"` en `M11`) |
| F6.4 / F6.5 | `M10` conserva `imdb.votes: 3760` (`M11`: 3758) y `title: "communion"` (`M11`: `"Communion"`) |
| F6.6 | Grupo `M12`/`M13`: sin reseñas, solo registros `merged` |
| F7.1 / F7.8 | `M02` (`year: "2010è"`, `title: "  The   Matrix "`) |
| F7.2 / F7.3 / F7.5 | `M03` (`year: null` + `released`; `runtime: null`; `imdb.rating: 7` int) |
| F7.4 / F7.10 | `M04` (`year: "unknown"` sin `released`; sin `cast` ni `fullplot`) |
| F7.6 / F7.7 | `M01` (limpia, `imdb.rating: 8.0`) |
| F7.9 | `M05` (sin `genres`: pasa a `[]`); además año/runtime negativos, `imdb.rating: 70.0` y `imdb.votes: -5` |
| Otros F7 | `M06` (genres con espacios/repetidos/ajenos, `14.5`, `votes: ""`, `"circa 2013"`, `"100 min"`), `M07` (`"Drama / Romance"`, `"2h"`, `imdb.rating: "7.2"`, `votes: 0` válido), `M09` (`imdb.rating: 10` int), `M21` (`-1`) |
| A9 | `M08` (sin `year`, `runtime`, `cast`, `fullplot` ni `imdb.rating`): sin cambios ni registros |
| F8.2 / F8.6 | R002a (`date` epoch; `comment: "N/A"` pasa a `null` y el rating se conserva) |
| F8.3 / F8.7 | R002b (`"06/04/2024"`, `"  OK "`) |
| F8.4 | R002c (`"yesterday"`; además `comment: ""`) |
| F8.5 | R002d (fecha BSON 2027-04-11 → momento de referencia 2026-12-04T00:00:00Z, A15; `comment: "Ok."` no es basura) |
| Otros F8 | R002e (ISO con offset, `comment: "   "`), R002f (`"31/02/2024"`, `"ASDFGHJKL"`), R0030 (`date: null`, sin `comment`: sin cambios), R0031 (`"2026-02-18"`), R0032 (`usr_2000`, sin `date`: sin cambios) |

## Interacciones entre fases

- R0001, R0005, R0018 y las reseñas de `M20`/`M18` están sucias a propósito (fecha en texto, rating `"4"` o `999`): al eliminarse tienen **un solo** registro (P4).
- R001b: `rating: null`, `date: "yesterday"`, el LLM responde `invalid_output`: se elimina con `missing_rating`/`deleted` y no genera `invalid_date`.
- R0019: imputada por el LLM y con `date: "2026-02-18"`: dos registros (F5 y después F8).
- R0025: sobre la copia `M11` con `rating: null`: se imputa (F5) y después se reasigna (F6). Dos campos, dos registros.
- R0013 pierde su desempate de F4 siendo de una copia: se elimina con `duplicate_vote`, sin `reassigned`.
- `M10`: F6 le completa `runtime` e `imdb.rating` (de `8`, ya como `8.0`) y F7 no lo vuelve a tocar. `M12` recibe `genres` de la copia y F7 no genera `malformed_genres`. `M14` recibe el título normalizado de la copia.
- R001f, R0020: con texto inútil, no llegan al LLM.

## Interpretaciones elegidas (ambigüedades de la spec)

1. **Huecos de F6 con campo ausente.** Si la canónica no tiene el campo (`fullplot`, `genres`) y una copia sí, F6 lo completa con registro `merged` (`before: null`), aunque A9 diga que los ausentes no se materializan: A9 habla de los que *ninguna* copia aporta. Para `genres` ausente se interpreta como `[]` normalizado, y F7 ya no genera `malformed_genres`.
2. **Campo anidado en `merged`.** El `field` del hueco de `imdb.rating` es `"imdb.rating"`.
3. **Valor que se copia.** Es el normalizado de la copia (`"1h 30m"` → 90; `8` → `8.0`), por F6.3. Por eso F7 no vuelve a tocarlo.
4. **Campos ausentes sin materializar en `movies`.** `year` ausente sin `released` y `imdb.rating` ausente siguen ausentes y no tienen registro (A9, P3).
5. **`"Ok."`** (con punto) no es basura: la lista de A3 es cerrada y no hay heurística.
6. **Postcondición 17 y F5.8.** La reseña R0022 ya viene con `rating_source: "llm"`; su registro `imputed` sería de una corrida anterior. `check_audit` pide el registro solo a las reseñas que no eran `llm` en el original.
7. **Postcondición 16 y campos que aparecen.** La spec dice que ningún campo ausente aparece salvo `genres` y `rating_source`, pero F6.2 completa `fullplot` ausente: se acepta si hay un registro `duplicate_movie`/`merged` de ese campo.
