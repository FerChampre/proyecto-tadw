import { screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { IDS } from "../test/fixtures";
import { mockBackend } from "../test/mockBackend";
import { renderWithProviders } from "../test/render";

/** Idioma de los datos: qué `lang` llevan los pedidos (cambio 01, spec §4.1, F25). */

const waitForRequests = async (...paths: string[]) => {
  for (const path of paths) await waitFor(() => expect(mockBackend.requests("GET", path).length).toBeGreaterThan(0));
};

const SCREENS: { name: string; route: string; paths: string[] }[] = [
  { name: "inicio", route: "/", paths: ["/api/status", "/api/users", "/api/genres", "/api/movies", "/api/users/:userId/recommendations"] },
  {
    name: "ficha",
    route: `/movies/${IDS.matrix}`,
    paths: ["/api/movies/:movieId", "/api/movies/:movieId/reviews", "/api/movies/:movieId/similar"],
  },
  { name: "reseñas del usuario", route: `/users/${IDS.userWithReviews}`, paths: ["/api/users/:userId/reviews"] },
  { name: "auditoría", route: "/audit", paths: ["/api/audit/summary", "/api/audit/records"] },
];

describe("B1: todos los pedidos de cada pantalla llevan la cookie lang=es (y ninguno en inglés), nunca lang en la query", () => {
  for (const screenCase of SCREENS) {
    it(`${screenCase.name} con la cookie lang=es`, async () => {
      renderWithProviders(screenCase.route, { userId: "usr_0042" });
      await waitForRequests("/api/status", "/api/users", ...screenCase.paths);
      const seen = mockBackend.requestsSeen();
      expect(seen.length).toBeGreaterThanOrEqual(3);
      for (const request of seen) {
        expect(request.langs, `${request.method} ${request.path}${request.url.search}`).toEqual(["es"]);
        // El idioma va en la cookie, nunca en la query.
        expect(request.queryLangs).toEqual([]);
      }
      if (screenCase.name === "reseñas del usuario") {
        expect(mockBackend.requests("GET", "/api/movies/:movieId")).toHaveLength(0);
      }
    });

    it(`${screenCase.name} en inglés, sin cookie`, async () => {
      renderWithProviders(screenCase.route, { userId: "usr_0042", lang: "en" });
      await waitForRequests("/api/status", "/api/users", ...screenCase.paths);
      const seen = mockBackend.requestsSeen();
      expect(seen.length).toBeGreaterThanOrEqual(3);
      for (const request of seen) {
        expect(request.url.search, `${request.method} ${request.path}`).not.toContain("lang");
        expect(request.langs, `${request.method} ${request.path}`).toEqual([]);
      }
      if (screenCase.name === "reseñas del usuario") {
        expect(mockBackend.requests("GET", "/api/movies/:movieId")).toHaveLength(0);
      }
    });
  }
});

describe("B2: publicar una reseña en español", () => {
  it("POST /api/movies/{id}/reviews con la cookie lang=es y el mismo cuerpo", async () => {
    const { user } = renderWithProviders(`/movies/${IDS.matrix}`, { userId: "usr_0042" });
    const form = await screen.findByRole("region", { name: "Tu reseña" });
    const comment = within(form).getByRole("textbox", { name: "Comentario" });
    await waitFor(() => expect(comment).toBeEnabled());
    await user.click(within(form).getByRole("radio", { name: "4 estrellas" }));
    await user.click(comment);
    await user.paste("  Muy buena  ");
    await user.click(within(form).getByRole("button", { name: "Publicar reseña" }));

    await waitFor(() => expect(mockBackend.requests("POST")).toHaveLength(1));
    const [post] = mockBackend.requests("POST");
    expect(post!.path).toBe(`/api/movies/${IDS.matrix}/reviews`);
    expect(post!.url.search).toBe("");
    expect(post!.langs).toEqual(["es"]);
    expect(post!.body).toEqual({ user_id: "usr_0042", rating: 4, comment: "Muy buena" });
  });

  it("en inglés el POST no lleva lang", async () => {
    const { user } = renderWithProviders(`/movies/${IDS.matrix}`, { userId: "usr_0042", lang: "en" });
    const form = await screen.findByRole("region", { name: "Your review" });
    const comment = within(form).getByRole("textbox", { name: "Comment" });
    await waitFor(() => expect(comment).toBeEnabled());
    await user.click(within(form).getByRole("radio", { name: "4 stars" }));
    await user.click(comment);
    await user.paste("Muy buena");
    await user.click(within(form).getByRole("button", { name: "Publish review" }));
    await waitFor(() => expect(mockBackend.requests("POST")).toHaveLength(1));
    expect(mockBackend.requests("POST")[0]!.url.search).toBe("");
  });
});

describe("B7: con la cookie lang=es, /?q=matrix&lang=en", () => {
  it("interfaz en español y un solo GET /api/movies con q=matrix, sin lang en la query y con la cookie lang=es", async () => {
    renderWithProviders("/?q=matrix&lang=en");
    await waitFor(() => expect(mockBackend.requests("GET", "/api/movies").length).toBeGreaterThan(0));
    // Se espera a que todo se asiente: un pedido repetido llegaría enseguida.
    await waitForRequests("/api/status", "/api/users", "/api/genres");
    expect(await screen.findByRole("group", { name: "Idioma" })).toBeInTheDocument();
    const movies = mockBackend.requests("GET", "/api/movies");
    expect(movies).toHaveLength(1);
    expect(movies[0]!.search.getAll("q")).toEqual(["matrix"]);
    expect(movies[0]!.search.has("lang")).toBe(false);
    expect(movies[0]!.langs).toEqual(["es"]);
    for (const request of mockBackend.requestsSeen()) expect(request.langs).toEqual(["es"]);
  });

  it("L7: sin la cookie, ?lang=es en la URL se ignora: interfaz en inglés y pedidos sin lang", async () => {
    renderWithProviders("/?q=matrix&lang=es", { lang: "en" });
    await waitFor(() => expect(mockBackend.requests("GET", "/api/movies").length).toBeGreaterThan(0));
    expect(await screen.findByRole("group", { name: "Language" })).toBeInTheDocument();
    for (const request of mockBackend.requestsSeen()) {
      expect(request.langs).toEqual([]);
      expect(request.queryLangs).toEqual([]);
    }
  });
});
