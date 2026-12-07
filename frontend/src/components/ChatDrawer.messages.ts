import { defineMessages } from "../i18n/messages";

/** Textos del panel lateral del asistente cinéfilo (`ChatDrawer`). */
export const chatDrawerMessages = defineMessages({
  title: { en: "Movie assistant", es: "Asistente cinéfilo" },
  aiBadge: { en: "AI", es: "IA" },
  close: { en: "Close assistant", es: "Cerrar asistente" },
  clear: { en: "Clear chat", es: "Limpiar charla" },
  personalizedFor: {
    en: (name: string) => `Personalized for ${name}`,
    es: (name: string) => `Personalizado para ${name}`,
  },
  notReady: {
    en: "The assistant activates as soon as catalog indexing finishes.",
    es: "El asistente se habilita apenas termine la indexación del catálogo.",
  },
  welcome: {
    en: "Ask me for recommendations by genre, decade, plot themes, or compare titles in the DCIC-Flix26 catalog.",
    es: "Pedime recomendaciones por género, década, temática o compará películas del catálogo de DCIC-Flix26.",
  },
  suggestionsLabel: { en: "Suggested prompts", es: "Sugerencias para empezar" },
  suggestion1: {
    en: "Recommend 90s sci-fi with a plot twist",
    es: "Recomiéndame ciencia ficción de los 90 con un giro inesperado",
  },
  suggestion2: {
    en: "What do Inception and Interstellar have in common?",
    es: "¿Qué tienen en común Inception e Interstellar?",
  },
  suggestion3Personal: {
    en: "Recommend something for my taste",
    es: "Recomiéndame algo según mis gustos",
  },
  suggestion3Generic: {
    en: "Great thrillers with strong suspense",
    es: "Buenos thrillers con mucho suspenso",
  },
  transcriptLabel: { en: "Conversation", es: "Conversación" },
  thinking: { en: "Thinking…", es: "Pensando…" },
  inputLabel: { en: "Message for the movie assistant", es: "Mensaje para el asistente cinéfilo" },
  placeholderReady: { en: "Ask about a movie, genre, or theme…", es: "Preguntá por una película, género o tema…" },
  placeholderDisabled: { en: "Waiting for indexing…", es: "Esperando indexación…" },
  send: { en: "Send", es: "Enviar" },
  retry: { en: "Retry", es: "Reintentar" },
  errorNotReady: {
    en: "The assistant is still finishing indexing. Try again in a few seconds.",
    es: "El asistente todavía está terminando de indexar. Probá en unos segundos.",
  },
  errorUnavailable: {
    en: "Could not reach the assistant right now. Try again in a moment.",
    es: "No pudimos conectar con el asistente en este momento. Probá de nuevo en un instante.",
  },
  errorInvalid: {
    en: "The message could not be processed. Check the text and try again.",
    es: "No se pudo procesar el mensaje. Revisá el texto e intentá de nuevo.",
  },
  errorGeneric: {
    en: "Something went wrong while answering. Try again.",
    es: "Ocurrió un problema al responder. Intentá de nuevo.",
  },
});
