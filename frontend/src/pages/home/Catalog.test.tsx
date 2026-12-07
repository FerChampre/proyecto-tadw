import { act, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { makeMovie } from "../../test/fixtures";
import { mockBackend } from "../../test/mockBackend";
import { renderWithProviders } from "../../test/render";

/** Catálogo en `/` (spec §7), por el árbol de rutas real. */

const catalog = () => screen.getByRole("list", { name: "Catálogo" });
const findCatalog = () => screen.findByRole("list", { name: "Catálogo" });
const titles = () => within(catalog()).getAllByRole("heading", { level: 3 }).map((heading) => heading.textContent);
// La búsqueda está en el encabezado (F32): C2 se escribe ahí.
const searchbox = () => screen.getByRole("searchbox", { name: "Buscar películas" });
// "Explorar por género" (GenreRail) reemplaza al `<select>`: una lista de enlaces con `aria-current`.
const genreLink = (name: string) => within(screen.getByRole("list", { name: "Géneros" })).getByRole("link", { name });
const currentGenre = () => within(screen.getByRole("list", { name: "Géneros" })).getByRole("link", { current: "page" }).textContent;
const sectionTitle = (name: string) => screen.getByRole("heading", { level: 2, name });
const movieRequests = () => mockBackend.requests("GET", "/api/movies");
const lastMovieQuery = () => movieRequests().at(-1)!.search.toString();

async function waitForTitles(count: number) {
  await waitFor(() => expect(within(catalog()).getAllByRole("listitem")).toHaveLength(count));
}

describe("catálogo (spec §7)", () => {
  it("C1: en / se ve la primera página del catálogo (24 películas) con sus posters", async () => {
    renderWithProviders("/");
    const list = await findCatalog();
    await waitForTitles(24);
    const first = within(list).getByRole("link", { name: "1942: A Love Story" });
    expect(first).toHaveAttribute("href", "/movies/573a1399f29313caabcee2fc");
    expect(within(first).getByRole("img", { name: "1942: A Love Story" })).toHaveAttribute("src", expect.stringMatching(/^https:\/\//));
    expect(within(list).getAllByRole("img")).toHaveLength(24);
    expect(screen.getByText("30 títulos")).toBeInTheDocument();
    expect(screen.getByText("Página 1 de 2")).toBeInTheDocument();
    // Sin usuario, la cabecera es la bienvenida: su mosaico usa la misma consulta (un solo pedido).
    expect(screen.getByTestId("welcome")).toBeInTheDocument();
    expect(movieRequests()).toHaveLength(1);
    expect(lastMovieQuery()).toBe("page=1&page_size=24");
    // Título de la sección y fila de géneros (spec §5.5).
    expect(sectionTitle("Todo el catálogo, de la A a la Z")).toBeInTheDocument();
    expect(sectionTitle("Explorar por género")).toBeInTheDocument();
    expect(within(screen.getByRole("list", { name: "Géneros" })).getAllByRole("link")).toHaveLength(26);
  });

  it("la primera carga espera la lista de géneros y muestra tarjetas esqueleto", async () => {
    const releaseGenres = mockBackend.pause("GET", "/api/genres");
    renderWithProviders("/");
    expect(await screen.findByText("Cargando catálogo…")).toBeInTheDocument();
    await waitFor(() => expect(mockBackend.requests("GET", "/api/genres")).toHaveLength(1));
    expect(movieRequests()).toHaveLength(0);
    releaseGenres();
    await findCatalog();
    expect(movieRequests()).toHaveLength(1);
    expect(screen.queryByText("Cargando catálogo…")).not.toBeInTheDocument();
  });

  it("C2: escribir 'matrix' busca después de la espera (no una vez por tecla) y la URL pasa a /?q=matrix", async () => {
    const { user, router } = renderWithProviders("/", { config: { searchDebounceMs: 150 } });
    await findCatalog();
    await user.type(searchbox(), "matrix");
    expect(router.state.location.search).toBe("");
    await waitFor(() => expect(router.state.location.search).toBe("?q=matrix"));
    // Se reemplaza la entrada del historial: escribir no lo llena (plan §3.4).
    expect(router.state.historyAction).toBe("REPLACE");
    await waitForTitles(5);
    expect(titles()).toEqual(["Armitage: Dual Matrix", "The Animatrix", "The Matrix", "The Matrix Reloaded", "The Matrix Revolutions"]);
    expect(movieRequests().map((request) => request.search.get("q"))).toEqual([null, "matrix"]);
    expect(screen.getByText("5 resultados para «matrix»")).toBeInTheDocument();
    // Con búsqueda, el título dice lo que se ve y no hay destacada ni bienvenida (V4).
    expect(sectionTitle("Resultados para «matrix»")).toBeInTheDocument();
    expect(screen.queryByTestId("welcome")).not.toBeInTheDocument();
  });

  it("C2: la búsqueda va sin espacios al inicio ni al final, Enter la aplica enseguida y vacía no manda q", async () => {
    const { user, router } = renderWithProviders("/", { config: { searchDebounceMs: 60_000 } });
    await findCatalog();
    await user.type(searchbox(), "  matrix  {Enter}");
    expect(router.state.location.search).toBe("?q=matrix");
    await waitFor(() => expect(lastMovieQuery()).toBe("q=matrix&page=1&page_size=24"));
    await user.click(screen.getByRole("button", { name: "Borrar búsqueda" }));
    expect(router.state.location.search).toBe("");
    expect(searchbox()).toHaveValue("");
    // La página sin búsqueda ya estaba en caché: se vuelve a ver sin pedirla de nuevo.
    await waitForTitles(24);
    expect(movieRequests().map((request) => request.search.get("q"))).toEqual([null, "matrix"]);
  });

  it("C3: elegir 'Drama' con la búsqueda 'love' pide q=love y genre=Drama juntos, desde la página 1", async () => {
    const { user, router } = renderWithProviders("/?page=2", { config: { pageSizes: { catalog: 10 } } });
    await findCatalog();
    expect(screen.getByText("Página 2 de 3")).toBeInTheDocument();
    await user.type(searchbox(), "love");
    await waitFor(() => expect(router.state.location.search).toBe("?q=love"));
    await user.click(genreLink("Drama"));
    expect(router.state.location.search).toBe("?q=love&genre=Drama");
    expect(router.state.historyAction).toBe("PUSH");
    await waitFor(() => expect(lastMovieQuery()).toBe("q=love&genre=Drama&page=1&page_size=10"));
    await waitForTitles(5);
    expect(screen.getByText("5 resultados para «love» en Drama")).toBeInTheDocument();
    expect(sectionTitle("Drama: resultados para «love»")).toBeInTheDocument();
  });

  it("C3: si se elige el género antes de que se aplique la búsqueda, se mandan los dos en un solo pedido", async () => {
    const { user, router } = renderWithProviders("/", { config: { searchDebounceMs: 60_000 } });
    await findCatalog();
    await user.type(searchbox(), "love");
    await user.click(genreLink("Drama"));
    expect(router.state.location.search).toBe("?q=love&genre=Drama");
    await waitFor(() => expect(movieRequests()).toHaveLength(2));
    expect(lastMovieQuery()).toBe("q=love&genre=Drama&page=1&page_size=24");
  });

  it("C4: ir a la página 2 y volver con 'atrás' vuelve a la página 1 con los mismos filtros", async () => {
    const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
    const { user, router } = renderWithProviders("/?genre=Drama", { config: { pageSizes: { catalog: 10 } } });
    await findCatalog();
    await waitForTitles(10);
    expect(screen.getByText("Página 1 de 2")).toBeInTheDocument();
    const firstPage = titles();

    const release = mockBackend.pause("GET", "/api/movies");
    await user.click(screen.getByRole("button", { name: "Siguiente" }));
    expect(router.state.location.search).toBe("?genre=Drama&page=2");
    expect(router.state.historyAction).toBe("PUSH");
    // Mientras carga, se sigue viendo la página anterior atenuada (spec §7).
    expect(catalog()).toHaveAttribute("aria-busy", "true");
    expect(titles()).toEqual(firstPage);
    release();
    await waitFor(() => expect(catalog()).not.toHaveAttribute("aria-busy"));
    expect(screen.getByText("Página 2 de 2")).toBeInTheDocument();
    expect(titles()).toHaveLength(6);
    expect(lastMovieQuery()).toBe("genre=Drama&page=2&page_size=10");

    // Al cambiar de página se vuelve al principio de la grilla, con el foco en su encabezado.
    const heading = sectionTitle("Drama");
    expect(scroll.mock.contexts).toContain(heading);
    expect(heading).toHaveFocus();

    await act(() => router.navigate(-1));
    expect(router.state.location.search).toBe("?genre=Drama");
    await waitFor(() => expect(titles()).toEqual(firstPage));
    expect(screen.getByText("Página 1 de 2")).toBeInTheDocument();
    expect(currentGenre()).toBe("Drama");
    expect(sectionTitle("Drama")).toBeInTheDocument();
  });

  it("C4: 'atrás' después de una búsqueda devuelve también el texto del campo", async () => {
    const { user, router } = renderWithProviders("/?q=love");
    await findCatalog();
    expect(searchbox()).toHaveValue("love");
    await user.click(genreLink("Comedy"));
    await waitFor(() => expect(router.state.location.search).toBe("?q=love&genre=Comedy"));
    await act(() => router.navigate("/?q=matrix"));
    expect(searchbox()).toHaveValue("matrix");
    await act(() => router.navigate(-1));
    expect(searchbox()).toHaveValue("love");
    expect(currentGenre()).toBe("Comedy");
  });

  it("C5: /?page=abc&genre=Inventado muestra la página 1 sin filtro de género, sin pedir esos valores", async () => {
    renderWithProviders("/?page=abc&genre=Inventado");
    await findCatalog();
    await waitForTitles(24);
    expect(screen.getByText("Página 1 de 2")).toBeInTheDocument();
    expect(currentGenre()).toBe("Todos");
    expect(movieRequests()).toHaveLength(1);
    expect(lastMovieQuery()).toBe("page=1&page_size=24");
  });

  it("C5: un parámetro repetido no llega repetido al backend (vale el primero)", async () => {
    renderWithProviders("/?q=matrix&q=love&genre=Sci-Fi&genre=Drama&page=1&page=2");
    await findCatalog();
    await waitForTitles(4);
    expect(movieRequests()).toHaveLength(1);
    expect(lastMovieQuery()).toBe("q=matrix&genre=Sci-Fi&page=1&page_size=24");
    expect(searchbox()).toHaveValue("matrix");
    expect(currentGenre()).toBe("Sci-Fi");
  });

  it("C6: búsqueda sin resultados: 'No encontramos películas' y un botón que limpia los filtros", async () => {
    const { user, router } = renderWithProviders("/?q=zzzz&genre=Drama");
    expect(await screen.findByText("No encontramos películas")).toBeInTheDocument();
    expect(screen.queryByRole("list", { name: "Catálogo" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Limpiar filtros" }));
    expect(router.state.location.search).toBe("");
    expect(searchbox()).toHaveValue("");
    await findCatalog();
    expect(currentGenre()).toBe("Todos");
    await waitForTitles(24);
  });

  it("C7: /?page=999 con menos páginas: 'Esta página no existe' y un enlace a la página 1", async () => {
    const { user, router } = renderWithProviders("/?genre=Drama&page=999");
    expect(await screen.findByText("Esta página no existe")).toBeInTheDocument();
    const link = screen.getByRole("link", { name: "Ir a la página 1" });
    expect(link).toHaveAttribute("href", "/?genre=Drama");
    await user.click(link);
    expect(router.state.location.search).toBe("?genre=Drama");
    await findCatalog();
    await waitForTitles(16);
    // Una sola página: no hace falta la paginación.
    expect(screen.queryByRole("navigation", { name: "Páginas del catálogo" })).not.toBeInTheDocument();
  });

  it("C9: dos películas con el mismo título (durante la curación) se muestran las dos", async () => {
    const first = makeMovie({ title: "Duplicada" });
    const second = makeMovie({ title: "Duplicada", year: null, poster: null });
    mockBackend.setMovies([first, second]);
    renderWithProviders("/");
    const list = await findCatalog();
    await waitFor(() => expect(within(list).getAllByRole("link", { name: "Duplicada" })).toHaveLength(2));
    expect(within(list).getAllByRole("link", { name: "Duplicada" }).map((link) => link.getAttribute("href"))).toEqual([
      `/movies/${first.id}`,
      `/movies/${second.id}`,
    ]);
  });

  it("si el catálogo no responde (después de los reintentos), un error con 'Reintentar'", async () => {
    mockBackend.failNext("GET", "/api/movies", { status: 503, code: "dependency_unavailable" }, 3);
    const { user } = renderWithProviders("/");
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("No pudimos cargar el catálogo.");
    expect(alert).toHaveTextContent("El servicio no responde en este momento. Probá de nuevo en unos segundos.");
    await user.click(within(alert).getByRole("button", { name: "Reintentar" }));
    await findCatalog();
    await waitForTitles(24);
  });
});
