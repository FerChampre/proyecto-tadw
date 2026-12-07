import { defineMessages } from "../i18n/messages";

/** Textos de `Stars` y `StarsInput` (spec §8, §9). */
export const starsMessages = defineMessages({
  noRating: { en: "No rating", es: "Sin nota" },
  /** Nombre de la nota de solo lectura: "4 de 5 estrellas". */
  outOfFive: {
    en: (value: number) => (value === 1 ? "1 out of 5 stars" : `${value} out of 5 stars`),
    es: (value: number) => (value === 1 ? "1 de 5 estrellas" : `${value} de 5 estrellas`),
  },
  /** Nombre de cada opción del grupo: "3 estrellas". */
  option: {
    en: (value: number) => (value === 1 ? "1 star" : `${value} stars`),
    es: (value: number) => (value === 1 ? "1 estrella" : `${value} estrellas`),
  },
  legend: { en: "Rating", es: "Nota" },
});
