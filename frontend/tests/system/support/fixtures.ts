import { expect } from "vitest";
import type { ApiError } from "../../../src/api/client";
import { getMovies } from "../../../src/api/endpoints";
import { SYSTEM_STATES, type MovieSummary, type StatusResponse } from "../../../src/api/types";
import { TEST_MOVIE_QUERY } from "./env";

/** ID con formato válido que no existe (`ObjectId` del año 2106). */
export const MISSING_ID = "ffffffffffffffffffffffff";

/**
 * Película fija de los tests: el primer resultado de `GET /api/movies?q=matrix`. El orden del
 * backend es estable, así que cada corrida usa la misma (hoy, "Armitage: Dual Matrix").
 */
export async function findFixedMovie(): Promise<MovieSummary> {
  const page = await getMovies({ q: TEST_MOVIE_QUERY });
  const movie = page.items[0];
  if (!movie) throw new Error(`GET /api/movies?q=${TEST_MOVIE_QUERY} no devolvió películas: no hay película fija para los tests`);
  return movie;
}

/** Curación terminada: rigen los invariantes "después de la curación" de 01 §3. */
export function isCurated(status: StatusResponse): boolean {
  return status.state === "curation_finished" || status.state === "indexed";
}

/**
 * Índice del primer elemento fuera de orden en una lista de fechas que tiene que ir de la más
 * reciente a la más vieja, con las `null` al final (05 §1); `-1` si está en orden.
 */
export function firstOutOfOrder(dates: readonly (string | null)[]): number {
  for (let i = 1; i < dates.length; i++) {
    const previous = dates[i - 1];
    const current = dates[i];
    if (previous === null && current !== null) return i;
    if (previous !== null && current !== null && Date.parse(current) > Date.parse(previous)) return i;
  }
  return -1;
}

/**
 * `503 not_ready` de una función que el estado todavía no habilita (02 §7): trae
 * `details.state` y `Retry-After` (spec §12.1).
 */
export function expectNotReady(error: ApiError, disabledIn: readonly string[]): void {
  expect(error, "se esperaba 503 not_ready porque features dice que la función no está habilitada").toMatchObject({
    status: 503,
    code: "not_ready",
  });
  expect(SYSTEM_STATES, "details.state del 503 not_ready").toContain(error.state);
  expect(disabledIn, "details.state tiene que ser un estado que no habilita la función").toContain(error.state);
  expect(error.retryAfterS, "§12.1: todo 503 trae Retry-After").toBeGreaterThan(0);
}
