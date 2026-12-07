import { apiFetch, apiFetchWithMeta, type RequestOptions } from "./client";
import type {
  AuditRecord,
  AuditSummary,
  ChatRequest,
  ChatResponse,
  Genre,
  ItemsResponse,
  MovieDetail,
  MovieSummary,
  Page,
  PublicReview,
  Recommendations,
  ReviewAccepted,
  ReviewSubmission,
  SimilarMovies,
  StatusResponse,
  User,
  UserReview,
  WithContentLanguage,
} from "./types";

/**
 * Una función por ruta de la API pública (05 §1). La query se arma siempre con
 * `URLSearchParams` a partir de parámetros tipados y ya normalizados, nunca copiando la de la
 * URL de la página: un parámetro repetido da `400` en el backend (spec §7).
 *
 * El idioma (`options.lang`) lo agrega `apiFetch`, el único lugar que escribe `lang` (cambio 01,
 * spec §4.1): estas funciones reenvían las `options` sin mirarlas y ninguna query lleva `lang`.
 * La ficha y las reseñas devuelven además el `Content-Language` de la respuesta (spec §4.3).
 */

type QueryValue = string | number | null | undefined;

/** `?a=1&b=x` con los valores definidos y no vacíos, o `""` si no queda ninguno. */
export function buildQuery(params: Record<string, QueryValue>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value == null) continue;
    const text = String(value);
    if (text === "") continue;
    search.set(key, text);
  }
  const query = search.toString();
  return query ? `?${query}` : "";
}

const segment = encodeURIComponent;

export interface PageParams {
  page?: number;
  pageSize?: number;
}

export interface MovieListParams extends PageParams {
  /** Búsqueda en el título, ya sin espacios al inicio ni al final. Vacía, no se manda. */
  q?: string | null;
  /** Un género del catálogo cerrado (`GET /genres`). */
  genre?: string | null;
}

export interface LimitParams {
  limit?: number;
}

export interface AuditRecordParams extends PageParams {
  category?: string | null;
  action?: string | null;
  collection?: string | null;
  /** `rule` o `llm`. */
  source?: string | null;
  /** 24 caracteres hexadecimales en minúscula (el auditor rechaza otra cosa, spec §11). */
  documentId?: string | null;
}

function pageQuery({ page, pageSize }: PageParams): Record<string, QueryValue> {
  return { page, page_size: pageSize };
}

/** `GET /api/status` */
export function getStatus(options?: RequestOptions): Promise<StatusResponse> {
  return apiFetch("/api/status", options);
}

/** `GET /api/users`: los 2.000 usuarios. */
export function getUsers(options?: RequestOptions): Promise<ItemsResponse<User>> {
  return apiFetch("/api/users", options);
}

/** `GET /api/users/{user_id}/reviews?page=&page_size=` (400 formato inválido, 404 usuario desconocido). */
export async function getUserReviews(
  userId: string,
  params: PageParams = {},
  options?: RequestOptions,
): Promise<WithContentLanguage<Page<UserReview>>> {
  const { data, contentLanguage } = await apiFetchWithMeta<Page<UserReview>>(
    `/api/users/${segment(userId)}/reviews${buildQuery(pageQuery(params))}`,
    options,
  );
  return { ...data, contentLanguage };
}

/**
 * Normaliza `items` de `GET /api/genres`, que trae strings (backend actual: la etiqueta es el
 * valor) o pares `{ value, label }` (F26). Descarta los elementos inválidos y los repetidos.
 */
export function normalizeGenres(items: unknown): Genre[] {
  if (!Array.isArray(items)) return [];
  const seen = new Set<string>();
  const genres: Genre[] = [];
  for (const item of items as unknown[]) {
    let genre: Genre | null = null;
    if (typeof item === "string") {
      genre = item.trim() === "" ? null : { value: item, label: item };
    } else if (typeof item === "object" && item !== null) {
      const { value, label } = item as { value?: unknown; label?: unknown };
      if (typeof value === "string" && value.trim() !== "") {
        genre = { value, label: typeof label === "string" && label.trim() !== "" ? label : value };
      }
    }
    if (genre && !seen.has(genre.value)) {
      seen.add(genre.value);
      genres.push(genre);
    }
  }
  return genres;
}

/** `GET /api/genres`: los 25 géneros del catálogo cerrado, con su etiqueta en el idioma pedido. */
export async function getGenres(options?: RequestOptions): Promise<Genre[]> {
  const body = await apiFetch<ItemsResponse<unknown>>("/api/genres", options);
  return normalizeGenres(body?.items);
}

/** `GET /api/movies?q=&genre=&page=&page_size=` */
export function getMovies(params: MovieListParams = {}, options?: RequestOptions): Promise<Page<MovieSummary>> {
  const query = buildQuery({ q: params.q?.trim(), genre: params.genre, ...pageQuery(params) });
  return apiFetch(`/api/movies${query}`, options);
}

/** `GET /api/movies/{movie_id}` (400 formato inválido, 404 inexistente). */
export async function getMovie(movieId: string, options?: RequestOptions): Promise<WithContentLanguage<MovieDetail>> {
  const { data, contentLanguage } = await apiFetchWithMeta<MovieDetail>(`/api/movies/${segment(movieId)}`, options);
  return { ...data, contentLanguage };
}

/** `GET /api/movies/{movie_id}/reviews?page=&page_size=` (400, 404). */
export async function getMovieReviews(
  movieId: string,
  params: PageParams = {},
  options?: RequestOptions,
): Promise<WithContentLanguage<Page<PublicReview>>> {
  const { data, contentLanguage } = await apiFetchWithMeta<Page<PublicReview>>(
    `/api/movies/${segment(movieId)}/reviews${buildQuery(pageQuery(params))}`,
    options,
  );
  return { ...data, contentLanguage };
}

/**
 * `POST /api/movies/{movie_id}/reviews` → `202 {message_id}`.
 * Errores: 400 (`details.field`: `user_id`, `rating`, `comment`, o `details: null` si el JSON
 * tiene tipos incorrectos), 404, 503 `not_ready`, 503 `dependency_unavailable`.
 */
export function postReview(movieId: string, body: ReviewSubmission, options?: RequestOptions): Promise<ReviewAccepted> {
  return apiFetch(`/api/movies/${segment(movieId)}/reviews`, {
    method: "POST",
    body: JSON.stringify(body),
    signal: options?.signal,
    lang: options?.lang,
  });
}

/** `GET /api/users/{user_id}/recommendations?limit=` (400, 404, 503 `not_ready`/`dependency_unavailable`). */
export function getRecommendations(userId: string, params: LimitParams = {}, options?: RequestOptions): Promise<Recommendations> {
  return apiFetch(`/api/users/${segment(userId)}/recommendations${buildQuery({ limit: params.limit })}`, options);
}

/** `GET /api/movies/{movie_id}/similar?limit=` (400, 404, 503 `not_ready`/`dependency_unavailable`). */
export function getSimilar(movieId: string, params: LimitParams = {}, options?: RequestOptions): Promise<SimilarMovies> {
  return apiFetch(`/api/movies/${segment(movieId)}/similar${buildQuery({ limit: params.limit })}`, options);
}

/** `GET /api/audit/summary` (503 si el auditor no responde). */
export function getAuditSummary(options?: RequestOptions): Promise<AuditSummary> {
  return apiFetch("/api/audit/summary", options);
}

/**
 * `GET /api/audit/records?category=&action=&collection=&source=&document_id=&page=&page_size=`.
 * El backend no valida la query (spec §12.1): mandar solo valores conocidos.
 */
export function getAuditRecords(params: AuditRecordParams = {}, options?: RequestOptions): Promise<Page<AuditRecord>> {
  const query = buildQuery({
    category: params.category,
    action: params.action,
    collection: params.collection,
    source: params.source,
    document_id: params.documentId,
    ...pageQuery(params),
  });
  return apiFetch(`/api/audit/records${query}`, options);
}

/** `POST /api/chat` → `200 {reply, movies}` (400 `invalid_request`, 503 `not_ready`/`dependency_unavailable`). */
export function postChat(body: ChatRequest, options?: RequestOptions): Promise<ChatResponse> {
  return apiFetch("/api/chat", {
    method: "POST",
    body: JSON.stringify(body),
    signal: options?.signal,
    lang: options?.lang,
  });
}
