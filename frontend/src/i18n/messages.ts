import { useMemo } from "react";
import type { Lang } from "./lang";
import { useLang } from "./LangProvider";

/**
 * Textos de la interfaz con sus dos idiomas juntos (cambio 01, spec §3.3, F23, plan §3).
 *
 *   export const movieMessages = defineMessages({
 *     readMore: { en: "Read full synopsis", es: "Leer sinopsis completa" },
 *     pageOf: {
 *       en: (page: number, total: number) => `Page ${page} of ${total}`,
 *       es: (page: number, total: number) => `Página ${page} de ${total}`,
 *     },
 *   });
 *   const t = useMessages(movieMessages);
 *   t.readMore;        // string en el idioma actual
 *   t.pageOf(2, 798);  // función con la firma de `en`
 *
 * No hay librería: la completitud la controlan los tipos (L13) y los formatos y plurales salen de
 * `Intl` dentro de la función de cada idioma.
 */

/** Un texto es un string o una función de datos a string (los textos con parámetros). */
// oxlint-disable-next-line typescript/no-explicit-any
type Text = string | ((...args: any[]) => string);

type Entry = { en: Text; es: Text };

/** `es` tiene que tener el mismo tipo que `en`: un string, o una función con los mismos parámetros. */
type SameShape<E, S> = E extends string
  ? S extends string
    ? true
    : false
  : E extends (...args: infer EA) => string
    ? S extends (...args: infer SA) => string
      ? [SA] extends [EA]
        ? [EA] extends [SA]
          ? true
          : false
        : false
      : false
    : false;

/** Lo que `defineMessages` acepta: cada clave con `en` y `es` del mismo tipo (si no, la clave pasa a `never`). */
type Checked<D extends Record<string, Entry>> = {
  [K in keyof D]: SameShape<D[K]["en"], D[K]["es"]> extends true ? D[K] : never;
};

/** Los dos idiomas de cada clave, tal como se definieron. */
export type Messages<D extends Record<string, Entry> = Record<string, Entry>> = D;

/** El valor de una clave en un idioma: los strings se ensanchan (`"x"` → `string`). */
export type Resolved<D extends Record<string, Entry>> = {
  [K in keyof D]: D[K]["en"] extends string ? string : D[K]["en"];
};

/**
 * Identidad en tiempo de ejecución. En los tipos obliga a que cada clave tenga `en` y `es`, y a
 * que `es` sea del mismo tipo que `en` (texto, o una función con los mismos parámetros).
 * Si falta un idioma o la firma no coincide, `npm run typecheck` falla (L13).
 */
export function defineMessages<const D extends Record<string, Entry>>(messages: D & Checked<D>): D {
  return messages;
}

/** Los textos en el idioma `lang`, para los tests y las funciones puras que reciben `lang`. */
export function resolveMessages<D extends Record<string, Entry>>(messages: D, lang: Lang): Resolved<D> {
  const resolved: Record<string, Text> = {};
  for (const key of Object.keys(messages)) resolved[key] = messages[key][lang];
  return resolved as Resolved<D>;
}

/** Los textos en el idioma actual (`useLang()`). */
export function useMessages<D extends Record<string, Entry>>(messages: D): Resolved<D> {
  const lang = useLang();
  return useMemo(() => resolveMessages(messages, lang), [messages, lang]);
}
