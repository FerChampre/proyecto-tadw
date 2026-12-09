import { beforeAll, describe, expect, it } from "vitest";
import { apiFetch } from "../../src/api/client";
import {
  getAuditRecords,
  getAuditSummary,
  getMovie,
  getMovieReviews,
  getMovies,
  getRecommendations,
  getSimilar,
  getStatus,
  getUserReviews,
  getUsers,
} from "../../src/api/endpoints";
import { AUDIT_ACTIONS, AUDIT_CATEGORIES, type MovieSummary, type StatusResponse } from "../../src/api/types";
import { TEST_USER_ID } from "./support/env";
import { expectNotReady, findFixedMovie, firstOutOfOrder, isCurated, MISSING_ID } from "./support/fixtures";
import { catchApiError, retryWhileUnavailable } from "./support/http";
import { observedResponses, unavailableWithoutRetryAfter } from "./support/observe";
import {
  auditRecordShape,
  auditSummaryShape,
  CONTRACT_GENRES,
  itemsOf,
  movieDetailShape,
  movieSummaryShape,
  pageOf,
  reviewPageShape,
  recommendationsShape,
  similarShape,
  statusShape,
  userReviewPageShape,
  userShape,
} from "./support/schemas";
import { expectShape, nonEmptyString, object } from "./support/shape";

/**
 * Nivel 4 (spec §14, F11): las respuestas reales del sistema, pedidas con las mismas funciones
 * de `src/api/endpoints.ts` que usa la aplicación, a través del proxy del frontend
 * (`BASE_URL/api/...` → nginx → backend), tienen la forma que espera la aplicación.
 */

let status: StatusResponse;
let movie: MovieSummary;

beforeAll(async () => {
  status = await getStatus();
  movie = await findFixedMovie();
});

describe("Estado, usuarios y géneros", () => {
  it("E4: GET /api/status → state del ciclo de vida y features que salen solo del estado (02 §7)", async () => {
    const body = await getStatus();
    expectShape(body, statusShape, "GET /api/status");
    expect(body.features, `features no corresponde al estado ${body.state}`).toEqual({
      vote: body.state === "curation_finished" || body.state === "indexed",
      recommendations: body.state === "indexed",
      chat: body.state === "indexed",
    });
  });

  it("U2: GET /api/users → los 2.000 usuarios, de usr_0001 a usr_2000, con nombre", async () => {
    const body = await getUsers();
    expectShape(body, itemsOf(userShape), "GET /api/users");
    expect(body.items).toHaveLength(2000);
    const ids = body.items.map((user) => user.user_id).sort();
    expect(new Set(ids).size, "user_id repetidos").toBe(2000);
    expect([ids[0], ids.at(-1)]).toEqual(["usr_0001", "usr_2000"]);
  });

  it("C5: GET /api/genres → los 25 géneros del catálogo cerrado (01 §3.1.1, 05 §1)", async () => {
    const body = await apiFetch<{ items: { value: string; label: string }[] }>("/api/genres");
    expectShape(body, itemsOf(object({ value: nonEmptyString, label: nonEmptyString })), "GET /api/genres");
    expect(body.items.map((item) => item.value).sort()).toEqual([...CONTRACT_GENRES].sort());
  });
});

describe("Catálogo y ficha", () => {
  it("C1: GET /api/movies sin parámetros → Page<MovieSummary>, página 1 de 24 (03 §4)", async () => {
    const page = await getMovies();
    expectShape(page, pageOf(movieSummaryShape), "GET /api/movies");
    expect(page).toMatchObject({ page: 1, page_size: 24 });
    expect(page.items).toHaveLength(Math.min(24, page.total));
    if (isCurated(status)) {
      for (const item of page.items) {
        expect(item.genres, `${item.id}: genres después de la curación`).not.toBeNull();
        for (const genre of item.genres ?? []) expect(CONTRACT_GENRES, `${item.id}: género fuera del catálogo`).toContain(genre);
      }
    }
  });

  it("C4/C7: page y page_size → otra página; una página que no existe viene vacía con el total", async () => {
    const first = await getMovies({ q: "the", pageSize: 5 });
    const second = await getMovies({ q: "the", page: 2, pageSize: 5 });
    expectShape(second, pageOf(movieSummaryShape), "GET /api/movies?q=the&page=2&page_size=5");
    expect(second).toMatchObject({ page: 2, page_size: 5, total: first.total });
    const firstIds = new Set(first.items.map((item) => item.id));
    expect(second.items.filter((item) => firstIds.has(item.id)), "la página 2 repite películas de la 1").toEqual([]);

    const beyond = await getMovies({ q: "matrix", page: 999 });
    expect(beyond).toMatchObject({ items: [], page: 999 });
    expect(beyond.total, "C7 necesita el total para decir que la página no existe").toBeGreaterThan(0);
  });

  it("C3: q y genre juntos → solo películas con el texto en el título y ese género", async () => {
    const page = await getMovies({ q: "matrix", genre: "Action", pageSize: 100 });
    expectShape(page, pageOf(movieSummaryShape), "GET /api/movies?q=matrix&genre=Action");
    expect(page.items.length).toBeGreaterThan(0);
    for (const item of page.items) {
      expect(item.title.toLowerCase()).toContain("matrix");
      expect(item.genres ?? []).toContain("Action");
    }
    const onlyQuery = await getMovies({ q: "matrix", pageSize: 1 });
    expect(page.total).toBeLessThanOrEqual(onlyQuery.total);
  });

  it("C5: genre fuera del catálogo → 400 invalid_request con field genre", async () => {
    const error = await catchApiError(getMovies({ genre: "Inventado" }));
    expect(error).toMatchObject({ status: 400, code: "invalid_request", field: "genre" });
  });

  it("D1/D8: GET /api/movies/{id} → MovieDetail con los campos de 01 §3.1 y released a medianoche UTC", async () => {
    const detail = await getMovie(movie.id);
    expectShape(detail, movieDetailShape, `GET /api/movies/${movie.id}`);
    // Lo que muestra la tarjeta del catálogo coincide con la ficha.
    expect({ id: detail.id, title: detail.title, year: detail.year, genres: detail.genres, poster: detail.poster }).toEqual({
      id: movie.id,
      title: movie.title,
      year: movie.year,
      genres: movie.genres,
      poster: movie.poster,
    });
    expect(detail.imdb?.rating ?? null).toBe(movie.imdb?.rating ?? null);
    if (detail.released !== null) {
      expect(detail.released, "F15: released es una fecha sin hora (medianoche UTC)").toMatch(/T00:00:00(\.0+)?Z$/);
    }
    if (isCurated(status)) {
      expect(detail.title).toBe(detail.title.trim().replace(/\s{2,}/g, " "));
      expect(detail.genres).not.toBeNull();
      expect(["movie", "series"]).toContain(detail.type);
      expect(detail.imdb?.id, "imdb.id es obligatorio después de la curación").toEqual(expect.any(Number));
      if (detail.year !== null) expect(detail.year).toBeGreaterThanOrEqual(1870);
      if (detail.runtime !== null) expect(detail.runtime).toBeGreaterThan(0);
      const rating = detail.imdb?.rating ?? null;
      if (rating !== null) expect(rating >= 0 && rating <= 10, `imdb.rating ${rating} fuera de 0..10`).toBe(true);
    }
  });
});

describe("Reseñas", () => {
  it("F6: GET /api/users/usr_2000/reviews → Page<UserReview> hidratada, sin user_email, por fecha descendente", async () => {
    const [page, users] = await Promise.all([getUserReviews(TEST_USER_ID, { pageSize: 100 }), getUsers()]);
    expectShape(page, userReviewPageShape, `GET /api/users/${TEST_USER_ID}/reviews`);
    expect(page).toMatchObject({ page: 1, page_size: 100 });
    expect(page.total).toBeGreaterThan(0);
    const userName = users.items.find((user) => user.user_id === TEST_USER_ID)?.user_name;
    for (const review of page.items) {
      expect(review).not.toHaveProperty("user_email");
      expect(review).toMatchObject({ user_id: TEST_USER_ID, user_name: userName });
      if (isCurated(status)) {
        expect(review.movie).not.toBeNull();
        expect(review.movie?.id).toBe(review.movie_id);
      }
    }
    const dates = page.items.map((review) => review.date);
    expect(firstOutOfOrder(dates), `fechas fuera de orden: ${JSON.stringify(dates)}`).toBe(-1);
  });

  it("F6: usuario con formato válido que no está en la lista → 404; formato inválido → 400 field user_id", async () => {
    expect(await catchApiError(getUserReviews("usr_9999"))).toMatchObject({ status: 404, code: "not_found" });
    expect(await catchApiError(getUserReviews("usr_99"))).toMatchObject({ status: 400, code: "invalid_request", field: "user_id" });
  });

  it("D1/D7: GET /api/movies/{id}/reviews → Page<PublicReview> de esa película, 10 por página, sin user_email", async () => {
    // Una película con reseñas seguro: la de la reseña más reciente de usr_2000.
    const latest = (await getUserReviews(TEST_USER_ID, { pageSize: 1 })).items[0];
    expect(latest, `${TEST_USER_ID} no tiene reseñas`).toBeDefined();
    const movieId = latest?.movie_id ?? "";
    const page = await getMovieReviews(movieId, { pageSize: 10 });
    expectShape(page, reviewPageShape, `GET /api/movies/${movieId}/reviews`);
    expect(page).toMatchObject({ page: 1, page_size: 10 });
    expect(page.total).toBeGreaterThan(0);
    for (const review of page.items) {
      expect(review.movie_id).toBe(movieId);
      expect(review).not.toHaveProperty("user_email");
    }
  });
});

describe("Recomendaciones y similares (spec §10)", () => {
  it("M1/M2/M7: recomendaciones de usr_2000 con limit 12 → strategy y hasta 12 películas con score (o 503 not_ready si no están habilitadas)", async () => {
    if (!status.features.recommendations) {
      expectNotReady(await catchApiError(getRecommendations(TEST_USER_ID, { limit: 12 })), ["initializing", "curation_started", "curation_finished"]);
      return;
    }
    // Con `indexed`, el recomendador puede estar cargando su modelo: 503 dependency_unavailable (05 §1).
    const body = await retryWhileUnavailable(() => getRecommendations(TEST_USER_ID, { limit: 12 }));
    expectShape(body, recommendationsShape, `GET /api/users/${TEST_USER_ID}/recommendations?limit=12`);
    expect(body.items.length).toBeLessThanOrEqual(12);
    expect(new Set(body.items.map((item) => item.id)).size, "películas repetidas").toBe(body.items.length);

    expect(await catchApiError(getRecommendations("usr_9999", { limit: 12 }))).toMatchObject({ status: 404, code: "not_found" });
    expect(await catchApiError(getRecommendations("usr_99", { limit: 12 }))).toMatchObject({
      status: 400,
      code: "invalid_request",
      field: "user_id",
    });
  });

  it("M6/M7: similares de la película fija con limit 12 → hasta 12 con score; inexistente → 404 (o 503 not_ready si no están habilitadas)", async () => {
    if (!status.features.recommendations) {
      expectNotReady(await catchApiError(getSimilar(movie.id, { limit: 12 })), ["initializing", "curation_started", "curation_finished"]);
      return;
    }
    const body = await retryWhileUnavailable(() => getSimilar(movie.id, { limit: 12 }));
    expectShape(body, similarShape, `GET /api/movies/${movie.id}/similar?limit=12`);
    expect(body.items.length).toBeLessThanOrEqual(12);

    expect(await catchApiError(getSimilar(MISSING_ID, { limit: 12 }))).toMatchObject({ status: 404, code: "not_found" });
  });
});

describe("Auditoría (spec §11)", () => {
  it("A2: GET /api/audit/summary → AuditSummary con la taxonomía de 01 §3.4.1, y los conteos suman el total", async () => {
    const summary = await getAuditSummary();
    expectShape(summary, auditSummaryShape, "GET /api/audit/summary");
    for (const row of summary.by_category) {
      expect(AUDIT_CATEGORIES, "category fuera de la taxonomía").toContain(row.category);
      expect(AUDIT_ACTIONS, "action fuera de la taxonomía").toContain(row.action);
    }
    expect(summary.by_category.reduce((sum, row) => sum + row.count, 0)).toBe(summary.total_records);
    expect(summary.last_record_at === null, "last_record_at es null solo sin registros").toBe(summary.total_records === 0);
  });

  it("A2: GET /api/audit/records → Page<AuditRecord> de 24, los más recientes primero", async () => {
    const page = await getAuditRecords();
    expectShape(page, pageOf(auditRecordShape), "GET /api/audit/records");
    expect(page).toMatchObject({ page: 1, page_size: 24 });
    const dates = page.items.map((record) => record.occurred_at);
    expect(firstOutOfOrder(dates), `occurred_at fuera de orden: ${JSON.stringify(dates)}`).toBe(-1);
  });

  it("A3: source=llm → solo imputaciones del LLM con justificación; el total cuadra con los imputados del resumen", async () => {
    const summary = await getAuditSummary();
    const page = await getAuditRecords({ source: "llm", pageSize: 100 });
    expectShape(page, pageOf(auditRecordShape), "GET /api/audit/records?source=llm");
    for (const record of page.items) {
      expect(record).toMatchObject({ source: "llm", action: "imputed" });
      expect(record.justification?.trim(), `${record.record_id}: un registro del LLM sin justificación`).toBeTruthy();
      expect(record.llm_input?.trim(), `${record.record_id}: un registro del LLM sin la reseña que evaluó`).toBeTruthy();
    }
    if (status.state === "indexed") {
      const imputed = summary.by_category.filter((row) => row.action === "imputed").reduce((sum, row) => sum + row.count, 0);
      expect(page.total).toBe(imputed);
    }
  });

  it("A6: document_id → solo los registros de ese documento", async (ctx) => {
    const first = (await getAuditRecords({ pageSize: 1 })).items[0];
    if (!first) return ctx.skip("todavía no hay registros de auditoría");
    const page = await getAuditRecords({ documentId: first.document_id, pageSize: 100 });
    expectShape(page, pageOf(auditRecordShape), `GET /api/audit/records?document_id=${first.document_id}`);
    expect(page.items.map((record) => record.record_id)).toContain(first.record_id);
    expect(page.items.filter((record) => record.document_id !== first.document_id)).toEqual([]);
  });

  it("§12.1: un filtro inválido llega al auditor y vuelve su 400 tal cual", async () => {
    const error = await catchApiError(getAuditRecords({ source: "inventado" }));
    expect(error).toMatchObject({ status: 400, code: "invalid_request", field: "source" });
  });
});

// Va al final del archivo: el último test revisa los 503 que aparecieron en todos los anteriores.
describe("Errores reales (03 §4.1, spec §12)", () => {
  it("D2: ID de película con formato inválido → 400 invalid_request con field movie_id", async () => {
    expect(await catchApiError(getMovie("zzz"))).toMatchObject({ status: 400, code: "invalid_request", field: "movie_id" });
    expect(await catchApiError(getMovieReviews("zzz"))).toMatchObject({ status: 400, code: "invalid_request", field: "movie_id" });
  });

  it("D2: ID con formato válido que no existe → 404 not_found", async () => {
    expect(await catchApiError(getMovie(MISSING_ID))).toMatchObject({ status: 404, code: "not_found", field: null });
    expect(await catchApiError(getMovieReviews(MISSING_ID))).toMatchObject({ status: 404, code: "not_found" });
  });

  it("§12: ruta desconocida /api/nada → 404 not_found en JSON", async () => {
    expect(await catchApiError(apiFetch("/api/nada"))).toMatchObject({ status: 404, code: "not_found" });
  });

  it("§12.1: método no permitido → 405 con code invalid_request", async () => {
    expect(await catchApiError(apiFetch("/api/genres", { method: "DELETE" }))).toMatchObject({ status: 405, code: "invalid_request" });
  });

  it("§12.1: page_size fuera de 1..100 → 400 con field page_size", async () => {
    expect(await catchApiError(getMovies({ pageSize: 101 }))).toMatchObject({ status: 400, code: "invalid_request", field: "page_size" });
  });

  it("§12.1: todo 503 que apareció en este archivo trae Retry-After", (ctx) => {
    const unavailable = observedResponses().filter((response) => response.status === 503);
    if (unavailable.length === 0) {
      ctx.skip("no apareció ningún 503 (todo habilitado y sin dependencias caídas); setup.ts lo revisa igual en cada archivo");
    }
    expect(unavailableWithoutRetryAfter()).toEqual([]);
  });
});
