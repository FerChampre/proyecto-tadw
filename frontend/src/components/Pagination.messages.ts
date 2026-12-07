import { defineMessages } from "../i18n/messages";

/** Textos de `Pagination` (spec §7, §8). */
export const paginationMessages = defineMessages({
  label: { en: "Pagination", es: "Paginación" },
  previous: { en: "Previous", es: "Anterior" },
  next: { en: "Next", es: "Siguiente" },
  pageOf: {
    en: (page: string, total: string) => `Page ${page} of ${total}`,
    es: (page: string, total: string) => `Página ${page} de ${total}`,
  },
});
