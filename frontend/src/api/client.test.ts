import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";
import { mockBackend, server } from "../test/mockBackend";
import { ApiError, apiFetch, apiFetchWithMeta, apiUrl, isRetryable, parseRetryAfter, setApiBase } from "./client";

async function catchError(promise: Promise<unknown>): Promise<ApiError> {
  try {
    await promise;
  } catch (error) {
    if (error instanceof ApiError) return error;
    throw error;
  }
  throw new Error("se esperaba un error");
}

describe("apiFetch (plan §3.1)", () => {
  afterEach(() => setApiBase(""));

  it("devuelve el JSON de una respuesta 2xx, incluido el 202 del POST", async () => {
    await expect(apiFetch("/api/status")).resolves.toEqual({ state: "indexed", features: { vote: true, recommendations: true, chat: true } });
    const accepted = await apiFetch<{ message_id: string }>("/api/movies/573a139bf29313caabcf3d23/reviews", {
      method: "POST",
      body: JSON.stringify({ user_id: "usr_0042", rating: 4, comment: "Muy buena" }),
    });
    expect(accepted.message_id).toMatch(/^[0-9a-f-]{36}$/);
  });

  it("400 → ApiError con code y field, sin depender de message", async () => {
    const error = await catchError(apiFetch("/api/movies/zzz"));
    expect(error).toMatchObject({ status: 400, code: "invalid_request", field: "movie_id", state: null, retryAfterS: null });
  });

  it("404 con details null → code not_found y field null", async () => {
    const error = await catchError(apiFetch("/api/movies/aaaaaaaaaaaaaaaaaaaaaaaa"));
    expect(error).toMatchObject({ status: 404, code: "not_found", field: null, details: null });
  });

  it("503 not_ready → state de details.state y retryAfterS del encabezado Retry-After", async () => {
    mockBackend.setSystemState("curation_started");
    const error = await catchError(apiFetch("/api/users/usr_0042/recommendations?limit=12"));
    expect(error).toMatchObject({ status: 503, code: "not_ready", state: "curation_started", retryAfterS: 5 });
    expect(isRetryable(error)).toBe(false);
  });

  it("503 dependency_unavailable → retryAfterS 5 y se reintenta", async () => {
    mockBackend.failNext("GET", "/api/movies", { status: 503, code: "dependency_unavailable" });
    const error = await catchError(apiFetch("/api/movies"));
    expect(error).toMatchObject({ status: 503, code: "dependency_unavailable", retryAfterS: 5 });
    expect(isRetryable(error)).toBe(true);
  });

  it("red caída → dependency_unavailable con status 0", async () => {
    mockBackend.failNext("GET", "/api/genres", "network");
    const error = await catchError(apiFetch("/api/genres"));
    expect(error).toMatchObject({ status: 0, code: "dependency_unavailable" });
    expect(isRetryable(error)).toBe(true);
  });

  it("cuerpo que no es JSON (HTML de un proxy) → dependency_unavailable", async () => {
    mockBackend.failNext("GET", "/api/genres", "non-json");
    const error = await catchError(apiFetch("/api/genres"));
    expect(error).toMatchObject({ status: 502, code: "dependency_unavailable" });
  });

  it("un 2xx que no es JSON también es dependency_unavailable", async () => {
    server.use(http.get("*/api/genres", () => HttpResponse.text("<!doctype html>", { headers: { "Content-Type": "text/html" } })));
    const error = await catchError(apiFetch("/api/genres"));
    expect(error.code).toBe("dependency_unavailable");
  });

  it("un error JSON sin el formato de 03 §4.1 toma el code del status", async () => {
    server.use(http.get("*/api/genres", () => HttpResponse.json({ oops: true }, { status: 500 })));
    const error = await catchError(apiFetch("/api/genres"));
    expect(error).toMatchObject({ status: 500, code: "internal_error", field: null });
  });

  it("405 del backend → invalid_request (spec §12.1)", async () => {
    server.use(
      http.post("*/api/genres", () =>
        HttpResponse.json({ error: { code: "invalid_request", message: "method not allowed", details: null } }, { status: 405 }),
      ),
    );
    const error = await catchError(apiFetch("/api/genres", { method: "POST", body: "{}" }));
    expect(error).toMatchObject({ status: 405, code: "invalid_request" });
  });

  it("manda Accept y, con cuerpo, Content-Type JSON", async () => {
    await apiFetch("/api/movies/573a139bf29313caabcf3d23/reviews", {
      method: "POST",
      body: JSON.stringify({ user_id: "usr_0042", rating: 5, comment: "x" }),
    });
    expect(mockBackend.requests("POST")[0]?.body).toEqual({ user_id: "usr_0042", rating: 5, comment: "x" });
  });

  it("una cancelación se relanza tal cual, sin convertirla en ApiError", async () => {
    const release = mockBackend.pause("GET", "/api/genres");
    const controller = new AbortController();
    const pending = apiFetch("/api/genres", { signal: controller.signal });
    controller.abort();
    release();
    await expect(pending).rejects.not.toBeInstanceOf(ApiError);
  });

  it("un error de configuración (origen de la API inválido) no se confunde con una red caída", async () => {
    setApiBase("sin-esquema");
    const pending = apiFetch("/api/status");
    await expect(pending).rejects.toThrow();
    await expect(pending).rejects.not.toBeInstanceOf(ApiError);
    expect(mockBackend.requests("GET", "/api/status")).toEqual([]);
  });

  it("apiUrl usa el mismo origen, o el de setApiBase() (nivel 4)", () => {
    expect(apiUrl("/api/status").href).toBe(`${window.location.origin}/api/status`);
    setApiBase("http://localhost:8080/");
    expect(apiUrl("/api/movies?q=x").href).toBe("http://localhost:8080/api/movies?q=x");
  });
});

describe("idioma del pedido (cambio 01, spec §4.1, F25)", () => {
  afterEach(() => setApiBase(""));

  it("B1: con lang 'es' el pedido lleva la cookie lang=es y la query queda sin lang", async () => {
    await apiFetch("/api/movies?q=matrix&page=1", { lang: "es" });
    const [request] = mockBackend.requests("GET", "/api/movies");
    expect(request!.url.search).toBe("?q=matrix&page=1");
    expect(request!.langs).toEqual(["es"]);
  });

  it("B1: sin lang, o en inglés, el pedido no lleva lang (nunca lang=en)", async () => {
    await apiFetch("/api/movies?q=matrix");
    await apiFetch("/api/movies?q=matrix", { lang: "en" });
    await apiFetch("/api/status", { lang: "en" });
    const seen = mockBackend.requestsSeen();
    expect(seen).toHaveLength(3);
    expect(seen.map((request) => request.langs)).toEqual([[], [], []]);
    expect(seen.map((request) => request.url.search)).toEqual(["?q=matrix", "?q=matrix", ""]);
  });

  it("B1: apiFetch no toca document.cookie (la escribe solo el selector), en ningún idioma", async () => {
    document.cookie = "lang=es; Path=/";
    await apiFetch("/api/status", { lang: "en" });
    expect(document.cookie).toBe("lang=es");
    document.cookie = "lang=; Path=/; Max-Age=0";
    await apiFetch("/api/status", { lang: "es" });
    expect(document.cookie).toBe("");
    expect(mockBackend.requestsSeen().map((request) => request.langs)).toEqual([[], ["es"]]);
  });

  it("B7: el cliente no agrega lang a la query: el idioma va solo en la cookie, una vez", async () => {
    await apiFetch("/api/movies?q=matrix", { lang: "es" });
    const [request] = mockBackend.requestsSeen();
    expect(request!.queryLangs).toEqual([]);
    expect(request!.langs).toEqual(["es"]);
  });

  it("B2: el POST lleva la cookie lang=es, la URL sin lang y el mismo cuerpo", async () => {
    const body = { user_id: "usr_0042", rating: 4, comment: "Muy buena" };
    await apiFetch("/api/movies/573a139bf29313caabcf3d23/reviews", { method: "POST", body: JSON.stringify(body), lang: "es" });
    const [request] = mockBackend.requests("POST");
    expect(request!.url.search).toBe("");
    expect(request!.langs).toEqual(["es"]);
    expect(request!.body).toEqual(body);
  });

  it("`lang` no se manda a fetch como parte del RequestInit", async () => {
    await expect(apiFetch("/api/status", { lang: "es", signal: new AbortController().signal })).resolves.toBeTruthy();
  });
});

describe("Content-Language (spec §4.3, F27)", () => {
  it("apiFetchWithMeta devuelve el encabezado, o null si no vino", async () => {
    await expect(apiFetchWithMeta("/api/movies/573a139bf29313caabcf3d23")).resolves.toMatchObject({ contentLanguage: null });
    mockBackend.setContentLanguage("es");
    await expect(apiFetchWithMeta("/api/movies/573a139bf29313caabcf3d23")).resolves.toMatchObject({ contentLanguage: "es" });
  });

  it("apiFetch sigue devolviendo solo el cuerpo", async () => {
    mockBackend.setContentLanguage("es");
    const movie = await apiFetch<{ id: string }>("/api/movies/573a139bf29313caabcf3d23");
    expect(movie.id).toBe("573a139bf29313caabcf3d23");
    expect(movie).not.toHaveProperty("contentLanguage");
  });
});

describe("parseRetryAfter", () => {
  it("lee segundos enteros y descarta lo demás", () => {
    expect(parseRetryAfter("5")).toBe(5);
    expect(parseRetryAfter(" 12 ")).toBe(12);
    expect(parseRetryAfter(null)).toBeNull();
    expect(parseRetryAfter("Wed, 21 Oct 2015 07:28:00 GMT")).toBeNull();
    expect(parseRetryAfter("-1")).toBeNull();
  });
});
