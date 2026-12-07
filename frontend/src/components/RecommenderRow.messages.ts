import { defineMessages } from "../i18n/messages";

/** Textos de `RecommenderRow` (spec §10). */
export const recommenderRowMessages = defineMessages({
  loading: { en: "Loading…", es: "Cargando…" },
  retrying: { en: "Loading recommendations…", es: "Cargando recomendaciones…" },
  empty: { en: "No recommendations right now.", es: "No hay recomendaciones por ahora." },
});
