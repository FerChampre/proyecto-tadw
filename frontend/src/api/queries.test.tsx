import { screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { errorMessage } from "../i18n/vocabulary";
import { IDS } from "../test/fixtures";
import { mockBackend } from "../test/mockBackend";
import { renderWithProviders } from "../test/render";
import { useAuditSummary, useMovieReviews, useMovies, useRecommendations, useSimilar, useSubmitReview } from "./queries";
import { queryKeys } from "./queryKeys";

function RecommendationsProbe({ userId }: { userId: string | null }) {
  const query = useRecommendations(userId);
  if (query.data) return <p>{`${query.data.strategy}: ${query.data.items.length}`}</p>;
  if (query.isError) return <p>{`error ${query.error.code}`}</p>;
  if (query.failureReason) return <p>{`reintentando ${query.failureReason.code}`}</p>;
  return <p>{query.fetchStatus === "idle" ? "en espera" : "cargando"}</p>;
}

describe("useRecommendations / useSimilar (spec §10, plan §3.2)", () => {
  it("M3: con features.recommendations en false no se piden", async () => {
    mockBackend.setSystemState("curation_finished");
    renderWithProviders(<RecommendationsProbe userId="usr_0042" />);
    await waitFor(() => expect(mockBackend.requests("GET", "/api/status").length).toBeGreaterThan(1));
    expect(screen.getByText("en espera")).toBeInTheDocument();
    expect(mockBackend.requests("GET", "/api/users/:userId/recommendations")).toHaveLength(0);
  });

  it("M5: 503 dependency_unavailable varias veces y después 200, sin intervención, esperando Retry-After", async () => {
    mockBackend.failNext("GET", "/api/users/:userId/recommendations", { status: 503, code: "dependency_unavailable" }, 3);
    renderWithProviders(<RecommendationsProbe userId="usr_0042" />);
    expect(await screen.findByText("reintentando dependency_unavailable")).toBeInTheDocument();
    expect(await screen.findByText("personalized: 12")).toBeInTheDocument();
    const calls = mockBackend.requests("GET", "/api/users/:userId/recommendations");
    expect(calls).toHaveLength(4);
    expect(calls[0]!.search.get("limit")).toBe("12");
  });

  it("los reintentos no tienen límite (más que los dos de las lecturas)", async () => {
    mockBackend.failNext("GET", "/api/users/:userId/recommendations", { status: 503, code: "dependency_unavailable", retryAfter: 1 }, 6);
    renderWithProviders(<RecommendationsProbe userId="usr_0042" />);
    expect(await screen.findByText("personalized: 12", {}, { timeout: 2000 })).toBeInTheDocument();
  });

  it("503 not_ready vuelve a consultar el estado y se reintenta igual (backend reiniciándose)", async () => {
    renderWithProviders(<RecommendationsProbe userId="usr_0042" />);
    expect(await screen.findByText("personalized: 12")).toBeInTheDocument();
    const statusBefore = mockBackend.requests("GET", "/api/status").length;
    mockBackend.failNext("GET", "/api/movies/:movieId/similar", { status: 503, code: "not_ready", details: { state: "initializing" } }, 1);
    function SimilarProbe() {
      const query = useSimilar(IDS.matrix);
      return <p>{query.data ? `similares: ${query.data.items.length}` : "sin similares"}</p>;
    }
    renderWithProviders(<SimilarProbe />);
    expect(await screen.findByText(/similares: \d+/)).toBeInTheDocument();
    expect(mockBackend.requests("GET", "/api/status").length).toBeGreaterThan(statusBefore);
    expect(mockBackend.requests("GET", "/api/movies/:movieId/similar")).toHaveLength(2);
  });

  it("M6: un 404 de similares no se reintenta", async () => {
    mockBackend.setSimilar(IDS.matrix, null);
    function SimilarProbe() {
      const query = useSimilar(IDS.matrix);
      return <p>{query.isError ? `error ${query.error.code}` : "cargando"}</p>;
    }
    renderWithProviders(<SimilarProbe />);
    expect(await screen.findByText("error not_found")).toBeInTheDocument();
    expect(mockBackend.requests("GET", "/api/movies/:movieId/similar")).toHaveLength(1);
  });

  it("sin usuario no se piden", async () => {
    renderWithProviders(<RecommendationsProbe userId={null} />);
    await waitFor(() => expect(mockBackend.requests("GET", "/api/status").length).toBeGreaterThan(0));
    expect(screen.getByText("en espera")).toBeInTheDocument();
  });
});

describe("lecturas (spec §12)", () => {
  it("se reintentan dos veces ante 503 antes de mostrar el error", async () => {
    mockBackend.failNext("GET", "/api/movies", { status: 503 }, Infinity);
    function Probe() {
      const query = useMovies({ page: 1 });
      return <p>{query.isError ? errorMessage(query.error, "es") : "cargando"}</p>;
    }
    renderWithProviders(<Probe />);
    expect(await screen.findByText("El servicio no responde en este momento. Probá de nuevo en unos segundos.")).toBeInTheDocument();
    expect(mockBackend.requests("GET", "/api/movies")).toHaveLength(3);
  });

  it("un 400 o 404 no se reintenta", async () => {
    function Probe() {
      const query = useMovieReviews("zzz", 1);
      return <p>{query.isError ? `error ${query.error.code}` : "cargando"}</p>;
    }
    renderWithProviders(<Probe />);
    expect(await screen.findByText("error invalid_request")).toBeInTheDocument();
    expect(mockBackend.requests("GET", "/api/movies/:movieId/reviews")).toHaveLength(1);
  });

  it("listados paginados: mientras carga la página nueva se conserva la anterior (keepPreviousData)", async () => {
    function Probe({ page }: { page: number }) {
      const query = useMovieReviews(IDS.matrix, page);
      return <p>{query.data ? `página ${query.data.page}${query.isPlaceholderData ? " (anterior)" : ""}` : "cargando"}</p>;
    }
    const { rerender } = renderWithProviders(<Probe page={1} />);
    expect(await screen.findByText("página 1")).toBeInTheDocument();
    const release = mockBackend.pause("GET", "/api/movies/:movieId/reviews");
    rerender(<Probe page={2} />);
    expect(await screen.findByText("página 1 (anterior)")).toBeInTheDocument();
    release();
    expect(await screen.findByText("página 2")).toBeInTheDocument();
  });
});

describe("useSubmitReview (spec §9, F7)", () => {
  it("al 202 deja desactualizados los listados de la película y del usuario sin volver a pedirlos", async () => {
    function Probe() {
      const reviews = useMovieReviews(IDS.matrix, 1);
      const mutation = useSubmitReview(IDS.matrix);
      return (
        <>
          <button onClick={() => mutation.mutate({ user_id: "usr_0042", rating: 4, comment: "Muy buena" })}>Publicar</button>
          <p>{mutation.isSuccess ? "enviada" : reviews.data ? `total ${reviews.data.total}` : "cargando"}</p>
        </>
      );
    }
    const { queryClient, user } = renderWithProviders(<Probe />);
    expect(await screen.findByText("total 25")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Publicar" }));
    expect(await screen.findByText("enviada")).toBeInTheDocument();
    expect(mockBackend.submittedReviews()).toEqual([expect.objectContaining({ user_id: "usr_0042", rating: 4, comment: "Muy buena" })]);
    expect(mockBackend.requests("GET", "/api/movies/:movieId/reviews")).toHaveLength(1);
    expect(queryClient.getQueryState(queryKeys.movieReviews(IDS.matrix, 1, 10, "es"))?.isInvalidated).toBe(true);
  });

  it("E7: un 503 not_ready vuelve a consultar el estado enseguida y no se reintenta", async () => {
    function Probe() {
      const mutation = useSubmitReview(IDS.matrix);
      return (
        <>
          <button onClick={() => mutation.mutate({ user_id: "usr_0042", rating: 4, comment: "x" })}>Publicar</button>
          <p>{mutation.isError ? `error ${mutation.error.code}` : "listo"}</p>
        </>
      );
    }
    const { user } = renderWithProviders(<Probe />, { config: { statusSlowMs: 60_000 } });
    await waitFor(() => expect(mockBackend.requests("GET", "/api/status")).toHaveLength(1));
    mockBackend.failNext("POST", "/api/movies/:movieId/reviews", { status: 503, code: "not_ready", details: { state: "initializing" } });
    await user.click(screen.getByRole("button", { name: "Publicar" }));
    expect(await screen.findByText("error not_ready")).toBeInTheDocument();
    await waitFor(() => expect(mockBackend.requests("GET", "/api/status")).toHaveLength(2));
    expect(mockBackend.requests("POST")).toHaveLength(1);
  });
});

describe("useAuditSummary (spec §11, F12)", () => {
  it("A7: se actualiza sola mientras el estado no es indexed, y deja de hacerlo en indexed", async () => {
    mockBackend.setSystemState("curation_started");
    function Probe() {
      const query = useAuditSummary();
      return <p>{query.data ? `total ${query.data.total_records}` : "cargando"}</p>;
    }
    renderWithProviders(<Probe />);
    expect(await screen.findByText(/total \d+/)).toBeInTheDocument();
    await waitFor(() => expect(mockBackend.requests("GET", "/api/audit/summary").length).toBeGreaterThanOrEqual(3));
    mockBackend.setSystemState("indexed");
    await waitFor(() => expect(mockBackend.requests("GET", "/api/status").at(-1)).toBeDefined());
    await waitFor(async () => {
      const count = mockBackend.requests("GET", "/api/audit/summary").length;
      await new Promise((resolve) => setTimeout(resolve, 150));
      expect(mockBackend.requests("GET", "/api/audit/summary").length).toBe(count);
    });
  });
});
