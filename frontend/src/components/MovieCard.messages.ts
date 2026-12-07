import { defineMessages } from "../i18n/messages";

/** Textos de `MovieCard` (spec §7, F33). */
export const movieCardMessages = defineMessages({
  /**
   * Descripción accesible de la tarjeta, con los datos que se ven: "1999, IMDb 8,7". Cada dato
   * puede faltar (`null`); sin ninguno, queda vacía.
   */
  description: {
    en: (year: string | null, rating: string | null) => [year, rating ? `IMDb rating ${rating}` : null].filter(Boolean).join(", "),
    es: (year: string | null, rating: string | null) => [year, rating ? `IMDb ${rating}` : null].filter(Boolean).join(", "),
  },
});
