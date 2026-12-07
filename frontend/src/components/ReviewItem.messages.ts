import { defineMessages } from "../i18n/messages";

/** Textos de `ReviewItem` (spec §8, D5). La etiqueta de la nota inferida por IA sale de `useVocabulary().ratingSourceLabel("llm")`. */
export const reviewItemMessages = defineMessages({
  /** Reseña sin nombre ni `user_id` (spec base I4). */
  anonymous: { en: "Anonymous user", es: "Usuario anónimo" },
  noComment: { en: "No comment", es: "Sin comentario" },
  noDate: { en: "No date", es: "Sin fecha" },
});
