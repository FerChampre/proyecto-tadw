import { defineMessages } from "../../i18n/messages";

/** Textos de la ficha como pantalla: carga, error y "Película no encontrada" (spec §8, D2). */
export const moviePageMessages = defineMessages({
  loading: { en: "Loading movie…", es: "Cargando película…" },
  /** Título oculto de la pantalla de error (la ficha no cargó, no hay título que mostrar). */
  screenTitle: { en: "Movie", es: "Película" },
  loadError: { en: "We couldn't load the movie.", es: "No pudimos cargar la película." },
  backToCatalog: { en: "Back to the catalog", es: "Volver al catálogo" },
  notFoundTitle: { en: "Movie not found", es: "Película no encontrada" },
  notFoundMessage: {
    en: "The address may be misspelled, or the movie may have been removed from the catalog.",
    es: "Puede que la dirección esté mal escrita, o que la película se haya quitado del catálogo.",
  },
});
