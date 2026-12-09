import { defineMessages } from "../i18n/messages";

/** Textos del aviso de idioma del contenido (spec del cambio §4.3, F27). */
export const contentLanguageMessages = defineMessages({
  translated: { en: "Translated with AI", es: "Traducido con IA" },
  /** Solo se muestra con la interfaz en español; el inglés existe porque todo texto tiene sus dos versiones. */
  partial: {
    en: "Some texts are shown in English: they couldn't be translated.",
    es: "Algunos textos se muestran en inglés: no se pudieron traducir.",
  },
  /** Solo se muestra con la interfaz en español; el inglés existe porque todo texto tiene sus dos versiones. */
  untranslated: {
    en: "Shown in English: the translation isn't available right now.",
    es: "Se muestra en inglés: la traducción no está disponible en este momento.",
  },
});
