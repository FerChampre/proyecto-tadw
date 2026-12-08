import { randomUUID } from "node:crypto";
import { beforeAll, describe, expect, it } from "vitest";
import { apiFetch } from "../../src/api/client";
import { getMovieReviews, getStatus, getUserReviews, getUsers, postReview } from "../../src/api/endpoints";
import type { MovieSummary, PublicReview, StatusResponse } from "../../src/api/types";
import { TEST_USER_ID } from "./support/env";
import { expectNotReady, findFixedMovie, MISSING_ID } from "./support/fixtures";
import { catchApiError, eventually } from "./support/http";
import { lastObserved } from "./support/observe";
import { publicReviewShape, reviewAcceptedShape, userReviewShape } from "./support/schemas";
import { expectShape } from "./support/shape";

/**
 * Nivel 4 (spec §14): una reseña de punta a punta, por el camino real
 * frontend → backend → RabbitMQ → catalog-api → Mongo, y vuelta por el listado.
 *
 * Escribe en la base del equipo, a propósito poco (plan §8): una sola reseña de usr_2000 sobre
 * una película fija (el primer resultado de `q=matrix`). catalog-api guarda una reseña por
 * (user_id, movie_id) y gana la más reciente (01 §3.2), así que correrlo de nuevo reemplaza la
 * anterior en vez de sumar otra.
 */

const APPEAR_TIMEOUT_MS = 60_000;
/** Cuánto se espera para ver que un POST rechazado no escribió (la válida aparece en ~1 s). */
const NO_WRITE_WAIT_MS = 5_000;
const NOT_VOTING = ["initializing", "curation_started"];

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));
const reviewsPath = (movieId: string) => `/api/movies/${movieId}/reviews`;

let status: StatusResponse;
let movie: MovieSummary;
/** La reseña publicada por el test de punta a punta, si corrió. */
let published: PublicReview | undefined;

beforeAll(async () => {
  status = await getStatus();
  movie = await findFixedMovie();
});

describe("Reseña de punta a punta (spec §9, §14)", () => {
  it(
    "R3/R9: POST de usr_2000 → 202 con message_id, y en menos de 60 s aparece en las reseñas de la película y del usuario, sin user_email",
    async (ctx) => {
      if (!status.features.vote) return ctx.skip(`features.vote es false (estado ${status.state}): el voto todavía no está habilitado`);

      const users = await getUsers();
      const userName = users.items.find((user) => user.user_id === TEST_USER_ID)?.user_name;
      const comment = `Reseña de prueba del frontend (nivel 4) ${new Date().toISOString()} ${randomUUID().slice(0, 8)}`;
      const rating = 1 + (Date.now() % 5); // cambia entre corridas: lo que aparece es lo de esta
      const sentAt = Date.now();

      const accepted = await postReview(movie.id, { user_id: TEST_USER_ID, rating, comment });
      expectShape(accepted, reviewAcceptedShape, `202 de POST ${reviewsPath(movie.id)}`);
      const response = lastObserved((r) => r.method === "POST" && r.url.endsWith(reviewsPath(movie.id)));
      expect(response?.status, "status del POST").toBe(202);

      const review = await eventually(
        async () => {
          const page = await getMovieReviews(movie.id, { pageSize: 100 });
          return page.items.find((item) => item.user_id === TEST_USER_ID && item.comment === comment);
        },
        { timeoutMs: APPEAR_TIMEOUT_MS, description: `la reseña aparezca en GET ${reviewsPath(movie.id)}` },
      );

      expectShape(review, publicReviewShape, `la reseña nueva en GET ${reviewsPath(movie.id)}`);
      expect(review).not.toHaveProperty("user_email");
      expect(review).toMatchObject({ movie_id: movie.id, user_id: TEST_USER_ID, user_name: userName, rating, rating_source: "user", comment });
      // `date` es el momento en que el backend aceptó la reseña (01 §3.2).
      expect(review.date, "date de la reseña nueva").not.toBeNull();
      expect(Math.abs(Date.parse(review.date ?? "") - sentAt), "date lejos del momento del POST").toBeLessThan(5 * 60_000);

      // Una sola reseña de usr_2000 en esta película: la nueva reemplaza a la de una corrida anterior.
      const forMovie = await getMovieReviews(movie.id, { pageSize: 100 });
      expect(forMovie.items.filter((item) => item.user_id === TEST_USER_ID)).toEqual([review]);

      // En "Mis reseñas" es la primera: es la más reciente del usuario.
      // `GET /api/users/{id}/reviews` hidrata `movie` (`UserReview`), a diferencia de `PublicReview`.
      const mine = await getUserReviews(TEST_USER_ID, { pageSize: 5 });
      expectShape(mine.items[0], userReviewShape, `GET /api/users/${TEST_USER_ID}/reviews[0]`);
      expect(mine.items[0], `GET /api/users/${TEST_USER_ID}/reviews`).toMatchObject(review);
      expect(mine.items[0]?.movie?.id, "película hidratada en UserReview").toBe(movie.id);

      published = review;
    },
    APPEAR_TIMEOUT_MS + 30_000,
  );

  it(
    "R7: POST con rating 9 → 400 invalid_request con field rating, y no escribe nada",
    async () => {
      const comment = `Reseña inválida del test de sistema ${randomUUID()}`;
      const error = await catchApiError(postReview(movie.id, { user_id: TEST_USER_ID, rating: 9, comment }));
      if (!status.features.vote) {
        // Spec §12.1: el estado se valida antes que los datos.
        expectNotReady(error, NOT_VOTING);
        return;
      }
      expect(error).toMatchObject({ status: 400, code: "invalid_request", field: "rating" });

      await sleep(NO_WRITE_WAIT_MS);
      const page = await getMovieReviews(movie.id, { pageSize: 100 });
      expect(page.items.filter((item) => item.comment === comment), "el POST rechazado escribió una reseña").toEqual([]);
      if (published) {
        // Si se hubiera escrito, habría reemplazado a la de punta a punta (misma película y usuario).
        expect(page.items.find((item) => item.user_id === TEST_USER_ID)).toEqual(published);
      }
    },
    NO_WRITE_WAIT_MS + 30_000,
  );

  it("R7/§12.1: el backend rechaza usuario fuera de la lista, comentario vacío, rating de tipo incorrecto y película inexistente", async () => {
    const valid = { user_id: TEST_USER_ID, rating: 4, comment: `Rechazada por el test de sistema ${randomUUID()}` };
    const attempts = [
      { name: "usuario fuera de la lista", send: () => postReview(movie.id, { ...valid, user_id: "usr_9999" }) },
      { name: "comentario de solo espacios", send: () => postReview(movie.id, { ...valid, comment: "   " }) },
      {
        name: 'rating "4" (string)',
        send: () => apiFetch(reviewsPath(movie.id), { method: "POST", body: JSON.stringify({ ...valid, rating: "4" }) }),
      },
      { name: "película inexistente", send: () => postReview(MISSING_ID, valid) },
    ];
    const errors = [];
    for (const attempt of attempts) {
      const error = await catchApiError(attempt.send());
      errors.push({ name: attempt.name, status: error.status, code: error.code, field: error.field, details: error.details });
      if (!status.features.vote) expectNotReady(error, NOT_VOTING);
    }
    if (!status.features.vote) return;
    expect(errors).toEqual([
      { name: "usuario fuera de la lista", status: 400, code: "invalid_request", field: "user_id", details: { field: "user_id" } },
      { name: "comentario de solo espacios", status: 400, code: "invalid_request", field: "comment", details: { field: "comment" } },
      { name: 'rating "4" (string)', status: 400, code: "invalid_request", field: null, details: null },
      { name: "película inexistente", status: 404, code: "not_found", field: null, details: null },
    ]);
  });
});
