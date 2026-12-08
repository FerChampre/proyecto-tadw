import { describe, expect, it } from "vitest";
import { IDS, makeReview } from "./fixtures";
import { mockBackend } from "./mockBackend";

/** El backend simulado cumple 05 §1 y el comportamiento real de la spec §12.1. */

async function call(path: string, init?: RequestInit) {
  const response = await fetch(new URL(path, window.location.origin), init);
  const text = await response.text();
  return { status: response.status, retryAfter: response.headers.get("Retry-After"), body: text ? JSON.parse(text) : null };
}

const post = (movieId: string, body: unknown) =>
  call(`/api/movies/${movieId}/reviews`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

describe("mockBackend", () => {
  it("status: features sale del estado", async () => {
    mockBackend.setSystemState("curation_finished");
    expect((await call("/api/status")).body).toEqual({ state: "curation_finished", features: { vote: true, recommendations: false, chat: false } });
  });

  it("§12.1: en POST, recomendaciones y similares el estado se valida antes que los datos", async () => {
    mockBackend.setSystemState("curation_started");
    const review = await post("zzz", { rating: "4" });
    expect(review).toMatchObject({ status: 503, retryAfter: "5", body: { error: { code: "not_ready", details: { state: "curation_started" } } } });
    expect((await call("/api/users/bad/recommendations?limit=999")).body.error.code).toBe("not_ready");
    mockBackend.setSystemState("curation_finished");
    expect((await call("/api/movies/zzz/similar")).body.error).toMatchObject({ code: "not_ready", details: { state: "curation_finished" } });
  });

  it("§12.1: todo 503 trae Retry-After: 5", async () => {
    mockBackend.failNext("GET", "/api/audit/summary", { status: 503 });
    const response = await call("/api/audit/summary");
    expect(response).toMatchObject({ status: 503, retryAfter: "5", body: { error: { code: "dependency_unavailable", details: null } } });
  });

  it("POST: valida como el backend (tipos → details null; user_id, rating, comment; 404) y acepta con 202", async () => {
    expect((await post(IDS.matrix, { user_id: "usr_0042", rating: "4", comment: "x" })).body.error).toMatchObject({ code: "invalid_request", details: null });
    expect((await post(IDS.matrix, { user_id: "usr_9999", rating: 4, comment: "x" })).body.error.details).toEqual({ field: "user_id" });
    expect((await post(IDS.matrix, { user_id: "usr_0042", rating: 6, comment: "x" })).body.error.details).toEqual({ field: "rating" });
    expect((await post(IDS.matrix, { user_id: "usr_0042", rating: 4, comment: "   " })).body.error.details).toEqual({ field: "comment" });
    expect((await post(IDS.matrix, { user_id: "usr_0042", rating: 4, comment: "a".repeat(2001) })).body.error.details).toEqual({ field: "comment" });
    expect((await post(IDS.matrix, { user_id: "usr_0042", rating: 4, comment: "😀".repeat(2000) })).status).toBe(202);
    expect((await post("aaaaaaaaaaaaaaaaaaaaaaaa", { user_id: "usr_0042", rating: 4, comment: "x" })).status).toBe(404);
    expect(mockBackend.submittedReviews()).toHaveLength(1);
  });

  it("F7: la reseña aceptada aparece en los listados recién después de flushReviews()", async () => {
    const before = (await call(`/api/movies/${IDS.matrix}/reviews?page_size=10`)).body.total;
    expect((await post(IDS.matrix, { user_id: "usr_2000", rating: 5, comment: "  Excelente  " })).status).toBe(202);
    expect(mockBackend.submittedReviews()[0]).toMatchObject({ user_id: "usr_2000", rating: 5, comment: "Excelente", movie_id: IDS.matrix });
    expect((await call(`/api/movies/${IDS.matrix}/reviews`)).body.total).toBe(before);
    mockBackend.flushReviews();
    const after = (await call(`/api/movies/${IDS.matrix}/reviews?page_size=10`)).body;
    expect(after.total).toBe(before + 1);
    expect(after.items[0]).toMatchObject({ user_id: "usr_2000", rating_source: "user", comment: "Excelente" });
  });

  it("paginación de 03 §4 y validación de page/page_size", async () => {
    const page = (await call(`/api/movies/${IDS.matrix}/reviews?page=3&page_size=10`)).body;
    expect(page).toMatchObject({ page: 3, page_size: 10, total: 25 });
    expect(page.items).toHaveLength(5);
    expect((await call("/api/movies?page=abc")).body.error.details).toEqual({ field: "page" });
    expect((await call("/api/movies?page_size=101")).body.error.details).toEqual({ field: "page_size" });
    expect((await call("/api/movies?q=a&q=b")).body.error.details).toEqual({ field: "q" });
    expect((await call("/api/movies?genre=Inventado")).body.error.details).toEqual({ field: "genre" });
  });

  it("reseñas ordenadas por fecha descendente, las null al final", async () => {
    mockBackend.addReviews(makeReview({ date: null, user_id: "usr_0005" }), makeReview({ date: "2030-01-01T00:00:00Z", user_id: "usr_0006" }));
    const items = (await call(`/api/movies/${IDS.matrix}/reviews?page_size=100`)).body.items as Array<{ date: string | null }>;
    expect(items[0]!.date).toBe("2030-01-01T00:00:00Z");
    expect(items.at(-1)!.date).toBeNull();
  });

  it("usuarios: formato inválido 400, desconocido 404", async () => {
    expect((await call("/api/users/abc/reviews")).body.error).toMatchObject({ code: "invalid_request", details: { field: "user_id" } });
    expect((await call("/api/users/usr_9999/reviews")).status).toBe(404);
    expect((await call("/api/users/usr_9999/recommendations")).status).toBe(404);
  });

  it("recomendaciones: strategy fijada, ítems con score y menos que limit si faltan películas", async () => {
    mockBackend.setRecommendations("usr_0042", { strategy: "popular_fallback", movieIds: [IDS.matrix, "bbbbbbbbbbbbbbbbbbbbbbbb", IDS.godfather] });
    const body = (await call("/api/users/usr_0042/recommendations?limit=12")).body;
    expect(body.strategy).toBe("popular_fallback");
    expect(body.items.map((item: { id: string }) => item.id)).toEqual([IDS.matrix, IDS.godfather]);
    expect(typeof body.items[0].score).toBe("number");
  });

  it("similares: 404 si la película no está en el modelo", async () => {
    mockBackend.setSimilar(IDS.matrix, null);
    expect((await call(`/api/movies/${IDS.matrix}/similar?limit=12`)).status).toBe(404);
  });

  it("auditoría: el resumen cuadra con los registros y los filtros se validan como en el auditor", async () => {
    const summary = (await call("/api/audit/summary")).body;
    const sum = summary.by_category.reduce((total: number, row: { count: number }) => total + row.count, 0);
    expect(sum).toBe(summary.total_records);
    const llmTotal = (await call("/api/audit/records?source=llm&page_size=1")).body.total;
    const imputed = summary.by_category.filter((row: { action: string }) => row.action === "imputed");
    expect(llmTotal).toBe(imputed.reduce((total: number, row: { count: number }) => total + row.count, 0));
    expect((await call("/api/audit/records?category=bogus")).body.error.details).toEqual({ field: "category" });
    expect((await call("/api/audit/records?document_id=ABC")).body.error.details).toEqual({ field: "document_id" });
    const records = (await call("/api/audit/records?page_size=100")).body.items as Array<{ occurred_at: string }>;
    expect(records.map((record) => record.occurred_at)).toEqual([...records.map((record) => record.occurred_at)].sort().reverse());
  });

  it("failNext falla la cantidad de veces pedida y después responde normal", async () => {
    mockBackend.failNext("GET", "/api/genres", { status: 500 }, 2);
    expect((await call("/api/genres")).status).toBe(500);
    expect((await call("/api/genres")).status).toBe(500);
    expect((await call("/api/genres")).status).toBe(200);
  });

  it("setBackendDown: todo /api responde 503 dependency_unavailable (como nginx, F8)", async () => {
    mockBackend.setBackendDown(true);
    expect(await call("/api/status")).toMatchObject({ status: 503, retryAfter: "5", body: { error: { code: "dependency_unavailable" } } });
  });

  it("registra los pedidos con su query", async () => {
    await call("/api/movies?q=matrix&page=2");
    const [request] = mockBackend.requests("GET", "/api/movies");
    expect(request?.search.get("q")).toBe("matrix");
    expect(mockBackend.requests("GET", "/api/movies/:movieId")).toHaveLength(0);
  });

  it("un pedido fuera del contrato queda registrado como no manejado", async () => {
    await fetch(new URL("/api/nope", window.location.origin)).catch(() => undefined);
    expect(mockBackend.takeUnhandled()).toEqual([`GET ${window.location.origin}/api/nope`]);
  });
});
