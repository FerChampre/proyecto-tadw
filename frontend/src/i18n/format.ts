import { useMemo } from "react";
import { formatCount, formatDateTime, formatQuantity, formatRating, formatReleased, formatReviewDate, formatRuntime } from "../lib/format";
import { LOCALES, type Lang } from "./lang";
import { useLang } from "./LangProvider";

/** Las funciones de `lib/format.ts` ya atadas a un idioma (sin React: para los tests y el código puro). */
export function createFormat(lang: Lang) {
  const locale = LOCALES[lang];
  return {
    lang,
    locale,
    formatReleased: (iso: string | null | undefined) => formatReleased(iso, locale),
    formatReviewDate: (iso: string | null | undefined, timeZone?: string) => formatReviewDate(iso, locale, timeZone),
    formatDateTime: (iso: string | null | undefined, timeZone?: string) => formatDateTime(iso, locale, timeZone),
    formatRuntime: (minutes: number | null | undefined) => formatRuntime(minutes, lang),
    formatRating: (rating: number | null | undefined) => formatRating(rating, locale),
    formatCount: (value: number | null | undefined) => formatCount(value, locale),
    formatQuantity: (count: number, singular: string, plural: string) => formatQuantity(count, singular, plural, locale),
  };
}

export type Format = ReturnType<typeof createFormat>;

/** Formatos del idioma actual (`en-US` o `es-AR`, spec §3.4). */
export function useFormat(): Format {
  const lang = useLang();
  return useMemo(() => createFormat(lang), [lang]);
}
