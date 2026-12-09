import type { AuditRecord, MovieDetail, MovieSummary, PublicReview, User } from "../api/types";
import { sampleAuditRecords, sampleMovies, sampleReviews } from "./fixtureData";

/**
 * Datos de prueba con la forma exacta de la API real. Las películas, las reseñas y los registros
 * de auditoría salen de una muestra real (`fixtureData.ts`); los usuarios se generan (2.000,
 * como el backend) con algunos nombres reales fijos. `mockBackend.ts` arma su base con esto.
 *
 * Para datos sucios (spec §12) están `makeMovie`, `makeReview`, `makeAuditRecord` y `dirty`.
 */

/** Catálogo cerrado de 01 §3.1.1, en el orden de `GET /api/genres`. */
export const GENRES: string[] = [
  "Action", "Adventure", "Animation", "Biography", "Comedy", "Crime", "Documentary", "Drama", "Family",
  "Fantasy", "Film-Noir", "History", "Horror", "Music", "Musical", "Mystery", "News", "Romance", "Sci-Fi",
  "Short", "Sport", "Talk-Show", "Thriller", "War", "Western",
];

/**
 * Etiquetas en español de los géneros, como las daría `GET /api/genres` con la cookie `lang=es` y pares
 * `{ value, label }` (cambio 01, F26). El valor (`Sci-Fi`) es el que va en la URL y en los pedidos.
 */
export const GENRE_LABELS_ES: Record<string, string> = {
  Action: "Acción", Adventure: "Aventura", Animation: "Animación", Biography: "Biografía", Comedy: "Comedia",
  Crime: "Crimen", Documentary: "Documental", Drama: "Drama", Family: "Familiar", Fantasy: "Fantasía",
  "Film-Noir": "Cine negro", History: "Historia", Horror: "Terror", Music: "Música", Musical: "Musical",
  Mystery: "Misterio", News: "Noticias", Romance: "Romance", "Sci-Fi": "Ciencia ficción", Short: "Cortometraje",
  Sport: "Deportes", "Talk-Show": "Programa de entrevistas", Thriller: "Suspenso", War: "Bélica", Western: "Wéstern",
};

// ---------------------------------------------------------------------------
// Usuarios

const FIRST_NAMES = [
  "Nathan", "Logan", "Benjamin", "Olivia", "Marcus", "Daniel", "Sofia", "Emma", "Liam", "Noah",
  "Ava", "Mia", "Lucas", "Ethan", "Chloe", "Grace", "Henry", "Jack", "Leah", "Owen",
  "Ruby", "Samuel", "Zoe", "Aria", "Caleb", "Ella", "Gabriel", "Hannah", "Isaac", "Julia",
  "Kevin", "Laura", "Mason", "Nora", "Oscar", "Paula", "Riley", "Sarah", "Tyler", "Victor",
];
const LAST_NAMES = [
  "Perez", "Williams", "Allen", "King", "Garcia", "Smith", "Johnson", "Brown", "Jones", "Miller",
  "Davis", "Rodriguez", "Martinez", "Hernandez", "Lopez", "Gonzalez", "Wilson", "Anderson", "Thomas", "Taylor",
  "Moore", "Jackson", "Martin", "Lee", "Thompson", "White", "Harris", "Sanchez", "Clark", "Ramirez",
  "Lewis", "Robinson", "Walker", "Young", "Wright", "Scott", "Torres", "Nguyen", "Hill", "Flores",
  "Green", "Adams", "Nelson", "Baker", "Hall", "Rivera", "Campbell", "Mitchell", "Carter", "Roberts",
];

/** Nombres fijos: los tres primeros son los reales; los otros sirven para buscar sin acentos (U2). */
const NAME_OVERRIDES: Record<string, string> = {
  usr_0001: "Nathan Perez",
  usr_0002: "Logan Perez",
  usr_0003: "Benjamin Williams",
  usr_0042: "Isabella Sanchez",
  usr_0100: "Lucía Pérez",
  usr_0101: "Martín Núñez",
};

function userIdFor(index: number): string {
  return `usr_${String(index).padStart(4, "0")}`;
}

/** `usr_0001` a `usr_2000`, como `GET /api/users`. */
export const USERS: User[] = Array.from({ length: 2000 }, (_, i) => {
  const user_id = userIdFor(i + 1);
  const user_name = NAME_OVERRIDES[user_id] ?? `${FIRST_NAMES[i % FIRST_NAMES.length]} ${LAST_NAMES[Math.floor(i / FIRST_NAMES.length) % LAST_NAMES.length]}`;
  return { user_id, user_name };
});

const userNames = new Map(USERS.map((user) => [user.user_id, user.user_name]));

function userName(userId: string): string {
  const name = userNames.get(userId);
  if (!name) throw new Error(`usuario de prueba inexistente: ${userId}`);
  return name;
}

// ---------------------------------------------------------------------------
// IDs conocidos de la muestra

export const IDS = {
  /** The Matrix (1999): 25 reseñas, 3 páginas de 10 (D7). */
  matrix: "573a139bf29313caabcf3d23",
  /** Armitage: Dual Matrix: `released: "2002-10-01T00:00:00Z"` (D8), runtime 90. */
  armitage: "573a13a7f29313caabd1bee8",
  /** Band of Brothers: `type: "series"`. */
  bandOfBrothers: "573a139ff29313caabd003c4",
  /** A Sunday Kind of Love: `imdb.rating: null` y `rated: null` (datos reales). */
  sundayKindOfLove: "573a13eef29313caabdd6ff4",
  /** The Godfather: `fullplot` distinto de `plot` (D3). */
  godfather: "573a1396f29313caabce4a9a",
  /** Usuario con 12 reseñas en la muestra: 2 páginas de 10 en `/users/usr_0042`. */
  userWithReviews: "usr_0042",
  /** Usuario de la lista sin ninguna reseña en la muestra. */
  userWithoutReviews: "usr_2000",
} as const;

// ---------------------------------------------------------------------------
// Películas, reseñas y auditoría

function byTitle(a: { title: string }, b: { title: string }): number {
  // Orden binario, como el `sort` por título de Mongo en `catalog-api`.
  return a.title < b.title ? -1 : a.title > b.title ? 1 : 0;
}

/** Las 30 películas de la muestra, ordenadas por título como `GET /api/movies`. */
export const MOVIES: MovieDetail[] = [...sampleMovies].sort(byTitle);

/** Reseñas de la muestra, con el `user_name` de `USERS` (en la muestra son los reales). */
export const REVIEWS: PublicReview[] = sampleReviews.map((review) => ({
  ...review,
  user_name: review.user_id ? (userNames.get(review.user_id) ?? review.user_name) : review.user_name,
}));

/** Registros reales de auditoría: 2 por cada `(category, action)` de regla y 3 por cada una del LLM. */
export const AUDIT_RECORDS: AuditRecord[] = sampleAuditRecords;

export function findMovie(movieId: string): MovieDetail {
  const movie = MOVIES.find((candidate) => candidate.id === movieId);
  if (!movie) throw new Error(`película de prueba inexistente: ${movieId}`);
  return movie;
}

/** La vista `MovieSummary` de una ficha, como la arma `catalog-api`. */
export function toSummary(movie: MovieDetail): MovieSummary {
  return {
    id: movie.id,
    title: movie.title,
    year: movie.year,
    genres: movie.genres,
    poster: movie.poster,
    imdb: movie.imdb ? { rating: movie.imdb.rating } : null,
  };
}

// ---------------------------------------------------------------------------
// Constructores (datos sucios incluidos)

let hexCounter = 0;

/** Un ObjectId hex de 24 caracteres nuevo y único (para películas y reseñas inventadas). */
export function nextHexId(): string {
  hexCounter += 1;
  return `ffff${hexCounter.toString(16).padStart(20, "0")}`;
}

/** Una ficha completa, con los valores que se pisen. */
export function makeMovie(overrides: Partial<MovieDetail> = {}): MovieDetail {
  return {
    id: nextHexId(),
    title: "Película de prueba",
    year: 2001,
    runtime: 101,
    genres: ["Drama"],
    plot: "Una sinopsis de prueba.",
    fullplot: null,
    poster: "https://m.media-amazon.com/images/M/test-poster.jpg",
    cast: ["Actriz Uno", "Actor Dos"],
    directors: ["Directora"],
    writers: ["Guionista"],
    countries: ["Argentina"],
    languages: ["Spanish"],
    released: "2001-05-04T00:00:00Z",
    rated: "PG-13",
    type: "movie",
    imdb: { id: 1000001, rating: 7.1, votes: 1234 },
    ...overrides,
  };
}

/** Una reseña, con los valores que se pisen. Por defecto, de `usr_0003` a The Matrix. */
export function makeReview(overrides: Partial<PublicReview> = {}): PublicReview {
  return {
    id: nextHexId(),
    movie_id: IDS.matrix,
    user_id: "usr_0003",
    user_name: userName("usr_0003"),
    rating: 4,
    rating_source: null,
    comment: "Muy buena.",
    date: "2026-11-20T15:30:00Z",
    ...overrides,
  };
}

/** Un registro de auditoría, con los valores que se pisen. */
export function makeAuditRecord(overrides: Partial<AuditRecord> = {}): AuditRecord {
  return {
    record_id: crypto.randomUUID(),
    category: "invalid_year",
    action: "normalized",
    collection: "movies",
    document_id: IDS.matrix,
    field: "year",
    before: "1999è",
    after: 1999,
    source: "rule",
    justification: null,
    occurred_at: "2026-12-06T06:00:00.000Z",
    ...overrides,
  };
}

/** Datos sucios típicos de la curación (01 §5, spec §12). */
export const dirty = {
  /** Solo `id` y `title`; todo lo demás `null` o vacío (D4, C8). */
  movie: (overrides: Partial<MovieDetail> = {}): MovieDetail =>
    makeMovie({
      title: "Película sucia",
      year: null,
      runtime: null,
      genres: [],
      plot: "",
      fullplot: null,
      poster: null,
      cast: [],
      directors: [],
      writers: [],
      countries: [],
      languages: [],
      released: null,
      rated: null,
      imdb: { id: null, rating: null, votes: null },
      ...overrides,
    }),
  /** Sin nota, sin comentario y sin fecha (D5). */
  review: (overrides: Partial<PublicReview> = {}): PublicReview =>
    makeReview({ rating: null, comment: null, date: null, ...overrides }),
  /** Anónima: `usr_0000`, que no está en la lista (spec §8: el nombre no enlaza). */
  anonymousReview: (overrides: Partial<PublicReview> = {}): PublicReview =>
    makeReview({ user_id: "usr_0000", user_name: "Anonymous", ...overrides }),
};
