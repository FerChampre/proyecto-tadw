import { defineMessages } from "../../i18n/messages";

/**
 * Textos del formulario de voto y reseña (spec §9; glosario del cambio 01 §3.6). Los mensajes de
 * error por campo (`rating`, `comment`, `user_id`) y los motivos de espera salen de
 * `useVocabulary()`; el texto de "Consultando el estado del sistema…" también.
 */
export const reviewFormMessages = defineMessages({
  title: { en: "Your review", es: "Tu reseña" },
  noUser: { en: "Choose a user to publish a review.", es: "Elegí un usuario para publicar una reseña." },
  chooseUser: { en: "Choose a user", es: "Elegir usuario" },
  /** Va seguido del nombre del usuario activo. */
  publishingAs: { en: "Publishing as", es: "Publicás como" },
  change: { en: "Change", es: "Cambiar" },
  changeUser: { en: "Change user", es: "Cambiar usuario" },
  rating: { en: "Rating", es: "Nota" },
  comment: { en: "Comment", es: "Comentario" },
  commentPlaceholder: { en: "What did you think?", es: "¿Qué te pareció?" },
  commentEmpty: { en: "The comment can't be empty.", es: "El comentario no puede quedar vacío." },
  commentTooLong: {
    en: (max: number) => `The comment can have at most ${max} characters.`,
    es: (max: number) => `El comentario puede tener como máximo ${max} caracteres.`,
  },
  /** "Publicar reseña": la acción y su confirmación usan la misma palabra (glosario). */
  publish: { en: "Publish review", es: "Publicar reseña" },
  replaces: {
    en: "If you already rated this movie with this user, the new review replaces the previous one.",
    es: "Si ya calificaste esta película con este usuario, la nueva reseña reemplaza a la anterior.",
  },
  /** Confirmación del `202`: la reseña se guarda de forma asincrónica (F7). */
  sent: {
    en: "Review sent. It will show up in a few seconds. Select “Refresh” to see it.",
    es: "Reseña enviada: aparece en unos segundos. Tocá «Actualizar» para verla.",
  },
  retry: { en: "We couldn't send your review. Try again in a few seconds.", es: "No pudimos enviar la reseña. Probá de nuevo en unos segundos." },
  invalid: { en: "We couldn't process your review. Check the details.", es: "No pudimos procesar la reseña. Revisá los datos." },
  movieGone: { en: "This movie is no longer available.", es: "Esta película ya no está disponible." },
});
