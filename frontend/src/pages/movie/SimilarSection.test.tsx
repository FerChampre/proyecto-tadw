import { screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { findMovie, IDS, MOVIES } from "../../test/fixtures";
import { mockBackend } from "../../test/mockBackend";
import { renderWithProviders } from "../../test/render";

/** "Más como esta" en la ficha (spec §10), por el árbol de rutas real. */

const SIMILAR_PATH = "/api/movies/:movieId/similar";
const similarRequests = () => mockBackend.requests("GET", SIMILAR_PATH);
const findSection = () => screen.findByRole("region", { name: "Más como esta" });
const findRow = async () => within(await findSection()).findByRole("list", { name: "Más como esta" });

describe("Más como esta (spec §10)", () => {
  it("en indexed se piden con limit=12 y se muestran en una fila con la tarjeta del catálogo", async () => {
    renderWithProviders(`/movies/${IDS.matrix}`);
    const row = await findRow();
    const items = within(row).getAllByRole("listitem");
    expect(items.length).toBeGreaterThan(0);
    expect(items.length).toBeLessThanOrEqual(12);
    expect(within(row).queryByRole("link", { name: "The Matrix" })).not.toBeInTheDocument();
    expect(within(row).getByRole("link", { name: "The Matrix Reloaded" })).toHaveAttribute("href", `/movies/${findMovie("573a13a2f29313caabd0b8f3").id}`);
    const requests = similarRequests();
    expect(requests).toHaveLength(1);
    expect(requests[0]!.path).toBe(`/api/movies/${IDS.matrix}/similar`);
    expect(requests[0]!.search.toString()).toBe("limit=12");
  });

  it("M3: en curation_finished está en espera, con el motivo, y no se pide", async () => {
    mockBackend.setSystemState("curation_finished");
    renderWithProviders(`/movies/${IDS.matrix}`);
    const section = await findSection();
    expect(await within(section).findByText("Las recomendaciones se habilitan cuando termine el entrenamiento del recomendador.")).toBeInTheDocument();
    await waitFor(() => expect(mockBackend.requests("GET", "/api/status").length).toBeGreaterThan(2));
    expect(similarRequests()).toHaveLength(0);
  });

  it("M4: cuando el estado pasa a indexed, se piden solas", async () => {
    mockBackend.setSystemState("curation_finished");
    renderWithProviders(`/movies/${IDS.matrix}`);
    const section = await findSection();
    await within(section).findByText("Las recomendaciones se habilitan cuando termine el entrenamiento del recomendador.");
    mockBackend.setSystemState("indexed");
    expect(await within(section).findByRole("list", { name: "Más como esta" })).toBeInTheDocument();
    expect(similarRequests()).toHaveLength(1);
  });

  it("M5: 503 dependency_unavailable dos veces y después 200: 'Cargando recomendaciones…' y, sin intervención, las películas", async () => {
    mockBackend.failNext("GET", SIMILAR_PATH, { status: 503, code: "dependency_unavailable" }, 2);
    renderWithProviders(`/movies/${IDS.matrix}`, { config: { retryAfterUnitMs: 15 } });
    const section = await findSection();
    expect(await within(section).findByText("Cargando recomendaciones…")).toBeInTheDocument();
    expect(await within(section).findByRole("list", { name: "Más como esta" })).toBeInTheDocument();
    expect(similarRequests()).toHaveLength(3);
  });

  it("M6: si similares responde 404: 'No hay películas similares para esta.', sin reintentar", async () => {
    mockBackend.setSimilar(IDS.matrix, null);
    renderWithProviders(`/movies/${IDS.matrix}`);
    const section = await findSection();
    expect(await within(section).findByText("No hay películas similares para esta.")).toBeInTheDocument();
    expect(within(section).queryByRole("alert")).not.toBeInTheDocument();
    expect(similarRequests()).toHaveLength(1);
  });

  it("M7: se piden 12 y llegan 9: se muestran las 9", async () => {
    const ids = MOVIES.filter((movie) => movie.id !== IDS.matrix).slice(0, 12).map((movie) => movie.id);
    mockBackend.setMovies(MOVIES.filter((movie) => !ids.slice(9).includes(movie.id)));
    mockBackend.setSimilar(IDS.matrix, ids);
    renderWithProviders(`/movies/${IDS.matrix}`);
    const row = await findRow();
    expect(within(row).getAllByRole("listitem")).toHaveLength(9);
  });

  it("lista vacía: 'No hay recomendaciones por ahora.'", async () => {
    mockBackend.setSimilar(IDS.matrix, []);
    renderWithProviders(`/movies/${IDS.matrix}`);
    const section = await findSection();
    expect(await within(section).findByText("No hay recomendaciones por ahora.")).toBeInTheDocument();
  });

  it("otro error: un mensaje y 'Reintentar'", async () => {
    mockBackend.failNext("GET", SIMILAR_PATH, { status: 500 }, 1);
    const { user } = renderWithProviders(`/movies/${IDS.matrix}`);
    const section = await findSection();
    const alert = await within(section).findByRole("alert");
    expect(alert).toHaveTextContent("No pudimos cargar las películas similares.");
    await user.click(within(alert).getByRole("button", { name: "Reintentar" }));
    expect(await within(section).findByRole("list", { name: "Más como esta" })).toBeInTheDocument();
  });

  it("antes de la primera respuesta de /api/status: 'Consultando el estado del sistema…'", async () => {
    const release = mockBackend.pause("GET", "/api/status");
    renderWithProviders(`/movies/${IDS.matrix}`);
    const section = await findSection();
    expect(within(section).getByText("Consultando el estado del sistema…")).toBeInTheDocument();
    expect(similarRequests()).toHaveLength(0);
    release();
    expect(await within(section).findByRole("list", { name: "Más como esta" })).toBeInTheDocument();
  });

  it("ir a una similar abre su ficha desde el principio (reseñas en la página 1)", async () => {
    const { user, router } = renderWithProviders(`/movies/${IDS.matrix}`);
    const reviews = await screen.findByRole("region", { name: "Reseñas de la comunidad" });
    await within(reviews).findByRole("list", { name: "Reseñas" });
    await user.click(within(reviews).getByRole("button", { name: "Siguiente" }));
    expect(within(reviews).getByText("Página 2 de 3")).toBeInTheDocument();

    const row = await findRow();
    await user.click(within(row).getByRole("link", { name: "The Matrix Reloaded" }));
    expect(router.state.location.pathname).toBe("/movies/573a13a2f29313caabd0b8f3");
    expect(await screen.findByRole("heading", { level: 1, name: "The Matrix Reloaded" })).toBeInTheDocument();
    await waitFor(() =>
      expect(mockBackend.requests("GET", "/api/movies/:movieId/reviews").at(-1)!.path).toBe("/api/movies/573a13a2f29313caabd0b8f3/reviews"),
    );
    expect(mockBackend.requests("GET", "/api/movies/:movieId/reviews").at(-1)!.search.get("page")).toBe("1");
  });
});

describe("More like this, en inglés (glosario del cambio 01)", () => {
  const findEnSection = () => screen.findByRole("region", { name: "More like this" });

  it("se pide sin lang y se muestra como una fila con título 'More like this'", async () => {
    renderWithProviders(`/movies/${IDS.matrix}`, { lang: "en" });
    const section = await findEnSection();
    const row = await within(section).findByRole("list", { name: "More like this" });
    expect(within(row).getAllByRole("listitem").length).toBeGreaterThan(0);
    expect(within(row).getByRole("link", { name: "The Matrix Reloaded" })).toHaveAttribute("href", "/movies/573a13a2f29313caabd0b8f3");
    expect(similarRequests()[0]!.langs).toEqual([]);
  });

  it("M3: en curation_finished está en espera, con el motivo en inglés, y no se pide", async () => {
    mockBackend.setSystemState("curation_finished");
    renderWithProviders(`/movies/${IDS.matrix}`, { lang: "en" });
    const section = await findEnSection();
    expect(await within(section).findByText("Recommendations unlock when the recommender finishes training.")).toBeInTheDocument();
    await waitFor(() => expect(mockBackend.requests("GET", "/api/status").length).toBeGreaterThan(2));
    expect(similarRequests()).toHaveLength(0);
  });

  it("M5: 503 dependency_unavailable dos veces y después 200: 'Loading recommendations…' y, sin intervención, las películas", async () => {
    mockBackend.failNext("GET", SIMILAR_PATH, { status: 503, code: "dependency_unavailable" }, 2);
    renderWithProviders(`/movies/${IDS.matrix}`, { lang: "en", config: { retryAfterUnitMs: 15 } });
    const section = await findEnSection();
    expect(await within(section).findByText("Loading recommendations…")).toBeInTheDocument();
    expect(await within(section).findByRole("list", { name: "More like this" })).toBeInTheDocument();
    expect(similarRequests()).toHaveLength(3);
  });

  it("M6: si similares responde 404: 'There are no similar movies for this one.'", async () => {
    mockBackend.setSimilar(IDS.matrix, null);
    renderWithProviders(`/movies/${IDS.matrix}`, { lang: "en" });
    const section = await findEnSection();
    expect(await within(section).findByText("There are no similar movies for this one.")).toBeInTheDocument();
    expect(within(section).queryByRole("alert")).not.toBeInTheDocument();
    expect(similarRequests()).toHaveLength(1);
  });

  it("otro error: 'We couldn't load similar movies.' y 'Try again'", async () => {
    mockBackend.failNext("GET", SIMILAR_PATH, { status: 500 }, 1);
    const { user } = renderWithProviders(`/movies/${IDS.matrix}`, { lang: "en" });
    const section = await findEnSection();
    const alert = await within(section).findByRole("alert");
    expect(alert).toHaveTextContent("We couldn't load similar movies.");
    await user.click(within(alert).getByRole("button", { name: "Try again" }));
    expect(await within(section).findByRole("list", { name: "More like this" })).toBeInTheDocument();
  });

  it("antes de la primera respuesta de /api/status: 'Checking system status…'", async () => {
    const release = mockBackend.pause("GET", "/api/status");
    renderWithProviders(`/movies/${IDS.matrix}`, { lang: "en" });
    const section = await findEnSection();
    expect(within(section).getByText("Checking system status…")).toBeInTheDocument();
    release();
    expect(await within(section).findByRole("list", { name: "More like this" })).toBeInTheDocument();
  });

  it("al cambiar de idioma, las similares se piden otra vez con la cookie lang=es y se ve el título en español", async () => {
    const { user } = renderWithProviders(`/movies/${IDS.matrix}`, { lang: "en" });
    await within(await findEnSection()).findByRole("list", { name: "More like this" });
    await user.click(screen.getByRole("button", { name: "Español" }));
    expect(await findSection()).toBeInTheDocument();
    await waitFor(() => expect(similarRequests().map((request) => request.langs)).toEqual([[], ["es"]]));
    expect(await findRow()).toBeInTheDocument();
  });
});
