import { defineMessages } from "../../i18n/messages";

/**
 * Textos de la pantalla de inicio (cambio 01, spec §5.5, glosario §3.6). Cada texto tiene sus dos
 * idiomas juntos; los textos con datos reciben los datos ya formateados y arman la oración
 * completa en cada idioma (no se pegan fragmentos).
 */
export const homeMessages = defineMessages({
  /** `h1` de la pantalla (solo para lectores de pantalla). */
  pageTitle: { en: "Home", es: "Inicio" },

  // --- Destacada (spec §5.5, V1, V5) -------------------------------------------------------
  /** Motivo de la destacada con `strategy: "personalized"`. */
  reasonPersonalized: {
    en: (name: string) => `Picked for ${name} based on their reviews`,
    es: (name: string) => `Elegida para ${name} según sus reseñas`,
  },
  /** Motivo de la destacada con `strategy: "popular_fallback"` (glosario). */
  reasonPopular: { en: "Popular on DCIC-Flix26", es: "Populares en DCIC-Flix26" },
  imdbRating: { en: "IMDb rating", es: "Rating de IMDb" },
  viewDetails: { en: "View details", es: "Ver ficha" },
  rateIt: { en: "Rate it", es: "Calificar" },

  // --- Bienvenida (spec §5.5, V2, V3) ------------------------------------------------------
  welcomeTitle: { en: "Find your next movie", es: "Encontrá tu próxima película" },
  welcomeText: {
    en: "Browse the catalog, read what others think and rate the movies you've watched.",
    es: "Explorá el catálogo, leé lo que opinan los demás y calificá las películas que viste.",
  },
  chooseUser: { en: "Choose a user", es: "Elegir usuario" },

  // --- "Recomendadas para vos" (spec §10, glosario) ----------------------------------------
  recommendedTitle: { en: "Recommended for you", es: "Recomendadas para vos" },
  popularTitle: { en: "Popular on DCIC-Flix26", es: "Populares en DCIC-Flix26" },
  popularNote: {
    en: (name: string) => `We don't have enough reviews from ${name} to personalize yet`,
    es: (name: string) => `Todavía no hay suficientes reseñas de ${name} para personalizar`,
  },
  noUserRecommendations: {
    en: "Choose a user to see personalized recommendations.",
    es: "Elegí un usuario para ver recomendaciones personalizadas.",
  },
  recommendationsError: { en: "We couldn't load the recommendations.", es: "No pudimos cargar las recomendaciones." },

  // --- Géneros y catálogo (spec §5.5, §7) --------------------------------------------------
  genresTitle: { en: "Browse by genre", es: "Explorar por género" },
  catalogTitle: { en: "All movies, A–Z", es: "Todo el catálogo, de la A a la Z" },
  /** Título con búsqueda; el género solo se muestra con su etiqueta, sin texto alrededor. */
  searchResultsTitle: {
    en: (q: string) => `Results for “${q}”`,
    es: (q: string) => `Resultados para «${q}»`,
  },
  /** Título con género y búsqueda: "Ciencia ficción: resultados para «matrix»". */
  genreSearchResultsTitle: {
    en: (genre: string, q: string) => `${genre}: results for “${q}”`,
    es: (genre: string, q: string) => `${genre}: resultados para «${q}»`,
  },
  /** Sin filtros: cuántos títulos tiene el catálogo. `count` decide el plural; `formatted` es la cifra. */
  titlesCount: {
    en: (count: number, formatted: string) => (count === 1 ? "1 title" : `${formatted} titles`),
    es: (count: number, formatted: string) => (count === 1 ? "1 título" : `${formatted} títulos`),
  },
  /** Con filtros: "5 resultados para «love» en Drama" (el género va con su etiqueta, F26). */
  resultsCount: {
    en: (count: number, formatted: string, q: string, genre: string | null) =>
      `${count === 1 ? "1 result" : `${formatted} results`}${q ? ` for “${q}”` : ""}${genre ? ` in ${genre}` : ""}`,
    es: (count: number, formatted: string, q: string, genre: string | null) =>
      `${count === 1 ? "1 resultado" : `${formatted} resultados`}${q ? ` para «${q}»` : ""}${genre ? ` en ${genre}` : ""}`,
  },
  loadingSummary: { en: "Loading…", es: "Cargando…" },
  loadingCatalog: { en: "Loading catalog…", es: "Cargando catálogo…" },
  gridLabel: { en: "Catalog", es: "Catálogo" },
  paginationLabel: { en: "Catalog pages", es: "Páginas del catálogo" },
  loadError: { en: "We couldn't load the catalog.", es: "No pudimos cargar el catálogo." },

  // --- Estados vacíos (spec §7, C6, C7) ----------------------------------------------------
  noMovies: { en: "We couldn't find any movies", es: "No encontramos películas" },
  noMoviesFiltered: { en: "Try a different search or genre.", es: "Probá con otra búsqueda u otro género." },
  noMoviesEmpty: { en: "The catalog is still empty.", es: "El catálogo todavía está vacío." },
  clearFilters: { en: "Clear filters", es: "Limpiar filtros" },
  pageMissing: { en: "This page doesn't exist", es: "Esta página no existe" },
  pageMissingSingle: { en: "These results fit on a single page.", es: "Estos resultados entran en una sola página." },
  pageMissingMany: {
    en: (pages: number, formatted: string) => `These results have ${pages === 1 ? "1 page" : `${formatted} pages`}.`,
    es: (pages: number, formatted: string) => `Estos resultados tienen ${pages === 1 ? "1 página" : `${formatted} páginas`}.`,
  },
  goToFirstPage: { en: "Go to page 1", es: "Ir a la página 1" },
});
