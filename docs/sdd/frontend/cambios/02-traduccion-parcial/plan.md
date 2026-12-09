# Cambio 02 — Plan

Implementa [spec.md](spec.md).

## Archivos

```text
frontend/src/components/ContentLanguageNotice.tsx           # lee todos los valores del encabezado; tercer estado
frontend/src/components/ContentLanguageNotice.messages.ts   # texto "partial" en los dos idiomas
frontend/src/pages/movie/MoviePage.test.tsx                 # B11 en la ficha
frontend/src/pages/user/UserPage.test.tsx                   # B11 en las reseñas del usuario
docs/sdd/frontend/spec.md                                   # §19.3, F27 y B11
```

## Cómo

1. **`contentLanguages(header)`** parte el encabezado por comas y se queda con el idioma principal de cada valor, en minúsculas.
2. **Tres estados.** Si la lista tiene `es` y nada más, el aviso es "traducido". Si tiene `es` y algún otro idioma, es "parcial". Si no tiene `es` (o no hay encabezado), es "sin traducir".
3. **"Parcial"** muestra la `Badge` de la IA seguida del texto, en un contenedor `flex flex-wrap` que recibe el `className`. Así se comporta como un solo elemento en las tres pantallas.
4. No cambian el cliente (`apiFetchWithMeta` ya devuelve el encabezado tal cual), los tipos ni el mock: `mockBackend.setContentLanguage("es, en")` ya sirve.

## Tests

- **`MoviePage.test.tsx`:** con `es, en` en la ficha y en las reseñas, cada sección muestra la etiqueta y el texto parcial, y no muestra el de "sin traducir". Con `es-AR` sigue siendo "traducido".
- **`UserPage.test.tsx`:** con `es, en`, el aviso parcial va arriba de la lista.
- Los tests B4/B5 y F27 existentes siguen pasando sin cambios.
- Se corren `npm test`, `npm run typecheck` y `npm run lint`.
