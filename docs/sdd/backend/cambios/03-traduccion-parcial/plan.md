# `backend` — Cambio 03: plan

Implementa [spec.md](spec.md).

## Archivos

```text
backend/internal/httpapi/translate.go       # translateAllStrictly → translateBestEffort; Content-Language parcial
backend/internal/httpapi/httpapi_test.go
```

## Cómo

1. **`translateBestEffort`** reemplaza a `translateAllStrictly`:
   - si `translatorClient.Translate` devuelve error, lo propaga;
   - si no, arma el mapa `id → texto` solo con los ítems pedidos que vienen con `error == nil` y `text` no vacío;
   - si el mapa queda vacío, devuelve `errNothingTranslated`, así quien llama degrada a inglés como ante una falla.
2. **Ficha y reseñas** usan el mapa:
   - en la ficha, cada campo presente (`plot`/`fullplot`) se reemplaza;
   - en las reseñas, cada `comment` con traducción se reemplaza;
   - lo que no está en el mapa queda como vino de `catalog-api`.
3. **`setTranslatedContentLanguage(writer, lang, traducidos, total, qué)`** pone `Content-Language: es` si se tradujo todo, o `es, en` con un `warn` (traducidos y sin traducir, sin textos) si se tradujo una parte.
4. **`fallbackEnglish`** no cambia: sigue cubriendo las fallas y el caso "nada traducido".

## Tests (`httpapi_test.go`)

- `TestTranslationEmptyBypassAndStrictFallbackToEnglish` comprueba hoy lo contrario de este cambio. Pasa a llamarse `TestTranslationEmptyBypassPartialAndFallbackToEnglish` y comprueba:
  - una página de reseñas con un ítem traducido y otro con error da `es, en`, con la primera en español y la segunda en inglés;
  - todos los ítems con error dan `en` y el original;
  - un error del cliente da `en` (como antes).
- Test nuevo: ficha con `plot` traducido y `fullplot` con error da `es, en`.
- Test nuevo: reseñas del usuario parciales dan `es, en`, sin perder la hidratación de `movie`.

La prueba de punta a punta con el `translator` real está en las tareas del [cambio 01 del `translator`](../../../translator/cambios/01-traduccion-parcial/tasks.md) (C1.5).
