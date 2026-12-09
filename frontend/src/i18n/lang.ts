/**
 * Idioma de la interfaz: lo decide la cookie `lang` (cambio 01, spec §3.1, F21, F22).
 * La URL no lleva el idioma. Sin cookie, o con cualquier valor que no sea `es`, es inglés.
 *
 * `parseLangCookie` es pura (nivel 1); `readLangCookie` y `writeLangCookie` tocan `document.cookie`.
 */

export type Lang = "en" | "es";

/** Locale de `Intl` de cada idioma (spec §3.4, F24). */
export const LOCALES = { en: "en-US", es: "es-AR" } as const satisfies Record<Lang, string>;

/** Nombre de la cookie con el idioma (spec §3.1, §4.1). Es la misma que lee el backend. */
export const LANG_COOKIE = "lang";

/** Evento de `window` con que `writeLangCookie` avisa que cambió el idioma (plan §4.2). */
export const LANG_CHANGE_EVENT = "dcicflix:langchange";

/**
 * Idioma de un string con formato de `document.cookie` (`"a=1; lang=es"`). Solo el **primer**
 * valor de `lang` cuenta (spec §3.1, L15).
 */
export function parseLangCookie(cookie: string | null | undefined): Lang {
  for (const part of (cookie ?? "").split(";")) {
    const at = part.indexOf("=");
    if (at < 0) continue;
    if (part.slice(0, at).trim() === LANG_COOKIE) return part.slice(at + 1).trim() === "es" ? "es" : "en";
  }
  return "en";
}

/** Idioma de la cookie del documento; `"en"` fuera del navegador. */
export function readLangCookie(): Lang {
  if (typeof document === "undefined") return "en";
  return parseLangCookie(document.cookie);
}

/**
 * Guarda la elección (spec §3.1): en español, la cookie dura un año; en inglés se borra. Avisa a
 * la pestaña con un evento propio (el evento `storage` no existe para cookies).
 */
export function writeLangCookie(lang: Lang): void {
  if (typeof document === "undefined") return;
  document.cookie =
    lang === "es" ? `${LANG_COOKIE}=es; Path=/; Max-Age=31536000; SameSite=Strict` : `${LANG_COOKIE}=; Path=/; Max-Age=0; SameSite=Strict`;
  window.dispatchEvent(new Event(LANG_CHANGE_EVENT));
}
