import { describe, expect, it } from "vitest";
import { GENRES, IDS } from "../test/fixtures";
import { mockBackend } from "../test/mockBackend";
import {
  buildQuery,
  getAuditRecords,
  getAuditSummary,
  getGenres,
  getMovie,
  getMovieReviews,
  getMovies,
  getRecommendations,
  getSimilar,
  getStatus,
  getUserReviews,
  getUsers,
  normalizeGenres,
  postChat,
  postReview,
} from "./endpoints";

function lastQuery(path: string): string {
  const request = mockBackend.requests("*", path).at(-1);
  if (!request) throw new Error(`no hubo pedido a ${path}`);
  return request.search.toString();
}

describe("buildQuery", () => {
  it("omite null, undefined y vacíos, y codifica los valores", () => {
    expect(buildQuery({ q: "love & war", genre: null, page: 2, page_size: undefined, x: "" })).toBe("?q=love+%26+war&page=2");
    expect(buildQuery({ a: null })).toBe("");
  });
});

describe("endpoints: una función por ruta de 05 §1", () => {
  it("N3/C3: getMovies arma la query con los valores ya leídos (q sin espacios, sin parámetros repetidos)", async () => {
    await getMovies({ q: "  love ", genre: "Drama", page: 2, pageSize: 24 });
    expect(lastQuery("/api/movies")).toBe("q=love&genre=Drama&page=2&page_size=24");
  });

  it("getMovies sin búsqueda no manda q", async () => {
    await getMovies({ q: "   ", page: 1, pageSize: 24 });
    expect(lastQuery("/api/movies")).toBe("page=1&page_size=24");
  });

  it("getAuditRecords traduce documentId a document_id y omite los filtros vacíos", async () => {
    await getAuditRecords({ category: "duplicate_movie", action: "merged", source: null, documentId: "573a139bf29313caabcf3d23", page: 1, pageSize: 20 });
    expect(lastQuery("/api/audit/records")).toBe("category=duplicate_movie&action=merged&document_id=573a139bf29313caabcf3d23&page=1&page_size=20");
  });

  it("codifica los segmentos de la ruta", async () => {
    await expect(getMovie("../x")).rejects.toBeDefined();
    expect(mockBackend.requests().some((request) => request.url.pathname === "/api/movies/..%2Fx")).toBe(true);
  });

  it("las 12 rutas devuelven la forma del contrato contra el backend simulado", async () => {
    const status = await getStatus();
    expect(status.features).toEqual({ vote: true, recommendations: true, chat: true });

    const users = await getUsers();
    expect(users.items).toHaveLength(2000);
    expect(users.items[0]).toEqual({ user_id: "usr_0001", user_name: "Nathan Perez" });

    const genres = await getGenres();
    expect(genres).toHaveLength(25);
    expect(genres[0]).toEqual({ value: genres[0]!.value, label: genres[0]!.value });

    const movies = await getMovies({ page: 1, pageSize: 24 });
    expect(movies).toMatchObject({ page: 1, page_size: 24, total: 30 });
    expect(Object.keys(movies.items[0]!).sort()).toEqual(["genres", "id", "imdb", "poster", "title", "year"]);

    const movie = await getMovie(IDS.armitage);
    expect(movie.released).toBe("2002-10-01T00:00:00Z");

    const reviews = await getMovieReviews(IDS.matrix, { page: 3, pageSize: 10 });
    expect(reviews).toMatchObject({ page: 3, page_size: 10, total: 25 });
    expect(reviews.items).toHaveLength(5);
    expect(reviews.items[0]).not.toHaveProperty("movie");

    const userReviews = await getUserReviews(IDS.userWithReviews, { page: 1, pageSize: 10 });
    expect(userReviews.total).toBe(12);
    expect(userReviews.items[0]?.movie?.title).toBeTruthy();

    const recommendations = await getRecommendations(IDS.userWithReviews, { limit: 12 });
    expect(recommendations.strategy).toBe("personalized");
    expect(recommendations.items).toHaveLength(12);
    expect(typeof recommendations.items[0]!.score).toBe("number");

    const similar = await getSimilar(IDS.matrix, { limit: 12 });
    expect(similar.items.length).toBeGreaterThan(0);

    const accepted = await postReview(IDS.matrix, { user_id: "usr_0042", rating: 4, comment: "Muy buena" });
    expect(accepted.message_id).toBeTruthy();

    const summary = await getAuditSummary();
    expect(summary.total_records).toBeGreaterThan(0);

    const records = await getAuditRecords({ source: "llm", page: 1, pageSize: 1 });
    expect(records.items[0]?.source).toBe("llm");
  });
});

describe("idioma en los endpoints (cambio 01, spec §4)", () => {
  it("B1: todas las funciones reenvían lang=es y ninguna lo agrega en inglés", async () => {
    const lang = "es" as const;
    await getStatus({ lang });
    await getUsers({ lang });
    await getGenres({ lang });
    await getMovies({ q: "matrix", page: 1, pageSize: 24 }, { lang });
    await getMovie(IDS.matrix, { lang });
    await getMovieReviews(IDS.matrix, { page: 1, pageSize: 10 }, { lang });
    await getUserReviews(IDS.userWithReviews, { page: 1, pageSize: 10 }, { lang });
    await getRecommendations(IDS.userWithReviews, { limit: 12 }, { lang });
    await getSimilar(IDS.matrix, { limit: 12 }, { lang });
    await getAuditSummary({ lang });
    await getAuditRecords({ page: 1, pageSize: 20 }, { lang });
    await postReview(IDS.matrix, { user_id: "usr_0042", rating: 4, comment: "Muy buena" }, { lang });
    const seen = mockBackend.requestsSeen();
    expect(seen).toHaveLength(12);
    for (const request of seen) {
      expect(request.langs, `${request.method} ${request.path}`).toEqual(["es"]);
      expect(request.queryLangs, `${request.method} ${request.path}`).toEqual([]);
    }
  });

  it("B1: en inglés ninguna lleva lang", async () => {
    await getMovies({ q: "matrix", page: 1, pageSize: 24 }, { lang: "en" });
    await getMovie(IDS.matrix, { lang: "en" });
    await postReview(IDS.matrix, { user_id: "usr_0042", rating: 4, comment: "Muy buena" }, { lang: "en" });
    expect(mockBackend.requestsSeen().map((request) => request.langs)).toEqual([[], [], []]);
  });

  it("B2: postReview con lang=es va a /reviews con la cookie lang=es y el mismo cuerpo", async () => {
    await postReview(IDS.matrix, { user_id: "usr_0042", rating: 4, comment: "Muy buena" }, { lang: "es" });
    const [request] = mockBackend.requests("POST");
    expect(request!.path).toBe(`/api/movies/${IDS.matrix}/reviews`);
    expect(request!.url.search).toBe("");
    expect(request!.langs).toEqual(["es"]);
    expect(request!.body).toEqual({ user_id: "usr_0042", rating: 4, comment: "Muy buena" });
  });

  it("la query de getMovies no lleva lang: lo agrega solo apiFetch", async () => {
    await getMovies({ q: "matrix", page: 1, pageSize: 24 }, { lang: "es" });
    expect(lastQuery("/api/movies")).toBe("q=matrix&page=1&page_size=24");
  });
});

describe("Content-Language en la ficha y las reseñas (spec §4.3)", () => {
  it("getMovie, getMovieReviews y getUserReviews devuelven contentLanguage (null si no vino)", async () => {
    expect((await getMovie(IDS.matrix)).contentLanguage).toBeNull();
    expect((await getMovieReviews(IDS.matrix, { page: 1, pageSize: 10 })).contentLanguage).toBeNull();
    expect((await getUserReviews(IDS.userWithReviews, { page: 1, pageSize: 10 })).contentLanguage).toBeNull();

    mockBackend.setContentLanguage("es");
    const movie = await getMovie(IDS.matrix, { lang: "es" });
    expect(movie.contentLanguage).toBe("es");
    expect(movie.id).toBe(IDS.matrix);
    const reviews = await getMovieReviews(IDS.matrix, { page: 1, pageSize: 10 }, { lang: "es" });
    expect(reviews).toMatchObject({ contentLanguage: "es", page: 1, page_size: 10, total: 25 });
    expect((await getUserReviews(IDS.userWithReviews, { page: 1, pageSize: 10 }, { lang: "es" })).contentLanguage).toBe("es");

    mockBackend.setContentLanguage({ movie: "en", reviews: null });
    expect((await getMovie(IDS.matrix, { lang: "es" })).contentLanguage).toBe("en");
    expect((await getMovieReviews(IDS.matrix, {}, { lang: "es" })).contentLanguage).toBeNull();
  });

  it("el resto de las rutas no agrega contentLanguage", async () => {
    mockBackend.setContentLanguage("es");
    expect(await getMovies({ page: 1, pageSize: 24 }, { lang: "es" })).not.toHaveProperty("contentLanguage");
    expect(await getSimilar(IDS.matrix, { limit: 12 }, { lang: "es" })).not.toHaveProperty("contentLanguage");
  });
});

describe("getGenres: las dos formas de GET /api/genres (spec §4.4, F26)", () => {
  it("B9: con strings (backend actual) la etiqueta es el valor", async () => {
    const genres = await getGenres({ lang: "es" });
    expect(genres).toHaveLength(25);
    expect(genres.every((genre) => genre.label === genre.value)).toBe(true);
    expect(genres.map((genre) => genre.value)).toEqual(GENRES);
  });

  it("B10: con pares se conservan las etiquetas en español y el valor", async () => {
    mockBackend.setGenresShape("pairs");
    const genres = await getGenres({ lang: "es" });
    expect(genres).toHaveLength(25);
    expect(genres.find((genre) => genre.value === "Sci-Fi")).toEqual({ value: "Sci-Fi", label: "Ciencia ficción" });
    expect(genres.map((genre) => genre.value)).toEqual(GENRES);
    // En inglés el backend devolvería el valor como etiqueta.
    const english = await getGenres();
    expect(english.find((genre) => genre.value === "Sci-Fi")).toEqual({ value: "Sci-Fi", label: "Sci-Fi" });
  });

  it("normalizeGenres acepta mezclas y descarta los elementos inválidos y los repetidos", () => {
    expect(
      normalizeGenres([
        "Drama",
        { value: "Sci-Fi", label: "Ciencia ficción" },
        { value: "Comedy" },
        { value: "Horror", label: "  " },
        { value: "", label: "Vacío" },
        { label: "Sin valor" },
        42,
        null,
        "  ",
        "Drama",
        { value: "Sci-Fi", label: "Otra" },
      ]),
    ).toEqual([
      { value: "Drama", label: "Drama" },
      { value: "Sci-Fi", label: "Ciencia ficción" },
      { value: "Comedy", label: "Comedy" },
      { value: "Horror", label: "Horror" },
    ]);
    expect(normalizeGenres(undefined)).toEqual([]);
    expect(normalizeGenres({ items: [] })).toEqual([]);
  });
});

describe("postChat (POST /api/chat)", () => {
  it("envía message/history/user_id con cookie lang y devuelve reply + movies", async () => {
    const res = await postChat(
      {
        message: "Ciencia ficción de los 90",
        history: [{ role: "user", content: "Hola" }],
        user_id: "usr_0042",
      },
      { lang: "es" },
    );
    expect(res.reply).toContain("Ciencia ficción de los 90");
    expect(res.movies).toHaveLength(1);
    const [request] = mockBackend.requests("POST", "/api/chat");
    expect(request?.langs).toEqual(["es"]);
    expect(request?.body).toEqual({
      message: "Ciencia ficción de los 90",
      history: [{ role: "user", content: "Hola" }],
      user_id: "usr_0042",
    });
  });
});
