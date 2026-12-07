import type { Lang } from "../i18n/lang";
import { defineMessages, resolveMessages } from "../i18n/messages";

/**
 * Formato de fechas, duraciones y números según el idioma (spec §3.4, F24, plan §4.6): cada
 * función recibe el `locale` de `Intl` (`LOCALES`: `en-US` o `es-AR`). Devuelve `null` si el dato
 * falta o es inválido, para que la pantalla lo omita. Los componentes usan `useFormat()`
 * (`i18n/format.ts`), que ya las ata al idioma actual.
 * El parámetro `timeZone` existe para los tests; en la aplicación se usa la hora local.
 */

function parseDate(iso: string | null | undefined): Date | null {
  if (typeof iso !== "string" || iso.trim() === "") return null;
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? null : date;
}

/**
 * `released` es una fecha sin hora (medianoche UTC) y se muestra en UTC, para que no salga el
 * día anterior (F15, D8): `"2002-10-01T00:00:00Z"` → `"1 de octubre de 2002"` / `"October 1, 2002"`.
 */
export function formatReleased(iso: string | null | undefined, locale: string): string | null {
  const date = parseDate(iso);
  return date ? new Intl.DateTimeFormat(locale, { dateStyle: "long", timeZone: "UTC" }).format(date) : null;
}

/**
 * Fecha de una reseña: sin hora, en la hora local (spec Q4). Una reseña enviada a las 22:00 de
 * Argentina (01:00Z del día siguiente) sale con la fecha argentina: `"6 dic 2026"` / `"Dec 6, 2026"`.
 */
export function formatReviewDate(iso: string | null | undefined, locale: string, timeZone?: string): string | null {
  const date = parseDate(iso);
  return date ? new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone }).format(date) : null;
}

/**
 * Fecha y hora de la auditoría, en la hora local (spec Q4). Los dos idiomas usan las mismas
 * opciones de `Intl`, fecha media y hora corta (cambio 01 §3.4): `"Dec 6, 2026, 3:17 AM"` en
 * inglés y `"6 dic 2026, 3:17 a. m."` en español (ya no el formato numérico de la base).
 */
export function formatDateTime(iso: string | null | undefined, locale: string, timeZone?: string): string | null {
  const date = parseDate(iso);
  if (!date) return null;
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short", timeZone }).format(date);
}

/** La duración es un mensaje con parámetros: el orden y la separación cambian entre idiomas. */
const runtimeMessages = defineMessages({
  hoursMinutes: {
    en: (hours: number, minutes: number) => `${hours}h ${minutes}m`,
    es: (hours: number, minutes: number) => `${hours} h ${minutes} min`,
  },
  hours: { en: (hours: number) => `${hours}h`, es: (hours: number) => `${hours} h` },
  minutes: { en: (minutes: number) => `${minutes}m`, es: (minutes: number) => `${minutes} min` },
});

/** Duración en minutos: `90` → `"1 h 30 min"` / `"1h 30m"`, `45` → `"45 min"` / `"45m"`, `120` → `"2 h"` / `"2h"`. */
export function formatRuntime(minutes: number | null | undefined, lang: Lang): string | null {
  if (typeof minutes !== "number" || !Number.isFinite(minutes) || minutes <= 0) return null;
  const t = resolveMessages(runtimeMessages, lang);
  const total = Math.round(minutes);
  const hours = Math.floor(total / 60);
  const rest = total % 60;
  if (hours === 0) return t.minutes(rest);
  return rest === 0 ? t.hours(hours) : t.hoursMinutes(hours, rest);
}

const numberFormats = new Map<string, Intl.NumberFormat>();

function numberFormat(locale: string, options?: Intl.NumberFormatOptions): Intl.NumberFormat {
  const key = `${locale}|${options ? JSON.stringify(options) : ""}`;
  let format = numberFormats.get(key);
  if (!format) {
    format = new Intl.NumberFormat(locale, options);
    numberFormats.set(key, format);
  }
  return format;
}

/** Rating de IMDb con un decimal: `6.5` → `"6,5"` / `"6.5"`, `8` → `"8,0"` / `"8.0"`. */
export function formatRating(rating: number | null | undefined, locale: string): string | null {
  return typeof rating === "number" && Number.isFinite(rating)
    ? numberFormat(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(rating)
    : null;
}

/** Enteros con separador de miles: `1234567` → `"1.234.567"` / `"1,234,567"`. */
export function formatCount(value: number | null | undefined, locale: string): string | null {
  return typeof value === "number" && Number.isFinite(value) ? numberFormat(locale).format(value) : null;
}

/** Cantidad con su sustantivo: `1` → `"1 reseña"`, `19145` → `"19.145 títulos"`. */
export function formatQuantity(count: number, singular: string, plural: string, locale: string): string {
  return `${formatCount(count, locale) ?? String(count)} ${count === 1 ? singular : plural}`;
}

/** Cantidad de páginas: ⌈total / tamaño⌉, como mínimo 1 (spec §7). */
export function totalPages(total: number, pageSize: number): number {
  if (!Number.isFinite(total) || total <= 0 || pageSize <= 0) return 1;
  return Math.ceil(total / pageSize);
}
