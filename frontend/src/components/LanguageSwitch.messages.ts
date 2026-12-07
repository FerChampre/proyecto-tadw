import { defineMessages } from "../i18n/messages";

/**
 * Textos de `LanguageSwitch` (spec §3.2). Cada idioma se muestra en su propio idioma, así que
 * su nombre y su código son iguales en los dos.
 */
export const languageSwitchMessages = defineMessages({
  label: { en: "Language", es: "Idioma" },
  english: { en: "English", es: "English" },
  spanish: { en: "Español", es: "Español" },
  englishCode: { en: "EN", es: "EN" },
  spanishCode: { en: "ES", es: "ES" },
});
