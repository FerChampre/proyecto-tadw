import { hashKey, keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect } from "react";
import { useConfig, type AppConfig } from "../config";
import { useGetLang, useLang } from "../i18n/LangProvider";
import { useActiveUser } from "../state/activeUser";
import { useFeatures, useSystemStatus } from "../state/status";
import { isApiError, isRetryable, type ApiError } from "./client";
import {
  getAuditRecords,
  getAuditSummary,
  getGenres,
  getMovie,
  getMovieReviews,
  getMovies,
  getRecommendations,
  getSimilar,
  getUserReviews,
  postReview,
  type AuditRecordParams,
} from "./endpoints";
import { queryKeys } from "./queryKeys";
import type { Genre, ReviewAccepted, ReviewSubmission } from "./types";

/**
 * Hooks de TanStack Query para todas las rutas de 05 §1, con las políticas del plan §3.2.
 *
 * Errores: `error` (y `failureReason` mientras reintenta) es un `ApiError` (`api/client.ts`).
 * Los textos salen de `i18n/vocabulary.ts`, nunca de `error.message`.
 *
 * Lecturas: se reintentan dos veces ante `dependency_unavailable` (`api/queryClient.ts`).
 * Los listados paginados usan `keepPreviousData`: mientras carga la página nueva, `data` sigue
 * siendo la anterior e `isPlaceholderData` es `true` (para verla atenuada, spec §7).
 *
 * Idioma (cambio 01, spec §4): las consultas con contenido traducible usan `useLang()` para la
 * clave (`lang` al final) y para el pedido (el idioma viaja en la cookie `lang`, que escribe solo el selector), y también
 * conservan lo anterior mientras llega el contenido del idioma nuevo. El estado, los usuarios y la
 * auditoría llevan una clave sin idioma y piden con el idioma vigente (`useGetLang()`).
 */

/**
 * `placeholderData` para las consultas de un solo recurso (ficha, recomendaciones, similares):
 * al cambiar de idioma se ve lo anterior atenuado, pero nunca el contenido de otra película u
 * otro usuario. Vale solo si el resto de la clave, sin el idioma (el último elemento), no cambió.
 */
function keepPreviousLanguage<T>(previous: T | undefined, previousQuery: { queryKey: readonly unknown[] } | undefined, key: readonly unknown[]): T | undefined {
  if (!previousQuery) return undefined;
  return hashKey(previousQuery.queryKey.slice(0, -1)) === hashKey(key.slice(0, -1)) ? previous : undefined;
}

// ---------------------------------------------------------------------------
// Lista fija (la de usuarios la pide `state/activeUser.tsx`)

/**
 * `GET /api/genres`: lista fija por idioma, queda en caché toda la sesión (spec §7, §3.5). `data`
 * es una `Genre[]`: `value` va en la URL y en los pedidos, `label` es lo que se muestra.
 */
export function useGenres() {
  const lang = useLang();
  return useQuery({
    queryKey: queryKeys.genres(lang),
    queryFn: ({ signal }) => getGenres({ signal, lang }),
    placeholderData: keepPreviousData,
    staleTime: Infinity,
    gcTime: Infinity,
  });
}

/**
 * Etiqueta de un género a partir de su valor, con la lista de `useGenres()`. Un valor que no está
 * en la lista, o mientras la lista no llegó, se muestra tal cual (spec §3.5).
 */
export function useGenreLabel(): (value: string) => string {
  const { data } = useGenres();
  return useCallback((value: string) => data?.find((genre: Genre) => genre.value === value)?.label ?? value, [data]);
}

// ---------------------------------------------------------------------------
// Catálogo y ficha

export interface MoviesQueryParams {
  /** Ya sin espacios al inicio ni al final; vacía o `null`, no se manda. */
  q?: string | null;
  /** Solo un género de `useGenres()` (spec §7). */
  genre?: string | null;
  page: number;
}

/**
 * `GET /api/movies` con `page_size = config.pageSizes.catalog` (24). Pasá
 * `{ enabled: genres.isSuccess }`: el género de la URL se valida contra esa lista (plan §3.2).
 */
export function useMovies(params: MoviesQueryParams, options: { enabled?: boolean } = {}) {
  const { pageSizes } = useConfig();
  const lang = useLang();
  const key = { q: params.q?.trim() || null, genre: params.genre || null, page: params.page, pageSize: pageSizes.catalog };
  return useQuery({
    queryKey: queryKeys.movies(key, lang),
    queryFn: ({ signal }) => getMovies(key, { signal, lang }),
    placeholderData: keepPreviousData,
    enabled: options.enabled ?? true,
  });
}

/**
 * `GET /api/movies/{id}` (400/404 → "Película no encontrada"). También sirve para el título en
 * `/users/:id`. `data.contentLanguage` es el `Content-Language` de la respuesta (spec §4.3).
 */
export function useMovie(movieId: string | null | undefined) {
  const lang = useLang();
  const queryKey = queryKeys.movie(movieId ?? "", lang);
  return useQuery({
    queryKey,
    queryFn: ({ signal }) => getMovie(movieId!, { signal, lang }),
    placeholderData: (previous, previousQuery) => keepPreviousLanguage(previous, previousQuery, queryKey),
    enabled: !!movieId,
  });
}

/**
 * `GET /api/movies/{id}/reviews`, 10 por página. Después de un `202` queda desactualizada sin
 * volver a pedirse (F7); el botón "Actualizar" llama a `refetch()`.
 */
export function useMovieReviews(movieId: string | null | undefined, page: number) {
  const { pageSizes } = useConfig();
  const lang = useLang();
  return useQuery({
    queryKey: queryKeys.movieReviews(movieId ?? "", page, pageSizes.reviews, lang),
    queryFn: ({ signal }) => getMovieReviews(movieId!, { page, pageSize: pageSizes.reviews }, { signal, lang }),
    placeholderData: keepPreviousData,
    enabled: !!movieId,
  });
}

/** `GET /api/users/{id}/reviews`, 10 por página. Un `404` del usuario activo lo descarta (spec §6). */
export function useUserReviews(userId: string | null | undefined, page: number) {
  const { pageSizes } = useConfig();
  const lang = useLang();
  const query = useQuery({
    queryKey: queryKeys.userReviews(userId ?? "", page, pageSizes.reviews, lang),
    queryFn: ({ signal }) => getUserReviews(userId!, { page, pageSize: pageSizes.reviews }, { signal, lang }),
    placeholderData: keepPreviousData,
    enabled: !!userId,
  });
  useDiscardActiveUserOn404(userId, query.error);
  return query;
}

// ---------------------------------------------------------------------------
// Recomendaciones y similares (spec §10)

function useRecommenderRetry(config: AppConfig) {
  const queryClient = useQueryClient();
  return {
    // Sin límite ante `dependency_unavailable` (el recomendador cargando su modelo) o `not_ready`
    // (el backend reiniciándose): este último además vuelve a consultar el estado (spec §5, §10).
    // TanStack deja de reintentar cuando la sección se desmonta.
    retry: (_failureCount: number, error: ApiError) => {
      if (isApiError(error) && error.code === "not_ready") {
        void queryClient.invalidateQueries({ queryKey: queryKeys.status });
        return true;
      }
      return isRetryable(error);
    },
    retryDelay: (_attempt: number, error: ApiError) =>
      ((isApiError(error) ? error.retryAfterS : null) ?? config.defaultRetryAfterS) * config.retryAfterUnitMs,
  };
}

/**
 * `GET /api/users/{id}/recommendations?limit=12`. Habilitada solo con `features.recommendations`
 * y un usuario; si no, queda en `isPending` con `fetchStatus: "idle"` y no se pide.
 *
 * Mientras reintenta un `503`, sigue en `isPending` y `failureReason` tiene el `ApiError`
 * (`code: "dependency_unavailable"` o `"not_ready"`): la sección muestra "Cargando
 * recomendaciones…". Un `404` del usuario activo lo descarta (spec §6).
 */
export function useRecommendations(userId: string | null | undefined) {
  const config = useConfig();
  const { recommendations } = useFeatures();
  const limit = config.pageSizes.recommendations;
  const lang = useLang();
  const queryKey = queryKeys.recommendations(userId ?? "", limit, lang);
  const query = useQuery({
    queryKey,
    queryFn: ({ signal }) => getRecommendations(userId!, { limit }, { signal, lang }),
    placeholderData: (previous, previousQuery) => keepPreviousLanguage(previous, previousQuery, queryKey),
    enabled: recommendations && !!userId,
    ...useRecommenderRetry(config),
  });
  useDiscardActiveUserOn404(userId, query.error);
  return query;
}

/**
 * `GET /api/movies/{id}/similar?limit=12`. Misma política que `useRecommendations`.
 * Un `404` (película fuera del modelo) no se reintenta: "No hay películas similares para esta."
 */
export function useSimilar(movieId: string | null | undefined) {
  const config = useConfig();
  const { recommendations } = useFeatures();
  const limit = config.pageSizes.similar;
  const lang = useLang();
  const queryKey = queryKeys.similar(movieId ?? "", limit, lang);
  return useQuery({
    queryKey,
    queryFn: ({ signal }) => getSimilar(movieId!, { limit }, { signal, lang }),
    placeholderData: (previous, previousQuery) => keepPreviousLanguage(previous, previousQuery, queryKey),
    enabled: recommendations && !!movieId,
    ...useRecommenderRetry(config),
  });
}

function useDiscardActiveUserOn404(userId: string | null | undefined, error: unknown) {
  const { discardUserIfActive } = useActiveUser();
  const notFound = isApiError(error) && error.code === "not_found";
  useEffect(() => {
    if (notFound && userId) discardUserIfActive(userId);
  }, [notFound, userId, discardUserIfActive]);
}

// ---------------------------------------------------------------------------
// Reseña (spec §9)

/**
 * `POST /api/movies/{id}/reviews`. No se reintenta. Al `202`, los listados de reseñas de la
 * película y del usuario quedan desactualizados sin volver a pedirse (F7, `refetchType: "none"`).
 * Ante `503 not_ready` vuelve a consultar el estado (E7); el mensaje lo decide la pantalla.
 */
export function useSubmitReview(movieId: string) {
  const queryClient = useQueryClient();
  const lang = useLang();
  return useMutation<ReviewAccepted, ApiError, ReviewSubmission>({
    mutationFn: (body) => postReview(movieId, body, { lang }),
    retry: false,
    onSuccess: async (_data, body) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: queryKeys.movieReviewsAll(movieId), refetchType: "none" }),
        queryClient.invalidateQueries({ queryKey: queryKeys.userReviewsAll(body.user_id), refetchType: "none" }),
      ]);
    },
    onError: (error) => {
      if (isApiError(error) && error.code === "not_ready") {
        void queryClient.invalidateQueries({ queryKey: queryKeys.status });
      }
    },
  });
}

// ---------------------------------------------------------------------------
// Auditoría (spec §11)

function useAuditRefreshInterval(): number | false {
  const { state } = useSystemStatus();
  const { auditRefreshMs } = useConfig();
  // Sigue hasta `indexed`, no solo hasta `curation_finished` (F12).
  return state === "indexed" ? false : auditRefreshMs;
}

/** `GET /api/audit/summary`, que se actualiza cada `config.auditRefreshMs` mientras el estado no es `indexed`. */
export function useAuditSummary() {
  const refetchInterval = useAuditRefreshInterval();
  const getLang = useGetLang();
  return useQuery({
    queryKey: queryKeys.auditSummary,
    queryFn: ({ signal }) => getAuditSummary({ signal, lang: getLang() }),
    refetchInterval,
  });
}

/** Cuántos ítems resolvió el LLM: el `total` de `GET /api/audit/records?source=llm&page_size=1` (spec §11). */
export function useAuditLlmTotal() {
  const refetchInterval = useAuditRefreshInterval();
  const getLang = useGetLang();
  const params = { category: null, action: null, collection: null, source: "llm", documentId: null, page: 1, pageSize: 1 };
  return useQuery({
    queryKey: queryKeys.auditRecords(params),
    queryFn: ({ signal }) => getAuditRecords(params, { signal, lang: getLang() }),
    select: (page) => page.total,
    refetchInterval,
  });
}

export interface AuditRecordsQueryParams extends Omit<AuditRecordParams, "pageSize"> {
  page: number;
}

/**
 * `GET /api/audit/records`, 20 por página. Pasá solo valores ya validados (`lib/auditParams.ts`):
 * el backend no valida la query (spec §12.1). No se actualiza sola (spec §11): `refetch()`.
 */
export function useAuditRecords(params: AuditRecordsQueryParams, options: { enabled?: boolean } = {}) {
  const { pageSizes } = useConfig();
  const getLang = useGetLang();
  const key = {
    category: params.category || null,
    action: params.action || null,
    collection: params.collection || null,
    source: params.source || null,
    documentId: params.documentId || null,
    page: params.page,
    pageSize: pageSizes.audit,
  };
  return useQuery({
    queryKey: queryKeys.auditRecords(key),
    queryFn: ({ signal }) => getAuditRecords(key, { signal, lang: getLang() }),
    placeholderData: keepPreviousData,
    enabled: options.enabled ?? true,
  });
}
