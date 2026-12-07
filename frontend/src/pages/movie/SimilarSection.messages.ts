import { defineMessages } from "../../i18n/messages";

/** Textos de "Más como esta" (spec §10; glosario del cambio 01 §3.6). */
export const similarSectionMessages = defineMessages({
  title: { en: "More like this", es: "Más como esta" },
  loadError: { en: "We couldn't load similar movies.", es: "No pudimos cargar las películas similares." },
  /** `404`: la película no está en el modelo del recomendador. */
  none: { en: "There are no similar movies for this one.", es: "No hay películas similares para esta." },
});
