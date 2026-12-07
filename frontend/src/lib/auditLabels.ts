import type { AuditSummaryRow } from "../api/types";
import { LOCALES, type Lang } from "../i18n/lang";
import { summaryRowLabel } from "../i18n/vocabulary";

/**
 * Orden del resumen de `/audit` y formato de `before`/`after` (spec §11). Funciones puras
 * (nivel 1). Las etiquetas de los códigos están en `i18n/vocabulary.ts`.
 */

/** Filas del resumen ordenadas por cantidad (descendente) y, a igual cantidad, por etiqueta (spec §11). */
export function sortSummaryRows<T extends Pick<AuditSummaryRow, "category" | "action" | "count">>(rows: readonly T[], lang: Lang): T[] {
  const collator = new Intl.Collator(LOCALES[lang]);
  return [...rows].sort(
    (a, b) => b.count - a.count || collator.compare(summaryRowLabel(a.category, a.action, lang), summaryRowLabel(b.category, b.action, lang)),
  );
}

/**
 * Valor de "Antes" o "Después" tal como vino (F16): los textos entre comillas (así se ven los
 * espacios sobrantes), los números tal cual, las listas y los objetos como JSON con sangría, y
 * `null` como "—".
 */
export function formatAuditValue(value: unknown): string {
  if (value === null || value === undefined) return "—";
  if (typeof value === "string") return `"${value}"`;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  return JSON.stringify(value, null, 2) ?? String(value);
}
