/**
 * Respuestas de la API pública del backend (05 §1) y vistas de 01 §4, escritas a mano (F2).
 *
 * Datos sucios (spec §12, 01 §5): durante la curación solo `id` y `title` están garantizados.
 * Por eso casi todo es `| null`, aunque después de la curación el contrato diga que no lo es:
 * la interfaz omite lo que falta en vez de romperse. Las listas también pueden venir `null`.
 */

// ---------------------------------------------------------------------------
// Estado del sistema (02 §2, 05 §1 `GET /status`)

export const SYSTEM_STATES = ["initializing", "curation_started", "curation_finished", "indexed"] as const;
export type SystemState = (typeof SYSTEM_STATES)[number];

export function isSystemState(value: unknown): value is SystemState {
  return typeof value === "string" && (SYSTEM_STATES as readonly string[]).includes(value);
}

export interface Features {
  vote: boolean;
  recommendations: boolean;
  chat: boolean;
}

export interface StatusResponse {
  state: SystemState;
  features: Features;
}

// ---------------------------------------------------------------------------
// Envoltorios comunes (03 §4)

export interface ItemsResponse<T> {
  items: T[];
}

/** `Page<T>` de 03 §4: `page` desde 1, `page_size` por defecto 24 y máximo 100. */
export interface Page<T> {
  items: T[];
  page: number;
  page_size: number;
  total: number;
}

/**
 * Respuesta de una lectura con texto libre traducible (ficha, reseñas): el encabezado
 * `Content-Language` de la respuesta, o `null` si no vino (spec §4.3, F27).
 */
export type WithContentLanguage<T> = T & { contentLanguage: string | null };

// ---------------------------------------------------------------------------
// Usuarios (01 §3.3, `GET /users`)

export interface User {
  user_id: string;
  user_name: string;
}

// ---------------------------------------------------------------------------
// Géneros (spec §3.5, §4.4, F26)

/** Un género: `value` va en la URL y en los pedidos; `label` es lo que se muestra. */
export interface Genre {
  value: string;
  label: string;
}

// ---------------------------------------------------------------------------
// Películas (01 §3.1 y §4)

type MovieType = "movie" | "series";

interface MovieSummaryImdb {
  rating: number | null;
}

/** `MovieSummary`: listados, recomendaciones y similares. */
export interface MovieSummary {
  id: string;
  title: string;
  year: number | null;
  genres: string[] | null;
  poster: string | null;
  imdb: MovieSummaryImdb | null;
}

interface MovieDetailImdb {
  id: number | null;
  rating: number | null;
  votes: number | null;
}

/** `MovieDetail`: la ficha. `released` es una fecha ISO a medianoche UTC (F15). */
export interface MovieDetail {
  id: string;
  title: string;
  year: number | null;
  /** Minutos. */
  runtime: number | null;
  genres: string[] | null;
  plot: string | null;
  fullplot: string | null;
  poster: string | null;
  cast: string[] | null;
  directors: string[] | null;
  writers: string[] | null;
  countries: string[] | null;
  languages: string[] | null;
  released: string | null;
  rated: string | null;
  /** `movie` o `series`; con datos sucios puede venir otro valor. */
  type: MovieType | (string & {}) | null;
  imdb: MovieDetailImdb | null;
}

/** Ítem de recomendaciones y similares: `MovieSummary` más el `score` (que no se muestra, spec §10). */
export interface ScoredMovie extends MovieSummary {
  score: number;
}

export type RecommendationStrategy = "personalized" | "popular_fallback";

/** `GET /users/{user_id}/recommendations`. Puede traer menos ítems que `limit` (spec §12.1). */
export interface Recommendations {
  strategy: RecommendationStrategy;
  items: ScoredMovie[];
}

/** `GET /movies/{movie_id}/similar`. Puede traer menos ítems que `limit` (spec §12.1). */
export interface SimilarMovies {
  items: ScoredMovie[];
}

// ---------------------------------------------------------------------------
// Reseñas (01 §3.2 y §4)

type RatingSource = "llm" | "user";

/**
 * `PublicReview` (sin `user_email`). Durante la curación `user_id` puede venir vacío o como
 * `usr_0000`, `movie_id` puede apuntar a una película que no existe, y `rating`, `comment` y
 * `date` pueden venir `null`.
 */
export interface PublicReview {
  id: string;
  movie_id: string;
  user_id: string | null;
  user_name: string | null;
  /** Entero de 1 a 5. */
  rating: number | null;
  rating_source: RatingSource | null;
  comment: string | null;
  /** ISO-8601 UTC con hora. */
  date: string | null;
}

/**
 * Reseña del historial de un usuario (`GET /users/{user_id}/reviews`): `PublicReview` hidratada
 * por el backend con `MovieSummary | null` (nunca se pide `GET /api/movies/{id}` desde la lista).
 */
export interface UserReview extends PublicReview {
  movie: MovieSummary | null;
}

/** Cuerpo de `POST /movies/{movie_id}/reviews`: `comment` ya sin espacios al inicio ni al final. */
export interface ReviewSubmission {
  user_id: string;
  rating: number;
  comment: string;
}

/** `202` de `POST /movies/{movie_id}/reviews`. */
export interface ReviewAccepted {
  message_id: string;
}

// ---------------------------------------------------------------------------
// Auditoría (01 §3.4, 05 §4)

/** Taxonomía cerrada de 01 §3.4.1, en el orden del contrato. */
export const AUDIT_CATEGORIES = [
  "duplicate_movie",
  "missing_title",
  "invalid_year",
  "invalid_runtime",
  "malformed_genres",
  "invalid_imdb_rating",
  "invalid_imdb_votes",
  "title_whitespace",
  "spam_comment",
  "invalid_date",
  "orphan_review",
  "duplicate_vote",
  "anonymous_review",
  "rating_wrong_type",
  "rating_out_of_range",
  "missing_rating",
] as const;
export type AuditCategory = (typeof AUDIT_CATEGORIES)[number];

export const AUDIT_ACTIONS = ["normalized", "deleted", "merged", "reassigned", "imputed"] as const;
export type AuditAction = (typeof AUDIT_ACTIONS)[number];

export const AUDIT_COLLECTIONS = ["movies", "reviews"] as const;
export type AuditCollection = (typeof AUDIT_COLLECTIONS)[number];

export const AUDIT_SOURCES = ["rule", "llm"] as const;
export type AuditSource = (typeof AUDIT_SOURCES)[number];

type JsonValue = string | number | boolean | null | JsonValue[] | { [key: string]: JsonValue };

/**
 * `AuditRecord`. `category` y `action` se tipan abiertos porque `/audit` muestra tal cual un
 * código desconocido (spec §11). `before`/`after` vienen como estén (F16).
 */
export interface AuditRecord {
  record_id: string;
  category: AuditCategory | (string & {});
  action: AuditAction | (string & {});
  collection: AuditCollection | (string & {});
  document_id: string;
  field: string | null;
  before: JsonValue;
  after: JsonValue;
  source: AuditSource | (string & {});
  /** Obligatoria si `source` es `llm`. */
  justification: string | null;
  /**
   * Texto que evaluó el LLM (el `comment` de la reseña); solo si `source` es `llm`. El
   * auditor lo manda siempre (`null` si no aplica); es opcional acá para los registros de
   * ejemplo de los tests, capturados antes de que existiera.
   */
  llm_input?: string | null;
  occurred_at: string;
}

export interface AuditSummaryRow {
  category: AuditCategory | (string & {});
  action: AuditAction | (string & {});
  count: number;
}

/** `GET /audit/summary`. `last_record_at` es `null` si no hay registros. */
export interface AuditSummary {
  total_records: number;
  by_category: AuditSummaryRow[];
  last_record_at: string | null;
}

// ---------------------------------------------------------------------------
// Errores (03 §4.1)

export type ErrorCode = "invalid_request" | "not_found" | "not_ready" | "dependency_unavailable" | "internal_error";

// ---------------------------------------------------------------------------
// Chatbot conversacional (POST /api/chat)

export type ChatRole = "user" | "assistant";

export interface ChatHistoryItem {
  role: ChatRole;
  content: string;
}

export interface ChatRequest {
  message: string;
  history?: ChatHistoryItem[];
  user_id?: string;
}

export interface ChatResponse {
  reply: string;
  movies: MovieSummary[];
}

