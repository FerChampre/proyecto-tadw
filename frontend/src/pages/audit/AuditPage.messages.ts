import { defineMessages } from "../../i18n/messages";

/**
 * Textos de `/audit` (spec §11; cambio 01 §3.5): cabecera, resumen y explorador. Las etiquetas de
 * categoría, acción, colección y origen salen de `i18n/vocabulary.ts`. Los datos (`before`,
 * `after`, `justification`) se muestran como están guardados, sin traducir (F28).
 */
export const auditMessages = defineMessages({
  // --- Página
  documentTitle: { en: "Audit", es: "Auditoría" },
  title: { en: "Curation audit", es: "Auditoría de la curación" },
  intro: {
    en: "Every correction the sanitizer made to the dataset: what was wrong, what it did, the value before and after and, for ratings the LLM resolved, the review it read and its justification.",
    es: "Cada corrección que hizo el sanitizador sobre el dataset: qué estaba mal, qué se hizo, el valor de antes y el de después y, en las notas que resolvió el LLM, la reseña que leyó y su justificación.",
  },

  // --- Resumen
  summaryTitle: { en: "Summary", es: "Resumen" },
  summaryLive: { en: "Updates automatically while curation runs.", es: "Se actualiza solo mientras avanza la curación." },
  summaryIdle: {
    en: "What curation fixed, grouped by category and action.",
    es: "Qué corrigió la curación, agrupado por categoría y acción.",
  },
  summaryRefreshFailed: { en: "We couldn't refresh the summary.", es: "No pudimos actualizar el resumen." },
  statRecords: { en: "Records", es: "Registros" },
  statRecordsHint: {
    en: "Changes the sanitizer made, one per field or document.",
    es: "Cambios que hizo el sanitizador, uno por campo o documento.",
  },
  statLast: { en: "Last record", es: "Último registro" },
  statLastHint: { en: "Local date and time.", es: "Fecha y hora local." },
  statLastNone: { en: "There are no records yet.", es: "Todavía no hay registros." },
  statLlm: { en: "Resolved by the LLM", es: "Resueltos por el LLM" },
  statLlmHint: {
    en: "Review ratings the local model imputed, with their justification.",
    es: "Notas de reseñas que imputó el modelo local, con su justificación.",
  },
  breakdownTitle: { en: "By category and action", es: "Por categoría y acción" },
  breakdownColumn: { en: "Records", es: "Registros" },
  breakdownLabel: { en: "Records by category and action", es: "Registros por categoría y acción" },
  breakdownNote: {
    en: "Counts are records, not documents: for example, “Duplicate movie” with “Merged” also includes fields filled in from a copy, so it isn't the number of deduplicated movies. Select a row to see its records in the explorer.",
    es: "Las cantidades son registros, no documentos: por ejemplo, «Película duplicada» con «Fusionado» incluye también los campos completados desde una copia, así que no es la cantidad de películas deduplicadas. Tocá una fila para ver sus registros en el explorador.",
  },
  unknownCode: {
    en: "Unknown code: you can't filter by it.",
    es: "Código desconocido: no se puede filtrar por él.",
  },
  /** `formatted` ya viene con separador de miles; `count` decide el plural. */
  records: {
    en: (count: number, formatted: string) => `${formatted} ${count === 1 ? "record" : "records"}`,
    es: (count: number, formatted: string) => `${formatted} ${count === 1 ? "registro" : "registros"}`,
  },
  emptyTitle: { en: "There are no audit records yet.", es: "Todavía no hay registros de auditoría." },
  emptyMessage: {
    en: "They appear as the sanitizer curates the catalog and reviews.",
    es: "Aparecen a medida que el sanitizador cura el catálogo y las reseñas.",
  },

  // --- Explorador
  explorerTitle: { en: "Record explorer", es: "Explorador de registros" },
  explorerDescription: {
    en: "Newest first. It doesn't refresh on its own, so rows don't move while you read.",
    es: "Del más reciente al más antiguo. No se actualiza solo, para que las filas no se muevan mientras leés.",
  },
  explorerRefreshFailed: { en: "We couldn't refresh the records.", es: "No pudimos actualizar los registros." },
  filterCategory: { en: "Category", es: "Categoría" },
  filterCategoryAll: { en: "All categories", es: "Todas las categorías" },
  filterAction: { en: "Action", es: "Acción" },
  filterActionAll: { en: "All actions", es: "Todas las acciones" },
  filterCollection: { en: "Collection", es: "Colección" },
  filterCollectionAll: { en: "All collections", es: "Todas las colecciones" },
  filterSource: { en: "Source", es: "Origen" },
  filterSourceAll: { en: "All sources", es: "Todos los orígenes" },
  filterDocument: { en: "Document", es: "Documento" },
  documentPlaceholder: { en: "24-character ID", es: "ID de 24 caracteres" },
  documentApply: { en: "Filter", es: "Filtrar" },
  documentClear: { en: "Remove the document filter", es: "Quitar el filtro de documento" },
  documentError: {
    en: "Enter a 24-character hexadecimal ID (0-9 and a-f).",
    es: "Tiene que ser un ID de 24 caracteres hexadecimales (0-9 y a-f).",
  },
  documentInvalidTitle: { en: "Check the document", es: "Revisá el documento" },
  documentInvalidMessage: {
    en: "Fix the document ID (or remove it) to see the records.",
    es: "Corregí el ID del documento (o quitalo) para ver los registros.",
  },
  showing: {
    en: (from: string, to: string) => `Showing ${from}–${to} of`,
    es: (from: string, to: string) => `Mostrando ${from}–${to} de`,
  },
  clearFilters: { en: "Clear filters", es: "Limpiar filtros" },
  noMatchTitle: { en: "No records match these filters", es: "No hay registros para estos filtros" },
  noMatchMessage: { en: "Try other filters or clear them.", es: "Probá con otros filtros o limpialos." },
  pageMissing: { en: "This page doesn't exist", es: "Esta página no existe" },
  pageMissingMessage: {
    en: (pages: number, formatted: string) => `With these filters there ${pages === 1 ? "is" : "are"} ${formatted} ${pages === 1 ? "page" : "pages"} of records.`,
    es: (pages: number, formatted: string) => `Con estos filtros hay ${formatted} ${pages === 1 ? "página" : "páginas"} de registros.`,
  },
  goToFirstPage: { en: "Go to page 1", es: "Ir a la página 1" },
  paginationLabel: { en: "Record pages", es: "Páginas de registros" },
  tableCaption: {
    en: "Audit records, newest to oldest",
    es: "Registros de auditoría, del más reciente al más antiguo",
  },
  columnDetail: { en: "Details", es: "Detalle" },
  columnDateTime: { en: "Date and time", es: "Fecha y hora" },
  columnCategory: { en: "Category", es: "Categoría" },
  columnAction: { en: "Action", es: "Acción" },
  columnCollection: { en: "Collection", es: "Colección" },
  columnDocument: { en: "Document", es: "Documento" },
  columnField: { en: "Field", es: "Campo" },
  columnSource: { en: "Source", es: "Origen" },

  // --- Fila y detalle
  toggleDetail: { en: "View record details", es: "Ver detalle del registro" },
  viewMovie: { en: "View the movie page", es: "Ver la ficha de la película" },
  movieRemoved: { en: "This movie was removed: it no longer has a page.", es: "Esta película se eliminó: ya no tiene ficha." },
  wholeDocument: { en: "The whole document", es: "El documento entero" },
  before: { en: "Before", es: "Antes" },
  after: { en: "After", es: "Después" },
  llmInput: { en: "Review the LLM rated", es: "Reseña que calificó el LLM" },
  justificationLlm: { en: "LLM justification", es: "Justificación del LLM" },
  justification: { en: "Justification", es: "Justificación" },
  keptMovieBefore: { en: "The movie kept is ", es: "Se conserva la película " },
  keptMovieAfter: { en: ".", es: "." },
  recordId: { en: "Record", es: "Registro" },
  codes: { en: "Codes", es: "Códigos" },
});
