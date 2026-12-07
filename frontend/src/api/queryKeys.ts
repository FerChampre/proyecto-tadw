import { queryOptions } from "@tanstack/react-query";
import type { Lang } from "../i18n/lang";
import { getUsers } from "./endpoints";

/**
 * Claves de TanStack Query. Los prefijos (`["movieReviews", movieId]`, `["userReviews", userId]`)
 * sirven para invalidar todas las páginas de un listado a la vez (plan §3.2).
 *
 * **Las consultas cuyo contenido cambia con el idioma llevan `lang` como último elemento**
 * (cambio 01, spec §4.2, plan §4.5): cada idioma tiene su caché y al volver a uno ya visto se
 * muestra enseguida. El estado, los usuarios y la auditoría no cambian con el idioma, así que su
 * clave no lo lleva: el pedido usa el idioma vigente al hacerse (`useGetLang()`).
 */
export const queryKeys = {
  status: ["status"] as const,
  users: ["users"] as const,
  genres: (lang: Lang) => ["genres", lang] as const,
  movies: (params: { q: string | null; genre: string | null; page: number; pageSize: number }, lang: Lang) =>
    ["movies", params, lang] as const,
  movie: (movieId: string, lang: Lang) => ["movie", movieId, lang] as const,
  movieReviewsAll: (movieId: string) => ["movieReviews", movieId] as const,
  movieReviews: (movieId: string, page: number, pageSize: number, lang: Lang) =>
    ["movieReviews", movieId, { page, pageSize }, lang] as const,
  userReviewsAll: (userId: string) => ["userReviews", userId] as const,
  userReviews: (userId: string, page: number, pageSize: number, lang: Lang) =>
    ["userReviews", userId, { page, pageSize }, lang] as const,
  recommendations: (userId: string, limit: number, lang: Lang) => ["recommendations", userId, { limit }, lang] as const,
  similar: (movieId: string, limit: number, lang: Lang) => ["similar", movieId, { limit }, lang] as const,
  auditSummary: ["audit", "summary"] as const,
  auditRecords: (params: {
    category: string | null;
    action: string | null;
    collection: string | null;
    source: string | null;
    documentId: string | null;
    page: number;
    pageSize: number;
  }) => ["audit", "records", params] as const,
};

/**
 * La lista de usuarios se pide una vez por sesión (spec §6), con el idioma vigente al pedirla
 * (`getLang`); cambiar de idioma no la vuelve a pedir.
 */
export const usersQueryOptions = (getLang: () => Lang) =>
  queryOptions({
    queryKey: queryKeys.users,
    queryFn: ({ signal }) => getUsers({ signal, lang: getLang() }),
    staleTime: Infinity,
    gcTime: Infinity,
  });
