import { act, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { IDS, MOVIES, makeMovie } from "../../test/fixtures";
import { mockBackend } from "../../test/mockBackend";
import { renderWithProviders } from "../../test/render";
import { HomePage } from "./HomePage";

/**
 * Inicio (cambio 01, spec §5.5): destacada, bienvenida, fila de géneros y títulos de los
 * resultados. Los casos C y M de la base están en `Catalog.test.tsx` y `RecommendedSection.test.tsx`.
 */

const billboard = () => screen.getByTestId("billboard");
const findBillboard = () => screen.findByTestId("billboard");
const welcome = () => screen.getByTestId("welcome");
const findCatalog = () => screen.findByRole("list", { name: /^(Catálogo|Catalog)$/ });
const genreRail = () => screen.getByRole("list", { name: /^(Géneros|Genres)$/ });
const movieFichaRequests = () => mockBackend.requests("GET", "/api/movies/:movieId");
const heading2 = (name: string) => screen.getByRole("heading", { level: 2, name });

/** Recomendadas con The Matrix primero, y las demás de la muestra. */
function recommendMatrixFirst() {
  const others = MOVIES.filter((movie) => movie.id !== IDS.matrix).slice(0, 11);
  mockBackend.setRecommendations("usr_0042", { movieIds: [IDS.matrix, ...others.map((movie) => movie.id)] });
}

describe("destacada (V1, V5)", () => {
  it("V1: indexed, usuario elegido y personalized: la destacada muestra la primera recomendada, con sus datos, motivo y sinopsis", async () => {
    mockBackend.setGenresShape("pairs");
    recommendMatrixFirst();
    renderWithProviders("/", { userId: "usr_0042" });

    const feature = within(await findBillboard());
    expect(feature.getByRole("heading", { level: 2, name: "The Matrix" })).toBeInTheDocument();
    expect(feature.getByRole("img", { name: "The Matrix" })).toBeInTheDocument();
    expect(feature.getByText("1999")).toBeInTheDocument();
    expect(feature.getByText("8,7")).toBeInTheDocument();
    // Géneros con su etiqueta (F26), no con el valor.
    expect(feature.getByText("Acción")).toBeInTheDocument();
    expect(feature.getByText("Ciencia ficción")).toBeInTheDocument();
    expect(feature.queryByText("Sci-Fi")).not.toBeInTheDocument();
    expect(await feature.findByText("Elegida para Isabella Sanchez según sus reseñas")).toBeInTheDocument();
    // La duración y la sinopsis salen de la ficha.
    expect(await feature.findByText("2 h 16 min")).toBeInTheDocument();
    expect(feature.getByText(/^A computer hacker learns from mysterious rebels/)).toBeInTheDocument();
    expect(feature.getByRole("link", { name: "Ver ficha" })).toHaveAttribute("href", `/movies/${IDS.matrix}`);
    expect(feature.getByRole("link", { name: "Calificar" })).toHaveAttribute("href", `/movies/${IDS.matrix}`);
    // No hay video.
    expect(screen.queryByText(/Reproducir|Mirar/)).not.toBeInTheDocument();
    // La ficha de la destacada se pidió una sola vez, y las recomendaciones también.
    expect(movieFichaRequests().map((request) => request.path)).toEqual([`/api/movies/${IDS.matrix}`]);
    expect(mockBackend.requests("GET", "/api/users/:userId/recommendations")).toHaveLength(1);

    // La fila empieza en la segunda película.
    const row = within(screen.getByRole("region", { name: "Recomendadas para vos" })).getByRole("list", { name: "Recomendadas para vos" });
    expect(within(row).getAllByRole("listitem")).toHaveLength(11);
    expect(within(row).queryByRole("link", { name: "The Matrix" })).not.toBeInTheDocument();
    expect(within(row).getAllByRole("link")[0]).not.toHaveAttribute("href", `/movies/${IDS.matrix}`);
  });

  it("V1: hasta tres géneros, y sin sinopsis corta se usa la larga", async () => {
    const movie = makeMovie({ title: "Con cuatro géneros", genres: ["Drama", "Comedy", "Romance", "War"], plot: "", fullplot: "La sinopsis larga de la película." });
    mockBackend.addMovies(movie);
    mockBackend.setRecommendations("usr_0042", { movieIds: [movie.id, IDS.matrix] });
    renderWithProviders("/", { userId: "usr_0042" });
    const feature = within(await findBillboard());
    expect(await feature.findByText("La sinopsis larga de la película.")).toBeInTheDocument();
    for (const genre of ["Drama", "Comedy", "Romance"]) expect(feature.getByText(genre)).toBeInTheDocument();
    expect(feature.queryByText("War")).not.toBeInTheDocument();
  });

  it("V1: mientras llega la ficha se ven los datos de la recomendación y, si falla, se omiten la duración y la sinopsis", async () => {
    mockBackend.failNext("GET", "/api/movies/:movieId", { status: 404 });
    recommendMatrixFirst();
    renderWithProviders("/", { userId: "usr_0042" });
    const feature = within(await findBillboard());
    expect(feature.getByRole("heading", { level: 2, name: "The Matrix" })).toBeInTheDocument();
    await waitFor(() => expect(movieFichaRequests()).toHaveLength(1));
    await waitFor(() => expect(billboard().querySelector(".animate-pulso")).toBeNull());
    expect(feature.queryByText(/A computer hacker/)).not.toBeInTheDocument();
    expect(feature.queryByText(/min$/)).not.toBeInTheDocument();
    expect(feature.getByRole("link", { name: "Ver ficha" })).toBeInTheDocument();
  });

  it("V1: con popular_fallback el motivo es 'Popular en DCIC-Flix26'", async () => {
    mockBackend.setRecommendations("usr_0042", { strategy: "popular_fallback", movieIds: [IDS.matrix, IDS.godfather, IDS.armitage] });
    renderWithProviders("/", { userId: "usr_0042" });
    const feature = within(await findBillboard());
    expect(feature.getByText("Populares en DCIC-Flix26")).toBeInTheDocument();
    expect(feature.queryByText(/Elegida para/)).not.toBeInTheDocument();
  });

  it("V5: 'Calificar' navega a la ficha con state.focusReview (el foco lo hace la ficha)", async () => {
    recommendMatrixFirst();
    // Solo la pantalla de inicio: la ficha es de otra tarea.
    const { user, router } = renderWithProviders(<HomePage />, { userId: "usr_0042" });
    const feature = within(await findBillboard());
    await user.click(feature.getByRole("link", { name: "Calificar" }));
    expect(router.state.location.pathname).toBe(`/movies/${IDS.matrix}`);
    expect(router.state.location.search).toBe("");
    expect(router.state.location.state).toEqual({ focusReview: true });
  });

  it("'Ver ficha' navega a la ficha sin pedir el foco en el formulario", async () => {
    recommendMatrixFirst();
    const { user, router } = renderWithProviders(<HomePage />, { userId: "usr_0042" });
    await user.click(within(await findBillboard()).getByRole("link", { name: "Ver ficha" }));
    expect(router.state.location.pathname).toBe(`/movies/${IDS.matrix}`);
    expect(router.state.location.state).toBeNull();
  });
});

describe("bienvenida (V2, V3)", () => {
  it("V2: sin usuario, la bienvenida ofrece 'Elegir usuario', que abre el selector; no se pide ninguna ficha", async () => {
    const { user } = renderWithProviders("/");
    await findCatalog();
    const intro = within(welcome());
    expect(intro.getByRole("heading", { level: 2, name: "Encontrá tu próxima película" })).toBeInTheDocument();
    expect(screen.queryByTestId("billboard")).not.toBeInTheDocument();
    // El mosaico usa los posters de la primera página: la misma consulta que la grilla.
    expect(within(screen.getByTestId("welcome-mosaic")).getAllByRole("presentation", { hidden: true }).length).toBeGreaterThan(0);
    expect(mockBackend.requests("GET", "/api/movies")).toHaveLength(1);

    await user.click(intro.getByRole("button", { name: "Elegir usuario" }));
    const combobox = screen.getByRole("combobox", { name: "Usuario activo" });
    expect(combobox).toHaveFocus();
    expect(combobox).toHaveAttribute("aria-expanded", "true");
    expect(movieFichaRequests()).toHaveLength(0);
    expect(mockBackend.requests("GET", "/api/users/:userId/recommendations")).toHaveLength(0);
  });

  it("V3: en curation_finished la bienvenida dice el motivo de espera de las recomendaciones; no se pide nada", async () => {
    mockBackend.setSystemState("curation_finished");
    renderWithProviders("/", { userId: "usr_0042" });
    await findCatalog();
    expect(
      await within(welcome()).findByText("Las recomendaciones se habilitan cuando termine el entrenamiento del recomendador."),
    ).toBeInTheDocument();
    expect(within(welcome()).queryByRole("button", { name: "Elegir usuario" })).not.toBeInTheDocument();
    expect(movieFichaRequests()).toHaveLength(0);
    expect(mockBackend.requests("GET", "/api/users/:userId/recommendations")).toHaveLength(0);
  });

  it("mientras cargan las recomendaciones es la bienvenida, y después pasa a la destacada", async () => {
    const release = mockBackend.pause("GET", "/api/users/:userId/recommendations");
    renderWithProviders("/", { userId: "usr_0042" });
    await findCatalog();
    expect(welcome()).toBeInTheDocument();
    expect(within(welcome()).queryByRole("button")).not.toBeInTheDocument();
    release();
    expect(await findBillboard()).toBeInTheDocument();
    expect(screen.queryByTestId("welcome")).not.toBeInTheDocument();
  });

  it("si las recomendaciones fallan, la bienvenida sigue y la fila muestra el error", async () => {
    mockBackend.failNext("GET", "/api/users/:userId/recommendations", { status: 500, code: "internal_error" }, 1);
    renderWithProviders("/", { userId: "usr_0042" });
    const section = await screen.findByRole("region", { name: "Recomendadas para vos" });
    expect(await within(section).findByRole("alert")).toHaveTextContent("No pudimos cargar las recomendaciones.");
    expect(welcome()).toBeInTheDocument();
    expect(screen.queryByTestId("billboard")).not.toBeInTheDocument();
  });
});

describe("géneros y títulos de los resultados (L5, L11)", () => {
  it("L11: con la cookie lang=es y géneros con pares, filtrar por 'Ciencia ficción' usa el valor Sci-Fi y todo dice 'Ciencia ficción'", async () => {
    mockBackend.setGenresShape("pairs");
    const { user, router } = renderWithProviders("/");
    await findCatalog();
    const link = within(genreRail()).getByRole("link", { name: "Ciencia ficción" });
    expect(link).toHaveAttribute("href", "/?genre=Sci-Fi");
    expect(within(genreRail()).queryByRole("link", { name: "Sci-Fi" })).not.toBeInTheDocument();

    await user.click(link);
    expect(router.state.location.search).toBe("?genre=Sci-Fi");
    await waitFor(() => expect(mockBackend.requests("GET", "/api/movies").at(-1)!.search.toString()).toBe("genre=Sci-Fi&page=1&page_size=24"));
    // La fila de géneros, el título y el resumen dicen la etiqueta, no el valor.
    expect(within(genreRail()).getByRole("link", { name: "Ciencia ficción" })).toHaveAttribute("aria-current", "page");
    expect(heading2("Ciencia ficción")).toBeInTheDocument();
    expect(await screen.findByText(/^\d+ resultados en Ciencia ficción$/)).toBeInTheDocument();
    expect(screen.queryByText(/Sci-Fi/)).not.toBeInTheDocument();
  });

  it("el título de los resultados es la etiqueta del género o '{género}: resultados para «matrix»'", async () => {
    mockBackend.setGenresShape("pairs");
    const { router } = renderWithProviders("/?genre=Sci-Fi&q=matrix");
    await findCatalog();
    expect(heading2("Ciencia ficción: resultados para «matrix»")).toBeInTheDocument();
    expect(await screen.findByText("4 resultados para «matrix» en Ciencia ficción")).toBeInTheDocument();
    await act(() => router.navigate("/?q=matrix"));
    expect(await screen.findByRole("heading", { level: 2, name: "Resultados para «matrix»" })).toBeInTheDocument();
  });

  it("L5: con q, género y página, cambiar a español conserva los resultados y el buscador", async () => {
    mockBackend.setGenresShape("pairs");
    const { user, router } = renderWithProviders("/?q=matrix&genre=Sci-Fi&page=2", { lang: "en", config: { pageSizes: { catalog: 2 } } });
    await findCatalog();
    expect(heading2("Sci-Fi: results for “matrix”")).toBeInTheDocument();
    expect(screen.getByRole("searchbox", { name: "Search movies" })).toHaveValue("matrix");

    await user.click(screen.getByRole("button", { name: "Español" }));
    expect(router.state.location.search).toBe("?q=matrix&genre=Sci-Fi&page=2");
    expect(await screen.findByRole("heading", { level: 2, name: "Ciencia ficción: resultados para «matrix»" })).toBeInTheDocument();
    expect(screen.getByRole("searchbox", { name: "Buscar películas" })).toHaveValue("matrix");
    expect(screen.getByText("Página 2 de 2")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "English" }));
    expect(router.state.location.search).toBe("?q=matrix&genre=Sci-Fi&page=2");
  });
});

describe("L6: ninguna URL del inicio lleva lang", () => {
  const expectNoLang = (href: string) => {
    expect(href, href).not.toContain("lang");
  };

  it("tarjetas, destacada, filas y géneros", async () => {
    recommendMatrixFirst();
    renderWithProviders("/", { userId: "usr_0042" });
    await findCatalog();
    await findBillboard();
    await screen.findByRole("list", { name: "Recomendadas para vos" });
    const anchors = Array.from(screen.getByRole("main").querySelectorAll<HTMLAnchorElement>("a[href]")).filter((anchor) => !anchor.getAttribute("href")!.startsWith("#"));
    // Destacada (2), fila de recomendadas (11), géneros (26) y grilla (24).
    expect(anchors.length).toBeGreaterThanOrEqual(2 + 11 + 26 + 24);
    for (const anchor of anchors) expectNoLang(anchor.getAttribute("href")!);
  });

  it("paginación, cambio de género, 'Limpiar filtros' e 'Ir a la página 1'", async () => {
    const { user, router } = renderWithProviders("/", { config: { pageSizes: { catalog: 10 } } });
    await findCatalog();
    await user.click(screen.getByRole("button", { name: "Siguiente" }));
    expectNoLang(router.state.location.search);
    expect(router.state.location.search).toBe("?page=2");

    await user.click(within(genreRail()).getByRole("link", { name: "Drama" }));
    expectNoLang(router.state.location.search);
    expect(router.state.location.search).toBe("?genre=Drama");

    await act(() => router.navigate("/?genre=Drama&page=999"));
    const first = await screen.findByRole("link", { name: "Ir a la página 1" });
    expectNoLang(first.getAttribute("href")!);
    await user.click(first);
    expect(router.state.location.search).toBe("?genre=Drama");

    await act(() => router.navigate("/?q=zzzz"));
    await user.click(await screen.findByRole("button", { name: "Limpiar filtros" }));
    expectNoLang(router.state.location.search);
    expect(router.state.location.search).toBe("");
  });

  it("todos los pedidos del inicio llevan la cookie lang=es (B1)", async () => {
    renderWithProviders("/", { userId: "usr_0042" });
    await findCatalog();
    await findBillboard();
    await waitFor(() => expect(movieFichaRequests()).toHaveLength(1));
    const requests = mockBackend.requestsSeen();
    expect(requests.length).toBeGreaterThan(4);
    for (const request of requests) expect(request.langs, request.path).toEqual(["es"]);
  });
});

describe("inicio en inglés", () => {
  it("destacada, géneros, catálogo y resultados en inglés, y ningún pedido lleva lang", async () => {
    recommendMatrixFirst();
    const { router } = renderWithProviders("/", { lang: "en", userId: "usr_0042" });
    expect(await screen.findByRole("heading", { level: 1, name: "Home" })).toBeInTheDocument();
    const feature = within(await findBillboard());
    expect(await feature.findByText("Picked for Isabella Sanchez based on their reviews")).toBeInTheDocument();
    expect(await feature.findByText("2h 16m")).toBeInTheDocument();
    expect(feature.getByText("8.7")).toBeInTheDocument();
    expect(feature.getByRole("link", { name: "View details" })).toHaveAttribute("href", `/movies/${IDS.matrix}`);
    expect(feature.getByRole("link", { name: "Rate it" })).toHaveAttribute("href", `/movies/${IDS.matrix}`);
    expect(screen.queryByText(/Play|Watch/)).not.toBeInTheDocument();

    expect(screen.getByRole("heading", { level: 2, name: "Recommended for you" })).toBeInTheDocument();
    expect(heading2("Browse by genre")).toBeInTheDocument();
    expect(heading2("All movies, A–Z")).toBeInTheDocument();
    await findCatalog();
    expect(screen.getByText("30 titles")).toBeInTheDocument();
    expect(screen.getByText("Page 1 of 2")).toBeInTheDocument();
    expect(within(genreRail()).getByRole("link", { name: "All" })).toHaveAttribute("aria-current", "page");
    for (const request of mockBackend.requestsSeen()) expect(request.langs, request.path).toEqual([]);

    await act(() => router.navigate("/?q=matrix"));
    expect(await screen.findByRole("heading", { level: 2, name: "Results for “matrix”" })).toBeInTheDocument();
    expect(await screen.findByText("5 results for “matrix”")).toBeInTheDocument();
    expect(screen.queryByTestId("billboard")).not.toBeInTheDocument();
  });

  it("bienvenida en inglés", async () => {
    renderWithProviders("/", { lang: "en" });
    await findCatalog();
    expect(within(welcome()).getByRole("heading", { level: 2, name: "Find your next movie" })).toBeInTheDocument();
    expect(within(welcome()).getByRole("button", { name: "Choose a user" })).toBeInTheDocument();
    const section = screen.getByRole("region", { name: "Recommended for you" });
    expect(within(section).getByText("Choose a user to see personalized recommendations.")).toBeInTheDocument();
  });

  it("sin resultados, en inglés", async () => {
    const { user, router } = renderWithProviders("/?q=zzzz", { lang: "en" });
    expect(await screen.findByText("We couldn't find any movies")).toBeInTheDocument();
    expect(screen.getByText("Try a different search or genre.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(router.state.location.search).toBe("");
  });

  it("página fuera de rango, en inglés", async () => {
    renderWithProviders("/?page=999", { lang: "en" });
    expect(await screen.findByText("This page doesn't exist")).toBeInTheDocument();
    expect(screen.getByText("These results have 2 pages.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Go to page 1" })).toHaveAttribute("href", "/");
  });
});
