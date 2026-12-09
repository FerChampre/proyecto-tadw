import { HttpResponse, http, type JsonBodyType } from "msw";
import { setupServer } from "msw/node";
import type {
  AuditRecord,
  AuditSummary,
  ChatRequest,
  ChatResponse,
  MovieDetail,
  PublicReview,
  RecommendationStrategy,
  ReviewSubmission,
  ScoredMovie,
  SystemState,
  User,
} from "../api/types";
import { AUDIT_ACTIONS, AUDIT_CATEGORIES, AUDIT_COLLECTIONS, AUDIT_SOURCES } from "../api/types";
import { AUDIT_RECORDS, GENRES, GENRE_LABELS_ES, MOVIES, REVIEWS, USERS, nextHexId, toSummary } from "./fixtures";

/**
 * Backend simulado para los tests de nivel 2: las 12 rutas de 05 §1 con el comportamiento real
 * de `backend/internal/httpapi` (spec §12.1), sobre una base en memoria que cada test puede
 * modificar. `src/test/setup.ts` levanta el servidor y llama a `mockBackend.reset()` después de
 * cada test. Un pedido que no está en el contrato hace fallar el test.
 *
 * Uso típico:
 *   mockBackend.setSystemState("curation_finished");
 *   mockBackend.failNext("GET", "/api/users/:userId/recommendations", { status: 503, code: "dependency_unavailable" }, 2);
 *   const release = mockBackend.pause("POST", "/api/movies/:movieId/reviews");
 *   expect(mockBackend.requests("GET", "/api/movies")).toHaveLength(1);
 *
 * Idioma (cambio 01): cada pedido registra la cookie `lang` (`RecordedRequest.langs`) y la query (`queryLangs`); `requestsSeen()`
 * devuelve todos, para B1, B2 y B7. `setContentLanguage()` hace que la ficha y las reseñas
 * respondan `Content-Language` (B4, B5) y `setGenresShape()` elige la forma de `GET /api/genres`
 * (strings, como el backend actual, o pares con etiquetas en español, B9, B10).
 */

// ---------------------------------------------------------------------------
// Tipos públicos

/** Respuesta de error a forzar. Un `503` lleva `Retry-After: 5` salvo que se indique otro (o `null`). */
interface MockErrorResponse {
  status: number;
  code?: string;
  details?: Record<string, unknown> | null;
  retryAfter?: number | null;
  message?: string;
}

/** `"network"`: el pedido falla sin respuesta. `"non-json"`: `502` con un cuerpo HTML. */
export type MockFailure = MockErrorResponse | "network" | "non-json";

export type MockMethod = "GET" | "POST" | "*";

export interface RecordedRequest {
  method: string;
  /** `pathname`, por ejemplo `/api/movies/573a.../reviews`. */
  path: string;
  /** La query tal como llegó. */
  search: URLSearchParams;
  url: URL;
  /** Cuerpo JSON (solo `POST`), o el texto si no es JSON. */
  body: unknown;
  /** Valores de la cookie `lang` del pedido (vacío si no la llevaba): el idioma que ve el backend (F25). */
  langs: string[];
  /** Valores del parámetro `lang` de la query: siempre vacío, porque el idioma va en la cookie. */
  queryLangs: string[];
}

/** Valores de la cookie `name` en un encabezado `Cookie` (`"a=1; lang=es"` → `["es"]`). */
function cookieValues(header: string | null, name: string): string[] {
  if (!header) return [];
  return header
    .split(";")
    .map((part) => part.trim().split("="))
    .filter(([key]) => key === name)
    .map(([, ...value]) => value.join("="));
}

/** Forma de `GET /api/genres`: strings (backend actual) o pares `{ value, label }` (F26). */
export type GenresShape = "strings" | "pairs";

/** Valor de `Content-Language` de la ficha y de las reseñas (`null`: sin encabezado). */
export interface ContentLanguage {
  movie: string | null;
  reviews: string | null;
}

export interface SubmittedReview extends ReviewSubmission {
  movie_id: string;
  message_id: string;
}

interface FailureRule {
  method: MockMethod;
  matcher: (path: string) => boolean;
  failure: MockFailure;
  remaining: number;
}

interface PauseRule {
  method: MockMethod;
  matcher: (path: string) => boolean;
  gate: Promise<void>;
}

interface MockDb {
  systemState: SystemState;
  /** Simula el backend caído: nginx responde `503 dependency_unavailable` a todo `/api/*` (F8). */
  backendDown: boolean;
  users: User[];
  genres: string[];
  /** Forma en que `GET /api/genres` devuelve `genres`. */
  genresShape: GenresShape;
  /** `Content-Language` que responden la ficha y las reseñas (por defecto ninguno, como el backend actual). */
  contentLanguage: ContentLanguage;
  movies: MovieDetail[];
  /** Reseñas persistidas (las que devuelven los listados). */
  reviews: PublicReview[];
  /** Reseñas aceptadas con `202` que `catalog-api` todavía no guardó (F7). Ver `flushReviews()`. */
  pendingReviews: PublicReview[];
  submittedReviews: SubmittedReview[];
  auditRecords: AuditRecord[];
  /** Recomendaciones fijadas por usuario; los demás reciben las por defecto. */
  recommendations: Map<string, { strategy: RecommendationStrategy; movieIds: string[] }>;
  /** Similares fijadas por película (`null` → `404`, fuera del modelo). */
  similar: Map<string, string[] | null>;
  chatHandler: ((req: ChatRequest, lang: "es" | "en") => ChatResponse) | null;
  failures: FailureRule[];
  pauses: PauseRule[];
  requests: RecordedRequest[];
  unhandled: string[];
}

// ---------------------------------------------------------------------------
// Base en memoria

function freshDb(): MockDb {
  return {
    systemState: "indexed",
    backendDown: false,
    users: USERS.map((user) => ({ ...user })),
    genres: [...GENRES],
    genresShape: "strings",
    contentLanguage: { movie: null, reviews: null },
    movies: MOVIES.map((movie) => structuredClone(movie)),
    reviews: REVIEWS.map((review) => ({ ...review })),
    pendingReviews: [],
    submittedReviews: [],
    auditRecords: AUDIT_RECORDS.map((record) => structuredClone(record)),
    recommendations: new Map(),
    similar: new Map(),
    chatHandler: null,
    failures: [],
    pauses: [],
    requests: [],
    unhandled: [],
  };
}

let db = freshDb();

function featuresFor(state: SystemState) {
  return {
    vote: state === "curation_finished" || state === "indexed",
    recommendations: state === "indexed",
    chat: state === "indexed",
  };
}

// ---------------------------------------------------------------------------
// Respuestas

function json(body: JsonBodyType, status = 200, headers: Record<string, string> = {}) {
  return HttpResponse.json(body, { status, headers });
}

/** Respuesta `200` de una lectura con texto traducible: lleva `Content-Language` si el test lo fijó. */
function jsonWithLanguage(body: JsonBodyType, language: string | null) {
  return json(body, 200, language == null ? {} : { "Content-Language": language });
}

function errorResponse({ status, code, details = null, retryAfter, message }: MockErrorResponse) {
  const headers: Record<string, string> = {};
  const retry = retryAfter === undefined ? (status === 503 ? 5 : null) : retryAfter;
  if (retry != null) headers["Retry-After"] = String(retry);
  const resolvedCode = code ?? defaultCode(status);
  return json(
    { error: { code: resolvedCode, message: message ?? `${resolvedCode} (mock)`, details: details as JsonBodyType } },
    status,
    headers,
  );
}

function defaultCode(status: number): string {
  if (status === 400 || status === 405) return "invalid_request";
  if (status === 404) return "not_found";
  if (status === 503) return "dependency_unavailable";
  return "internal_error";
}

const badRequest = (field: string | null, message = "invalid request") =>
  errorResponse({ status: 400, code: "invalid_request", details: field ? { field } : null, message });
const notFound = (message = "resource not found") => errorResponse({ status: 404, code: "not_found", message });
const notReady = () =>
  errorResponse({ status: 503, code: "not_ready", details: { state: db.systemState }, message: "not ready yet" });

function failureResponse(failure: MockFailure) {
  if (failure === "network") return HttpResponse.error();
  if (failure === "non-json") {
    return new HttpResponse("<html><body><h1>502 Bad Gateway</h1></body></html>", {
      status: 502,
      headers: { "Content-Type": "text/html" },
    });
  }
  return errorResponse(failure);
}

// ---------------------------------------------------------------------------
// Validación con la semántica del backend (backend/internal/httpapi/validation.go)

type Parsed<T> = { ok: true; value: T } | { ok: false; response: Response };

const INTEGER = /^\s*[+-]?\d+\s*$/;

function parseIntParam(search: URLSearchParams, name: string, fallback: number, min: number, max: number): Parsed<number> {
  if (!search.has(name)) return { ok: true, value: fallback };
  if (search.getAll(name).length > 1) return { ok: false, response: badRequest(name, `${name} must be a single value`) };
  const raw = search.get(name) ?? "";
  const value = Number.parseInt(raw, 10);
  if (!INTEGER.test(raw) || value < min || value > max) {
    return { ok: false, response: badRequest(name, `${name} out of range`) };
  }
  return { ok: true, value };
}

function parsePagination(search: URLSearchParams): Parsed<{ page: number; pageSize: number }> {
  const page = parseIntParam(search, "page", 1, 1, Number.MAX_SAFE_INTEGER);
  if (!page.ok) return page;
  const pageSize = parseIntParam(search, "page_size", 24, 1, 100);
  if (!pageSize.ok) return pageSize;
  return { ok: true, value: { page: page.value, pageSize: pageSize.value } };
}

function parseSingle(search: URLSearchParams, name: string): Parsed<string> {
  if (!search.has(name)) return { ok: true, value: "" };
  if (search.getAll(name).length > 1) return { ok: false, response: badRequest(name, `${name} must be a single value`) };
  return { ok: true, value: search.get(name) ?? "" };
}

function paginate<T>(items: T[], page: number, pageSize: number) {
  const start = (page - 1) * pageSize;
  return { items: items.slice(start, start + pageSize), page, page_size: pageSize, total: items.length };
}

const HEX_ID = /^[0-9a-f]{24}$/;
const USER_ID = /^usr_[0-9]{4}$/;

function byDateDesc(a: PublicReview, b: PublicReview): number {
  // `date` descendente, las `null` al final (05 §2).
  if (a.date === b.date) return a.id < b.id ? 1 : -1;
  if (a.date == null) return 1;
  if (b.date == null) return -1;
  return a.date < b.date ? 1 : -1;
}

function findMovie(movieId: string): MovieDetail | undefined {
  return db.movies.find((movie) => movie.id === movieId);
}

function userExists(userId: string): boolean {
  return db.users.some((user) => user.user_id === userId);
}

function scored(movieIds: string[]): ScoredMovie[] {
  // Como el backend: las películas que el catálogo no devuelve se descartan (spec §12.1).
  return movieIds.flatMap((movieId, index) => {
    const movie = findMovie(movieId);
    return movie ? [{ ...toSummary(movie), score: Math.round((0.95 - index * 0.02) * 10_000) / 10_000 }] : [];
  });
}

function defaultRecommendationIds(userId: string): string[] {
  const reviewed = new Set(db.reviews.filter((review) => review.user_id === userId).map((review) => review.movie_id));
  return [...db.movies]
    .filter((movie) => !reviewed.has(movie.id))
    .sort((a, b) => (b.imdb?.rating ?? 0) - (a.imdb?.rating ?? 0))
    .map((movie) => movie.id);
}

function defaultSimilarIds(movie: MovieDetail): string[] {
  const genres = new Set(movie.genres ?? []);
  return db.movies
    .filter((other) => other.id !== movie.id && (other.genres ?? []).some((genre) => genres.has(genre)))
    .sort((a, b) => (b.imdb?.rating ?? 0) - (a.imdb?.rating ?? 0))
    .map((other) => other.id);
}

function summarizeAudit(): AuditSummary {
  const counts = new Map<string, { category: string; action: string; count: number }>();
  for (const record of db.auditRecords) {
    const key = `${record.category}\u0000${record.action}`;
    const row = counts.get(key) ?? { category: record.category, action: record.action, count: 0 };
    row.count += 1;
    counts.set(key, row);
  }
  const by_category = [...counts.values()].sort((a, b) =>
    a.category === b.category ? a.action.localeCompare(b.action) : a.category.localeCompare(b.category),
  );
  const last = db.auditRecords.reduce<string | null>((max, record) => (max == null || record.occurred_at > max ? record.occurred_at : max), null);
  return { total_records: db.auditRecords.length, by_category, last_record_at: last };
}

/** Decodifica el cuerpo del `POST` como el `json.Decoder` de Go: tipos incorrectos → `400` con `details: null`. */
function decodeReviewBody(text: string): Parsed<{ user_id: string; rating: number | null; comment: string | null }> {
  let raw: unknown;
  try {
    raw = JSON.parse(text);
  } catch {
    return { ok: false, response: badRequest(null, "invalid JSON request body") };
  }
  if (raw === null) return { ok: true, value: { user_id: "", rating: null, comment: null } };
  if (typeof raw !== "object" || Array.isArray(raw)) return { ok: false, response: badRequest(null, "invalid JSON request body") };
  const body = raw as Record<string, unknown>;
  const typeError = () => ({ ok: false as const, response: badRequest(null, "invalid JSON request body") });
  if (body.user_id != null && typeof body.user_id !== "string") return typeError();
  if (body.rating != null && !(typeof body.rating === "number" && Number.isInteger(body.rating))) return typeError();
  if (body.comment != null && typeof body.comment !== "string") return typeError();
  return {
    ok: true,
    value: {
      user_id: (body.user_id as string | null | undefined) ?? "",
      rating: (body.rating as number | null | undefined) ?? null,
      comment: (body.comment as string | null | undefined) ?? null,
    },
  };
}

// ---------------------------------------------------------------------------
// Rutas

type Params = Record<string, string>;
type Resolver = (args: { request: Request; url: URL; params: Params; body: unknown; rawBody: string }) => Response | Promise<Response>;

/** Convierte `/api/movies/:movieId/reviews` en una función que reconoce un `pathname`. */
function pathMatcher(pattern: string | RegExp): (path: string) => boolean {
  if (pattern instanceof RegExp) return (path) => pattern.test(path);
  const regex = new RegExp(`^${pattern.replace(/[.+?^${}()|[\]\\]/g, "\\$&").replace(/:[A-Za-z]+/g, "[^/]+").replace(/\*/g, ".*")}$`);
  return (path) => regex.test(path);
}

function methodMatches(rule: MockMethod, method: string): boolean {
  return rule === "*" || rule === method;
}

function route(method: "GET" | "POST", pattern: string, resolver: Resolver) {
  const register = method === "GET" ? http.get : http.post;
  return register(`*${pattern}`, async ({ request, params }) => {
    const url = new URL(request.url);
    const rawBody = method === "POST" ? await request.text() : "";
    let body: unknown = null;
    if (rawBody) {
      try {
        body = JSON.parse(rawBody);
      } catch {
        body = rawBody;
      }
    }
    db.requests.push({
      method,
      path: url.pathname,
      search: url.searchParams,
      url,
      body,
      langs: cookieValues(request.headers.get("cookie"), "lang"),
      queryLangs: url.searchParams.getAll("lang"),
    });

    for (const pause of db.pauses.filter((rule) => methodMatches(rule.method, method) && rule.matcher(url.pathname))) {
      await pause.gate;
    }
    if (db.backendDown) {
      return errorResponse({ status: 503, code: "dependency_unavailable", message: "Backend unavailable." });
    }
    const failure = db.failures.find((rule) => rule.remaining > 0 && methodMatches(rule.method, method) && rule.matcher(url.pathname));
    if (failure) {
      failure.remaining -= 1;
      return failureResponse(failure.failure);
    }
    return resolver({ request, url, params: params as Params, body, rawBody });
  });
}

const handlers = [
  route("GET", "/api/status", () => json({ state: db.systemState, features: featuresFor(db.systemState) })),

  route("GET", "/api/users", () => json({ items: db.users })),

  route("GET", "/api/users/:userId/reviews", ({ url, params }) => {
    if (!USER_ID.test(params.userId)) return badRequest("user_id", "invalid user_id format");
    if (!userExists(params.userId)) return notFound("user not found");
    const pagination = parsePagination(url.searchParams);
    if (!pagination.ok) return pagination.response;
    const items = db.reviews
      .filter((review) => review.user_id === params.userId)
      .sort(byDateDesc)
      .map((review) => {
        const movie = review.movie_id && HEX_ID.test(review.movie_id) ? findMovie(review.movie_id) : undefined;
        return { ...review, movie: movie ? toSummary(movie) : null };
      });
    return jsonWithLanguage(paginate(items, pagination.value.page, pagination.value.pageSize) as unknown as JsonBodyType, db.contentLanguage.reviews);
  }),

  route("GET", "/api/users/:userId/recommendations", ({ url, params }) => {
    if (db.systemState !== "indexed") return notReady();
    if (!USER_ID.test(params.userId)) return badRequest("user_id", "invalid user_id format");
    if (!userExists(params.userId)) return notFound("user not found");
    const limit = parseIntParam(url.searchParams, "limit", 10, 1, 50);
    if (!limit.ok) return limit.response;
    const fixed = db.recommendations.get(params.userId);
    const strategy = fixed?.strategy ?? "personalized";
    const ids = (fixed?.movieIds ?? defaultRecommendationIds(params.userId)).slice(0, limit.value);
    return json({ strategy, items: scored(ids) } as unknown as JsonBodyType);
  }),

  route("GET", "/api/genres", ({ request }) => {
    if (db.genresShape === "strings") return json({ items: db.genres });
    // Pares: en español, las etiquetas de `GENRE_LABELS_ES`; en inglés, el valor.
    const spanish = cookieValues(request.headers.get("cookie"), "lang")[0] === "es";
    return json({ items: db.genres.map((value) => ({ value, label: spanish ? (GENRE_LABELS_ES[value] ?? value) : value })) });
  }),

  route("GET", "/api/movies", ({ url }) => {
    const pagination = parsePagination(url.searchParams);
    if (!pagination.ok) return pagination.response;
    const q = parseSingle(url.searchParams, "q");
    if (!q.ok) return q.response;
    const genre = parseSingle(url.searchParams, "genre");
    if (!genre.ok) return genre.response;
    const needle = q.value.trim().toLowerCase();
    const wantedGenre = genre.value.trim();
    if (wantedGenre && !db.genres.includes(wantedGenre)) return badRequest("genre", "genre is not in closed catalog");
    const items = db.movies
      .filter((movie) => !needle || movie.title.toLowerCase().includes(needle))
      .filter((movie) => !wantedGenre || (movie.genres ?? []).includes(wantedGenre))
      .map(toSummary);
    return json(paginate(items, pagination.value.page, pagination.value.pageSize) as unknown as JsonBodyType);
  }),

  route("GET", "/api/movies/:movieId", ({ params }) => {
    if (!HEX_ID.test(params.movieId)) return badRequest("movie_id", "invalid movie_id format");
    const movie = findMovie(params.movieId);
    return movie ? jsonWithLanguage(movie as unknown as JsonBodyType, db.contentLanguage.movie) : notFound();
  }),

  route("GET", "/api/movies/:movieId/reviews", ({ url, params }) => {
    if (!HEX_ID.test(params.movieId)) return badRequest("movie_id", "invalid movie_id format");
    const pagination = parsePagination(url.searchParams);
    if (!pagination.ok) return pagination.response;
    if (!findMovie(params.movieId)) return notFound();
    const items = db.reviews.filter((review) => review.movie_id === params.movieId).sort(byDateDesc);
    return jsonWithLanguage(paginate(items, pagination.value.page, pagination.value.pageSize) as unknown as JsonBodyType, db.contentLanguage.reviews);
  }),

  route("POST", "/api/movies/:movieId/reviews", ({ params, rawBody }) => {
    // El estado se valida antes que los datos (spec §12.1).
    if (!featuresFor(db.systemState).vote) return notReady();
    if (!HEX_ID.test(params.movieId)) return badRequest("movie_id", "invalid movie_id format");
    const decoded = decodeReviewBody(rawBody);
    if (!decoded.ok) return decoded.response;
    const { user_id, rating, comment } = decoded.value;
    const user = db.users.find((candidate) => candidate.user_id === user_id);
    if (!user) return badRequest("user_id", "unknown or invalid user_id");
    if (rating == null || rating < 1 || rating > 5) return badRequest("rating", "rating must be an integer between 1 and 5");
    if (comment == null) return badRequest("comment", "comment is required");
    const trimmed = comment.trim();
    const length = [...trimmed].length;
    if (length < 1 || length > 2000) return badRequest("comment", "comment length must be between 1 and 2000 characters");
    if (!findMovie(params.movieId)) return notFound("movie not found");

    const message_id = crypto.randomUUID();
    db.submittedReviews.push({ movie_id: params.movieId, message_id, user_id, rating, comment: trimmed });
    db.pendingReviews.push({
      id: nextHexId(),
      movie_id: params.movieId,
      user_id,
      user_name: user.user_name,
      rating,
      rating_source: "user",
      comment: trimmed,
      date: new Date().toISOString().replace(/\.\d{3}Z$/, "Z"),
    });
    return json({ message_id }, 202);
  }),

  route("GET", "/api/movies/:movieId/similar", ({ url, params }) => {
    if (db.systemState !== "indexed") return notReady();
    if (!HEX_ID.test(params.movieId)) return badRequest("movie_id", "invalid movie_id format");
    const limit = parseIntParam(url.searchParams, "limit", 10, 1, 50);
    if (!limit.ok) return limit.response;
    const movie = findMovie(params.movieId);
    const fixed = db.similar.get(params.movieId);
    if (!movie || fixed === null) return notFound();
    const ids = (fixed ?? defaultSimilarIds(movie)).slice(0, limit.value);
    return json({ items: scored(ids) } as unknown as JsonBodyType);
  }),

  route("GET", "/api/audit/summary", () => json(summarizeAudit() as unknown as JsonBodyType)),

  route("GET", "/api/audit/records", ({ url }) => {
    // Validación del auditor, que el backend devuelve tal cual (spec §12.1).
    const search = url.searchParams;
    const pagination = parsePagination(search);
    if (!pagination.ok) return pagination.response;
    const filters: Record<string, string> = {};
    const closed: Record<string, readonly string[]> = {
      category: AUDIT_CATEGORIES,
      collection: AUDIT_COLLECTIONS,
      action: AUDIT_ACTIONS,
      source: AUDIT_SOURCES,
    };
    for (const name of ["category", "collection", "action", "source", "document_id"]) {
      const value = parseSingle(search, name);
      if (!value.ok) return value.response;
      if (value.value.trim() === "") continue;
      const allowed = closed[name];
      if (allowed && !allowed.includes(value.value)) return badRequest(name, `invalid ${name} filter`);
      if (name === "document_id" && !HEX_ID.test(value.value)) {
        return badRequest(name, "document_id must be a 24-character lowercase hex string");
      }
      filters[name] = value.value;
    }
    const items = db.auditRecords
      .filter((record) => Object.entries(filters).every(([name, value]) => record[name as keyof AuditRecord] === value))
      .sort((a, b) => (a.occurred_at === b.occurred_at ? (a.record_id < b.record_id ? -1 : 1) : a.occurred_at < b.occurred_at ? 1 : -1));
    return json(paginate(items, pagination.value.page, pagination.value.pageSize) as unknown as JsonBodyType);
  }),

  route("POST", "/api/chat", ({ request, rawBody }) => {
    if (db.systemState !== "indexed") return notReady();
    let parsed: unknown;
    try {
      parsed = JSON.parse(rawBody);
    } catch {
      return badRequest("body", "invalid JSON payload");
    }
    if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
      return badRequest("body", "invalid JSON payload");
    }
    const reqObj = parsed as Record<string, unknown>;
    const rawMsg = typeof reqObj.message === "string" ? reqObj.message.trim() : "";
    if (!rawMsg || [...rawMsg].length > 1000) {
      return badRequest("message", "message must be between 1 and 1000 characters");
    }
    const rawUserId = typeof reqObj.user_id === "string" ? reqObj.user_id.trim() : "";
    if (rawUserId && !userExists(rawUserId)) {
      return badRequest("user_id", "unknown or invalid user_id");
    }
    const lang: "es" | "en" = cookieValues(request.headers.get("cookie"), "lang")[0] === "es" ? "es" : "en";
    const reqPayload: ChatRequest = {
      message: rawMsg,
      ...(Array.isArray(reqObj.history) ? { history: reqObj.history as ChatRequest["history"] } : {}),
      ...(rawUserId ? { user_id: rawUserId } : {}),
    };
    const response = db.chatHandler
      ? db.chatHandler(reqPayload, lang)
      : {
          reply: lang === "es" ? `Recomendación para: ${rawMsg}` : `Pick for: ${rawMsg}`,
          movies: db.movies[0] ? [toSummary(db.movies[0])] : [],
        };
    return jsonWithLanguage(response as unknown as JsonBodyType, lang);
  }),
];

export const server = setupServer(...handlers);

server.events.on("request:unhandled", ({ request }) => {
  db.unhandled.push(`${request.method} ${request.url}`);
});

// ---------------------------------------------------------------------------
// Controles para los tests

export const mockBackend = {
  /** Vuelve a la base inicial (estado `indexed`, sin fallas). Lo llama `setup.ts` después de cada test. */
  reset(): void {
    db = freshDb();
  },

  /** Acceso directo a la base para casos especiales. Mutarla afecta las respuestas siguientes. */
  get db(): MockDb {
    return db;
  },

  /** Estado del sistema; `features` sale de él como en el backend (02 §7). */
  setSystemState(state: SystemState): void {
    db.systemState = state;
  },
  get systemState(): SystemState {
    return db.systemState;
  },

  /** Backend caído: todo `/api/*` responde `503 dependency_unavailable` con `Retry-After: 5` (E6). */
  setBackendDown(down: boolean): void {
    db.backendDown = down;
  },

  /**
   * Las próximas `times` respuestas (por defecto 1) de `method` + `path` fallan con `failure`.
   * `path` admite `:param` y `*` (`"/api/movies/:movieId/similar"`) o una RegExp sobre el pathname.
   * Usá `times = Infinity` para que falle siempre.
   */
  failNext(method: MockMethod, path: string | RegExp, failure: MockFailure, times = 1): void {
    db.failures.push({ method, matcher: pathMatcher(path), failure, remaining: times });
  },

  /** Quita las fallas pendientes. */
  clearFailures(): void {
    db.failures = [];
  },

  /**
   * Retiene las respuestas de `method` + `path` hasta llamar a la función que devuelve
   * (para ver estados de carga o mandar un pedido dos veces, R6).
   */
  pause(method: MockMethod, path: string | RegExp): () => void {
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const rule: PauseRule = { method, matcher: pathMatcher(path), gate };
    db.pauses.push(rule);
    return () => {
      db.pauses = db.pauses.filter((candidate) => candidate !== rule);
      release();
    };
  },

  /** Todos los pedidos recibidos, en orden, con sus `lang` (`RecordedRequest.langs`): B1, B2, B7. */
  requestsSeen(): RecordedRequest[] {
    return [...db.requests];
  },

  /**
   * Hace que la ficha y las reseñas (de la película y del usuario) respondan `Content-Language`
   * (B4, B5). Con un string, el mismo valor en las dos; con `{ movie, reviews }`, cada una el suyo;
   * `null` quita el encabezado (el backend actual, B4).
   */
  setContentLanguage(value: string | null | Partial<ContentLanguage>): void {
    db.contentLanguage =
      value === null || typeof value === "string"
        ? { movie: value, reviews: value }
        : { movie: value.movie ?? null, reviews: value.reviews ?? null };
  },

  /**
   * Forma de `GET /api/genres`: `"strings"` (por defecto, el backend actual: la etiqueta es el
   * valor) o `"pairs"` (`{ value, label }`; con la cookie `lang=es`, las etiquetas de `GENRE_LABELS_ES`:
   * `Sci-Fi` → "Ciencia ficción"). `genres` cambia la lista de valores (B10).
   */
  setGenresShape(shape: GenresShape, genres?: string[]): void {
    db.genresShape = shape;
    if (genres) db.genres = genres;
  },

  /** Pedidos recibidos, opcionalmente filtrados por método y ruta (con `:param`/`*` o RegExp). */
  requests(method?: MockMethod, path?: string | RegExp): RecordedRequest[] {
    const matcher = path == null ? () => true : pathMatcher(path);
    return db.requests.filter((request) => (method == null || methodMatches(method, request.method)) && matcher(request.path));
  },

  /** Reseñas aceptadas con `202`, en orden, con el `comment` ya recortado. */
  submittedReviews(): SubmittedReview[] {
    return [...db.submittedReviews];
  },

  /**
   * Simula que `catalog-api` guardó las reseñas aceptadas: pasan a los listados, reemplazando
   * la anterior del mismo usuario y película (F7, una reseña por usuario y película).
   */
  flushReviews(): void {
    for (const review of db.pendingReviews) {
      db.reviews = db.reviews.filter((old) => !(old.user_id === review.user_id && old.movie_id === review.movie_id));
      db.reviews.push(review);
    }
    db.pendingReviews = [];
  },

  addMovies(...movies: MovieDetail[]): void {
    db.movies.push(...movies);
  },
  setMovies(movies: MovieDetail[]): void {
    db.movies = movies;
  },
  addReviews(...reviews: PublicReview[]): void {
    db.reviews.push(...reviews);
  },
  setReviews(reviews: PublicReview[]): void {
    db.reviews = reviews;
  },
  setUsers(users: User[]): void {
    db.users = users;
  },
  addAuditRecords(...records: AuditRecord[]): void {
    db.auditRecords.push(...records);
  },
  setAuditRecords(records: AuditRecord[]): void {
    db.auditRecords = records;
  },

  /** Fija las recomendaciones de un usuario (la `strategy` y los IDs, en orden; los que no existen se descartan). */
  setRecommendations(userId: string, value: { strategy?: RecommendationStrategy; movieIds: string[] }): void {
    db.recommendations.set(userId, { strategy: value.strategy ?? "personalized", movieIds: value.movieIds });
  },

  /** Fija las similares de una película; `null` → `404` (la película no está en el modelo). */
  setSimilar(movieId: string, movieIds: string[] | null): void {
    db.similar.set(movieId, movieIds);
  },

  /** Personaliza la respuesta de `POST /api/chat` en tests. */
  setChatHandler(handler: ((req: ChatRequest, lang: "es" | "en") => ChatResponse) | null): void {
    db.chatHandler = handler;
  },

  /** Pedidos que no coincidieron con ninguna ruta del contrato (los vacía). */
  takeUnhandled(): string[] {
    const unhandled = db.unhandled;
    db.unhandled = [];
    return unhandled;
  },
};
