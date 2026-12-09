import { AUDIT_SOURCES, SYSTEM_STATES } from "../../../src/api/types";
import {
  anyValue,
  arrayOf,
  boolean,
  type Check,
  integer,
  intRange,
  isoDateTime,
  matches,
  nonEmptyString,
  nullable,
  number,
  object,
  oneOf,
  string,
} from "./shape";

/**
 * Forma de cada respuesta de la API pública (05 §1) tal como la tipa `src/api/types.ts`.
 * Los `| null` de esos tipos (datos sucios durante la curación, spec §12) se aceptan acá
 * también: lo que se comprueba es que la aplicación pueda leer la respuesta real.
 */

/** ID de película o reseña: 24 caracteres hex en minúscula (01 §2.1, D1). */
const hexId = matches(/^[0-9a-f]{24}$/, "ID hex de 24 caracteres en minúscula");

const userId = matches(/^usr_\d{4}$/, "user_id con formato usr_NNNN");

const uuid = matches(/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i, "UUID");

const stringList = nullable(arrayOf(string));

/** `Page<T>` de 03 §4. */
export function pageOf(item: Check, extraFields: Record<string, Check> = {}): Check {
  return object({ items: arrayOf(item), page: intRange(1), page_size: intRange(1, 100), total: intRange(0), ...extraFields });
}

/**
 * `contentLanguage` no es del contrato: lo agrega el cliente de la aplicación (`endpoints.ts`) a la
 * ficha y a las reseñas con el `Content-Language` de la respuesta (cambio 01, spec §4.3).
 */
const clientContentLanguage = { contentLanguage: nullable(string) };

export function itemsOf(item: Check): Check {
  return object({ items: arrayOf(item) });
}

export const statusShape = object({
  state: oneOf(...SYSTEM_STATES),
  features: object({ vote: boolean, recommendations: boolean, chat: boolean }),
});

export const userShape = object({ user_id: userId, user_name: nonEmptyString });

const movieSummaryFields = {
  id: hexId,
  title: nonEmptyString,
  year: nullable(integer),
  genres: stringList,
  poster: nullable(string),
  imdb: nullable(object({ rating: nullable(number) })),
};

export const movieSummaryShape = object(movieSummaryFields);

/** `MovieSummary` + `score` (recomendaciones y similares). */
const scoredMovieShape = object({ ...movieSummaryFields, score: number });

/** `MovieDetail`: todos los campos de 01 §3.1 salvo los que quedan fuera del contrato (D8). */
export const movieDetailShape = object({
  id: hexId,
  title: nonEmptyString,
  year: nullable(integer),
  runtime: nullable(integer),
  genres: stringList,
  plot: nullable(string),
  fullplot: nullable(string),
  poster: nullable(string),
  cast: stringList,
  directors: stringList,
  writers: stringList,
  countries: stringList,
  languages: stringList,
  released: nullable(isoDateTime),
  rated: nullable(string),
  type: nullable(string),
  imdb: nullable(object({ id: nullable(integer), rating: nullable(number), votes: nullable(integer) })),
  ...clientContentLanguage,
});

const publicReviewFields = {
  id: hexId,
  movie_id: hexId,
  user_id: nullable(string),
  user_name: nullable(string),
  rating: nullable(intRange(1, 5)),
  rating_source: nullable(oneOf("llm", "user")),
  comment: nullable(string),
  date: nullable(isoDateTime),
};

/** `PublicReview`: sin `user_email` ni `movie` (01 §4); `object` rechaza cualquier campo de más. */
export const publicReviewShape = object(publicReviewFields);

/** `Page<PublicReview>` tal como la devuelve el cliente: con el `contentLanguage` que suma `endpoints.ts`. */
export const reviewPageShape = pageOf(publicReviewShape, clientContentLanguage);

/** `UserReview`: `PublicReview` hidratada con `movie: MovieSummary | null` en `GET /api/users/{id}/reviews`. */
export const userReviewShape = object({
  ...publicReviewFields,
  movie: nullable(movieSummaryShape),
});

/** `Page<UserReview>` hidratada tal como la devuelve el cliente en `GET /api/users/{id}/reviews`. */
export const userReviewPageShape = pageOf(userReviewShape, clientContentLanguage);

export const recommendationsShape = object({
  strategy: oneOf("personalized", "popular_fallback"),
  items: arrayOf(scoredMovieShape),
});

export const similarShape = itemsOf(scoredMovieShape);

export const chatResponseShape = object({
  reply: nonEmptyString,
  movies: arrayOf(movieSummaryShape),
});

export const reviewAcceptedShape = object({ message_id: uuid });

/** `AuditRecord` (01 §4). `category` y `action` abiertos: `/audit` muestra un código desconocido tal cual. */
export const auditRecordShape = object({
  record_id: uuid,
  category: nonEmptyString,
  action: nonEmptyString,
  collection: nonEmptyString,
  document_id: hexId,
  field: nullable(string),
  before: anyValue,
  after: anyValue,
  source: oneOf(...AUDIT_SOURCES),
  justification: nullable(string),
  llm_input: nullable(string),
  occurred_at: isoDateTime,
});

export const auditSummaryShape = object({
  total_records: intRange(0),
  by_category: arrayOf(object({ category: nonEmptyString, action: nonEmptyString, count: intRange(0) })),
  last_record_at: nullable(isoDateTime),
});

/** Catálogo cerrado de géneros (01 §3.1.1), en el orden del contrato. */
export const CONTRACT_GENRES = [
  "Action",
  "Adventure",
  "Animation",
  "Biography",
  "Comedy",
  "Crime",
  "Documentary",
  "Drama",
  "Family",
  "Fantasy",
  "Film-Noir",
  "History",
  "Horror",
  "Music",
  "Musical",
  "Mystery",
  "News",
  "Romance",
  "Sci-Fi",
  "Short",
  "Sport",
  "Talk-Show",
  "Thriller",
  "War",
  "Western",
] as const;
