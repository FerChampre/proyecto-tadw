import { parsePage } from "./pageParam";

/**
 * Parámetros del catálogo en la URL: `/?q=matrix&genre=Drama&page=2` (spec §7, plan §3.4).
 *
 * Se leen con `searchParams.get()` (si un parámetro se repite, vale el primero) y se normalizan
 * para que el backend nunca responda `400`: una página inválida pasa a 1 y un género que no está
 * en la lista de `GET /api/genres` se ignora. La query al backend y la de la URL se arman
 * siempre con estos valores ya leídos, nunca copiando la de la URL.
 */

export interface CatalogParams {
  /** Búsqueda en el título, sin espacios al inicio ni al final; `""` si no hay. */
  q: string;
  /** Un género de la lista cerrada, o `null`. */
  genre: string | null;
  /** Entero ≥ 1. */
  page: number;
}

export const DEFAULT_CATALOG_PARAMS: CatalogParams = { q: "", genre: null, page: 1 };

/**
 * Lee los parámetros del catálogo. `genres` es la lista de `GET /api/genres`; mientras no llegó
 * (`undefined`), el género no se usa (el pedido del catálogo la espera, plan §3.2).
 */
export function parseCatalogParams(search: URLSearchParams, genres: readonly string[] | null | undefined): CatalogParams {
  const q = (search.get("q") ?? "").trim();
  const rawGenre = search.get("genre");
  const genre = rawGenre != null && genres?.includes(rawGenre) ? rawGenre : null;
  return { q, genre, page: parsePage(search.get("page")) };
}

/**
 * Query de la URL del catálogo (`""` o `"?q=…&genre=…&page=…"`), sin los valores por defecto:
 * sin búsqueda no va `q`, sin género no va `genre` y la página 1 no va.
 */
export function catalogSearch(params: CatalogParams): string {
  const search = new URLSearchParams();
  const q = params.q.trim();
  if (q !== "") search.set("q", q);
  if (params.genre) search.set("genre", params.genre);
  if (params.page > 1) search.set("page", String(params.page));
  const text = search.toString();
  return text ? `?${text}` : "";
}

/** Si hay búsqueda o filtro de género ("Recomendadas para vos" no se muestra, F14). */
export function hasCatalogFilters(params: Pick<CatalogParams, "q" | "genre">): boolean {
  return params.q !== "" || params.genre != null;
}
