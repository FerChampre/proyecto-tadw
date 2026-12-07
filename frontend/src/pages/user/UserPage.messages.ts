import { defineMessages } from "../../i18n/messages";

/** Textos de `/users/:userId` (spec §6.1). */
export const userPageMessages = defineMessages({
  documentTitle: { en: (name: string) => `Reviews by ${name}`, es: (name: string) => `Reseñas de ${name}` },
  /** Nombre accesible de la lista de reseñas. */
  listLabel: { en: (name: string) => `Reviews by ${name}`, es: (name: string) => `Reseñas de ${name}` },
  activeUser: { en: "Active user", es: "Usuario activo" },
  /** `formatted` ya viene con separador de miles; `count` decide el plural. */
  reviewCount: {
    en: (count: number, formatted: string) => `${formatted} ${count === 1 ? "review" : "reviews"}`,
    es: (count: number, formatted: string) => `${formatted} ${count === 1 ? "reseña" : "reseñas"}`,
  },
  sectionTitle: { en: "Reviews", es: "Reseñas" },
  sectionDescription: {
    en: "Newest first. The recommender uses this history to personalize recommendations.",
    es: "Más recientes primero. Es el historial que usa el recomendador para personalizar las recomendaciones.",
  },
  empty: { en: "This user has no reviews yet.", es: "Todavía no hay reseñas de este usuario." },
  pageMissing: { en: "This page doesn't exist", es: "Esta página no existe" },
  pageMissingMessage: {
    en: (pages: number, formatted: string) => `This user has ${formatted} ${pages === 1 ? "page" : "pages"} of reviews.`,
    es: (pages: number, formatted: string) => `Este usuario tiene ${formatted} ${pages === 1 ? "página" : "páginas"} de reseñas.`,
  },
  goToFirstPage: { en: "Go to page 1", es: "Ir a la página 1" },
  refreshFailed: { en: "We couldn't refresh the reviews.", es: "No pudimos actualizar las reseñas." },
  paginationLabel: { en: "Review pages", es: "Páginas de reseñas" },
  notFoundTitle: { en: "User not found", es: "Usuario no encontrado" },
  notFoundBefore: { en: "There's no user with the ID ", es: "No hay ningún usuario con el ID " },
  notFoundAfter: { en: ".", es: "." },
  backToCatalog: { en: "Back to the catalog", es: "Volver al catálogo" },
  /** Título de la película de una reseña (spec §6.1). */
  movieLoading: { en: "Loading movie…", es: "Cargando película…" },
  movieUnavailable: { en: "Movie unavailable", es: "Película no disponible" },
  viewMovie: { en: "View movie", es: "Ver la película" },
});
