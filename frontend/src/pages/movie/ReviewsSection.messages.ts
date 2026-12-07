import { defineMessages } from "../../i18n/messages";

/** Textos de "Reseñas de la comunidad" (spec §8). */
export const reviewsSectionMessages = defineMessages({
  title: { en: "Community reviews", es: "Reseñas de la comunidad" },
  /** Total de reseñas, ya formateado ("25 reseñas"). */
  total: {
    en: (formatted: string, count: number) => `${formatted} ${count === 1 ? "review" : "reviews"}`,
    es: (formatted: string, count: number) => `${formatted} ${count === 1 ? "reseña" : "reseñas"}`,
  },
  /** Nombre accesible de la lista de reseñas. */
  list: { en: "Reviews", es: "Reseñas" },
  pagination: { en: "Review pages", es: "Páginas de reseñas" },
  empty: { en: "There are no reviews for this movie yet.", es: "Todavía no hay reseñas de esta película." },
  loadError: { en: "We couldn't load the reviews.", es: "No pudimos cargar las reseñas." },
  /** Falló una actualización pero ya hay reseñas en pantalla; `detail` es el motivo. */
  refreshError: {
    en: (detail: string) => `We couldn't refresh the reviews. ${detail}`,
    es: (detail: string) => `No pudimos actualizar las reseñas. ${detail}`,
  },
  /** La cantidad bajó y la página actual ya no existe. */
  pageMissing: { en: "This page doesn't exist", es: "Esta página no existe" },
  goToFirst: { en: "Go to page 1", es: "Ir a la página 1" },
});
