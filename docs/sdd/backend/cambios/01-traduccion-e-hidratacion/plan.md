# Plan técnico — Cambio 01: Traducción dinámica e hidratación batch

**Estado:** implementado en `f373283` y `7c53a73`. Complementa al diseño base ([design.md](../../design.md)).

---

## 1. Archivos creados y modificados en `backend/`

```text
backend/
├── cmd/backend/main.go               # Inyecta HTTPTranslatorClient en Dependencies
└── internal/
    ├── config/config.go              # TRANSLATOR_URL y TRANSLATOR_TIMEOUT_S (default 25s)
    ├── state/state.go                # CanTranslate() = curation_finished || indexed (no expuesto en /api/status)
    ├── genres/genres.go              # LocalizedGenre {value, label}, spanishLabels, AllLocalized(lang)
    ├── clients/translator.go         # NUEVO: TranslatorClient, HTTPTranslatorClient (POST /v1/translate)
    └── httpapi/
        ├── translate.go              # NUEVO: resolveRequestLanguage, serveMovieDetail, serveMovieReviews,
        │                             #        serveUserReviews, hydrateUserReviewsPage, translateAllStrictly,
        │                             #        fallbackEnglish, decodeJSONObjectWithNumbers, extractMoviePreserveTerms
        ├── handlers.go               # Delegacyón a translate.go + handleGenres localizado
        └── router.go                 # Dependencia TranslatorClient
```

---

## 2. Decisiones técnicas clave

1. **Decodificación JSON con `UseNumber()` (`decodeJSONObjectWithNumbers`):** al modificar dinámicamente `plot`, `fullplot`, `comment` o `movie` sobre el mapa crudo recibido de `catalog-api`, usar `json.Decoder` con `UseNumber()` preserva la representación exacta de enteros (ej. `imdb.votes`, `year`, `rating`) sin convertirlos a `float64` en notación científica.
2. **Traducción todo-o-nada por respuesta (`translateAllStrictly`):** si cualquier campo del detalle (`plot`/`fullplot`) o cualquier reseña de la página falla o vuelve vacía desde `translator`, la respuesta completa degrada de forma atómica a inglés (`Content-Language: en`) para evitar páginas mezcladas mitad en inglés y mitad en español.
3. **Hidratación antes de traducir (`serveUserReviews`):** `hydrateUserReviewsPage` adjunta los `MovieSummary` antes de `serveTranslatedReviewPageMap` usando el `raw` sin traducir como *fallback* limpio en caso de degradación, evitando perder el `movie` hidratado si `translator` falla.
4. **Preservación de términos (`extractMoviePreserveTerms`):** extrae como máximo `maxPreserveTerms = 20` cadenas únicas no vacías en orden (`title`, `directors`, `cast`) para que el traductor no traduzca títulos ni nombres propios.
