/** Utilidades de texto puras (nivel 1). */

/** Máximo del comentario de una reseña, en *code points* (RF-BE-04, spec §9). */
export const COMMENT_MAX_CODE_POINTS = 2000;

/**
 * Largo en *code points*, como lo cuenta el backend (`utf8.RuneCountInString`), no en
 * unidades UTF-16: un emoji como "😀" cuenta 1, aunque `"😀".length` sea 2 (spec §9, R5).
 */
export function codePointLength(text: string): number {
  let count = 0;
  for (const _ of text) count++;
  return count;
}

/**
 * Normaliza para buscar: sin diacríticos y en minúsculas ("Pérez" → "perez"), así la búsqueda
 * no distingue mayúsculas ni acentos (spec §6, plan §3.5).
 */
export function normalizeForSearch(text: string): string {
  return text.normalize("NFD").replace(/\p{Diacritic}/gu, "").toLowerCase();
}

/** `true` si `query` (ya escrita por el usuario) aparece como subcadena en alguno de los campos. */
export function matchesSearch(query: string, ...fields: Array<string | null | undefined>): boolean {
  const needle = normalizeForSearch(query.trim());
  if (needle === "") return true;
  return fields.some((field) => field != null && normalizeForSearch(field).includes(needle));
}

/** Lista para mostrar: sin `null`, sin vacíos y sin espacios sobrantes. `[]` si no viene nada. */
export function cleanList(values: ReadonlyArray<string | null | undefined> | null | undefined): string[] {
  if (!Array.isArray(values)) return [];
  return values.filter((value): value is string => typeof value === "string" && value.trim() !== "").map((value) => value.trim());
}

/** Texto para mostrar, o `null` si viene `null`, vacío o solo con espacios. */
export function cleanText(value: string | null | undefined): string | null {
  if (typeof value !== "string") return null;
  return value.trim() === "" ? null : value;
}

/** Iniciales de las dos primeras palabras, para el avatar del usuario: "Juan Pérez" → "JP". */
export function initials(name: string): string {
  return name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((part) => part.charAt(0).toUpperCase())
    .join("");
}
