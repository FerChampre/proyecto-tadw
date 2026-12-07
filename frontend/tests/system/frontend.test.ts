import { beforeAll, describe, expect, it } from "vitest";
import { BASE_URL, frontendUrl } from "./support/env";
import { findFixedMovie } from "./support/fixtures";

/**
 * Nivel 4 (spec §14): lo que sirve el contenedor `frontend` real del compose en `BASE_URL`.
 * N1, `/health` y el fallback de SPA (N6). El resto de nginx (N2–N7, N9) lo cubre el nivel 3.
 */

const PROVISIONAL_MARK = "Frontend provisorio";

async function get(path: string): Promise<{ response: Response; body: string }> {
  const response = await fetch(frontendUrl(path), { headers: { Accept: "text/html,application/json;q=0.9,*/*;q=0.8" } });
  return { response, body: await response.text() };
}

let index: { response: Response; body: string };

beforeAll(async () => {
  index = await get("/");
});

describe("N1 y N6: la aplicación en http://localhost:8080", () => {
  it("N1: GET / → 200 con el index.html de la aplicación (<div id=\"root\">) y su JavaScript", async () => {
    expect(index.response.status).toBe(200);
    expect(index.response.headers.get("Content-Type")).toMatch(/^text\/html/);

    const cause = index.body.includes(PROVISIONAL_MARK)
      ? `${BASE_URL}/ sirve todavía la página del frontend PROVISORIO ("${PROVISIONAL_MARK}…"): ` +
        "el contenedor frontend del compose no se reconstruyó con la aplicación. " +
        "Reconstruirlo (docker compose up -d --build frontend) y volver a correr."
      : `${BASE_URL}/ no es el index.html de la aplicación (frontend/index.html): falta <div id="root">.`;
    expect(/<div id="root">\s*<\/div>/.test(index.body), cause).toBe(true);

    // La aplicación abre: el index.html referencia el bundle de vite build, y nginx lo sirve.
    const script = /<script[^>]*\ssrc="(\/assets\/[^"]+\.js)"/.exec(index.body)?.[1];
    expect(script, "el index.html no referencia un /assets/*.js (¿no es el que genera vite build?)").toBeDefined();
    const bundle = await fetch(frontendUrl(script ?? "/"));
    expect(bundle.status, `GET ${script}`).toBe(200);
    expect(bundle.headers.get("Content-Type"), `GET ${script}`).toMatch(/javascript/);
  });

  it("N1: GET /health → 200 {\"status\": \"ok\"} en JSON (03 §4)", async () => {
    const { response, body } = await get("/health");
    expect(response.status).toBe(200);
    expect(response.headers.get("Content-Type")).toMatch(/^application\/json/);
    expect(JSON.parse(body)).toEqual({ status: "ok" });
  });

  it("N6: GET /movies/{id real} → 200 con el mismo index.html (fallback de SPA)", async () => {
    const movie = await findFixedMovie();
    const { response, body } = await get(`/movies/${movie.id}`);
    expect(response.status).toBe(200);
    expect(response.headers.get("Content-Type")).toMatch(/^text\/html/);
    expect(body, "el fallback no devuelve el mismo index.html que /").toBe(index.body);
  });

  it("N6: GET /audit y GET /users/usr_2000 → 200 con el mismo index.html", async () => {
    for (const path of ["/audit", "/users/usr_2000"]) {
      const { response, body } = await get(path);
      expect(response.status, path).toBe(200);
      expect(response.headers.get("Content-Type"), path).toMatch(/^text\/html/);
      expect(body, `${path}: el fallback no devuelve el mismo index.html que /`).toBe(index.body);
    }
  });
});
