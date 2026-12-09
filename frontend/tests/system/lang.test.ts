import { beforeAll, describe, expect, it } from "vitest";
import { apiFetch } from "../../src/api/client";
import { getAuditRecords, getStatus } from "../../src/api/endpoints";
import type { StatusResponse } from "../../src/api/types";
import { TEST_USER_ID } from "./support/env";
import { findFixedMovie, MISSING_ID } from "./support/fixtures";
import { catchApiError, retryWhileUnavailable } from "./support/http";
import { CONTRACT_GENRES, itemsOf } from "./support/schemas";
import { expectShape, nonEmptyString, object } from "./support/shape";

/**
 * Nivel 4, B8 (cambio 01, spec §4.1, F25): cada ruta de la API pública con la cookie `lang=es` responde
 * lo mismo que sin `lang` en cuanto a status y forma (el texto libre puede venir traducido).
 * Se piden con `apiFetch`, el mismo cliente de la aplicación, que es quien manda la cookie (en Node, en el encabezado `Cookie`).
 */

/** Las claves de cada objeto, recursivamente; las listas por su primer elemento y los valores sueltos como `"·"`. */
function signature(value: unknown): unknown {
  if (Array.isArray(value)) return value.length === 0 ? [] : [signature(value[0])];
  if (value !== null && typeof value === "object") {
    return Object.fromEntries(
      Object.entries(value)
        .sort(([a], [b]) => a.localeCompare(b))
        .map(([key, item]) => [key, signature(item)]),
    );
  }
  return "·";
}

let status: StatusResponse;
let movieId: string;

beforeAll(async () => {
  status = await getStatus();
  movieId = (await findFixedMovie()).id;
});

/** Pide `path` sin la cookie y con `lang=es` y compara la forma. */
async function expectSameShape(path: string, retry = false) {
  const call = (lang?: "es") => {
    const request = () => apiFetch<unknown>(path, { lang });
    return retry ? retryWhileUnavailable(request) : request();
  };
  const plain = await call();
  const spanish = await call("es");
  expect(signature(spanish), `GET ${path}: la forma con la cookie lang=es difiere de la de sin cookie`).toEqual(signature(plain));
  return { plain, spanish };
}

describe("B8: la cookie lang=es en cada ruta de la API pública (05 §1) responde 200 con la misma forma", () => {
  it("GET /api/status", async () => {
    const { spanish } = await expectSameShape("/api/status");
    expect(spanish).toMatchObject({ state: status.state });
  });

  it("GET /api/users", async () => {
    const { spanish } = await expectSameShape("/api/users");
    expect((spanish as { items: unknown[] }).items).toHaveLength(2000);
  });

  it("GET /api/genres: strings o pares {value,label}, cualquiera de las dos formas", async () => {
    const body = await apiFetch<{ items: (string | { value: string; label: string })[] }>("/api/genres", { lang: "es" });
    expectShape(body, itemsOf((value, path, errors) => (typeof value === "string" ? nonEmptyString(value, path, errors) : object({ value: nonEmptyString, label: nonEmptyString })(value, path, errors))), "GET /api/genres (cookie lang=es)");
    const values = body.items.map((item) => (typeof item === "string" ? item : item.value));
    // El valor (lo que va en `?genre=`) no se traduce: sigue siendo el del catálogo cerrado.
    expect([...values].sort()).toEqual([...CONTRACT_GENRES].sort());
  });

  it("GET /api/movies, con q, genre y paginación", async () => {
    await expectSameShape("/api/movies");
    await expectSameShape("/api/movies?q=matrix&genre=Action&page=1&page_size=5");
  });

  it("GET /api/movies/{id}", async () => {
    const { spanish } = await expectSameShape(`/api/movies/${movieId}`);
    expect(spanish).toMatchObject({ id: movieId });
  });

  it("GET /api/movies/{id}/reviews y GET /api/users/{id}/reviews", async () => {
    await expectSameShape(`/api/users/${TEST_USER_ID}/reviews?page_size=10`);
    const latest = (await apiFetch<{ items: { movie_id: string }[] }>(`/api/users/${TEST_USER_ID}/reviews?page_size=1`)).items[0];
    await expectSameShape(`/api/movies/${latest?.movie_id ?? movieId}/reviews?page_size=10`);
  });

  it("GET /api/users/{id}/recommendations y GET /api/movies/{id}/similar (200, o el 503 not_ready de antes de indexed, igual con y sin lang)", async () => {
    if (status.features.recommendations) {
      await expectSameShape(`/api/users/${TEST_USER_ID}/recommendations?limit=12`, true);
      await expectSameShape(`/api/movies/${movieId}/similar?limit=12`, true);
      return;
    }
    for (const path of [`/api/users/${TEST_USER_ID}/recommendations?limit=12`, `/api/movies/${movieId}/similar?limit=12`]) {
      const plain = await catchApiError(apiFetch(path));
      const spanish = await catchApiError(apiFetch(path, { lang: "es" }));
      expect({ status: spanish.status, code: spanish.code }).toEqual({ status: plain.status, code: plain.code });
    }
  });

  it("GET /api/audit/summary y GET /api/audit/records", async () => {
    await expectSameShape("/api/audit/summary");
    await expectSameShape("/api/audit/records?page_size=5");
    const page = await getAuditRecords({ pageSize: 1 });
    expect(page.total).toBeGreaterThanOrEqual(0);
  });

  it("los errores con lang=es mantienen el status, el code y el field", async () => {
    const cases: [string, { status: number; code: string; field?: string }][] = [
      [`/api/movies/${MISSING_ID}`, { status: 404, code: "not_found" }],
      ["/api/movies?genre=Inventado", { status: 400, code: "invalid_request", field: "genre" }],
      ["/api/users/usr_99/reviews", { status: 400, code: "invalid_request", field: "user_id" }],
    ];
    for (const [path, expected] of cases) {
      const plain = await catchApiError(apiFetch(path));
      const spanish = await catchApiError(apiFetch(path, { lang: "es" }));
      expect(plain).toMatchObject(expected);
      expect(spanish).toMatchObject(expected);
    }
  });
});
