import { screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { IDS, dirty, makeReview, nextHexId } from "../../test/fixtures";
import { mockBackend } from "../../test/mockBackend";
import { renderWithProviders } from "../../test/render";

/** Títulos de la primera página de `usr_0042` (12 reseñas), por fecha descendente. */
const PAGE_1_TITLES = [
  "The Godfather",
  "The Godfather: Part III",
  "Tokyo Godfathers",
  "Band of Brothers",
  "The Godfather: Part II",
  "Toy Story 2",
  "The Matrix Reloaded",
  "Pulp Fiction",
  "Toy Story",
  "The Matrix Revolutions",
];
const PAGE_2_TITLES = ["Toy Story 3", "The Animatrix"];

async function findReviewList(name = "Isabella Sanchez") {
  return screen.findByRole("list", { name: `Reseñas de ${name}` });
}

function movieLinks(list: HTMLElement): string[] {
  return within(list)
    .getAllByRole("listitem")
    .map((item) => within(item).queryByRole("link")?.textContent ?? "");
}

describe("Reseñas del usuario (spec §6.1, F6)", () => {
  it("F6: muestra el nombre del usuario y sus reseñas, 10 por página y más recientes primero", async () => {
    renderWithProviders(`/users/${IDS.userWithReviews}`);

    expect(await screen.findByRole("heading", { level: 1, name: "Isabella Sanchez" })).toBeInTheDocument();
    expect(screen.getByText("usr_0042")).toBeInTheDocument();
    const list = await findReviewList();
    expect(within(list).getAllByRole("listitem")).toHaveLength(10);
    await waitFor(() => expect(movieLinks(list)).toEqual(PAGE_1_TITLES));
    expect(screen.getByText("12 reseñas")).toBeInTheDocument();
    expect(document.title).toBe("Reseñas de Isabella Sanchez · DCIC-Flix26");

    const [request] = mockBackend.requests("GET", "/api/users/:userId/reviews");
    expect(request.path).toBe("/api/users/usr_0042/reviews");
    expect(Object.fromEntries(request.search)).toEqual({ page: "1", page_size: "10" });
  });

  it("F6: cada reseña muestra el título de su película con un enlace a la ficha, la nota, el comentario y la fecha", async () => {
    renderWithProviders(`/users/${IDS.userWithReviews}`);
    const list = await findReviewList();
    const first = within(list).getAllByRole("listitem")[0];
    const link = await within(first).findByRole("link", { name: "The Godfather" });
    expect(link).toHaveAttribute("href", `/movies/${IDS.godfather}`);
    expect(within(first).getByRole("img", { name: "5 de 5 estrellas" })).toBeInTheDocument();
    expect(within(first).getByText(/\[PRUEBA E2E\]/)).toBeInTheDocument();
    expect(within(first).getByText("6 dic 2026")).toBeInTheDocument();

    // La reseña con nota inferida por IA conserva su etiqueta.
    const bandOfBrothers = within(list).getAllByRole("listitem")[3];
    expect(within(bandOfBrothers).getByText("Nota inferida por IA")).toBeInTheDocument();
  });

  it("F6: muestra título y poster sin pedir GET /api/movies/{id}; con movie null muestra 'Película no disponible'", async () => {
    const missingMovie = nextHexId();
    mockBackend.setReviews([
      makeReview({ user_id: "usr_0042", movie_id: IDS.matrix, date: "2026-11-03T10:00:00Z" }),
      makeReview({ user_id: "usr_0042", movie_id: missingMovie, date: "2026-11-02T10:00:00Z" }),
      dirty.review({ user_id: "usr_0042", movie_id: "" }),
    ]);
    renderWithProviders(`/users/${IDS.userWithReviews}`);

    const list = await findReviewList();
    const [matrix, missing, orphan] = within(list).getAllByRole("listitem");
    expect(within(matrix).getByRole("link", { name: "The Matrix" })).toHaveAttribute("href", `/movies/${IDS.matrix}`);
    expect(within(missing).getByText("Película no disponible")).toBeInTheDocument();
    expect(within(missing).queryByRole("link")).not.toBeInTheDocument();
    expect(within(orphan).getByText("Película no disponible")).toBeInTheDocument();
    expect(within(orphan).getByText("Sin nota")).toBeInTheDocument();
    expect(mockBackend.requests("GET", "/api/movies/:movieId")).toHaveLength(0);
  });

  it("F6: con películas repetidas y al paginar ida y vuelta nunca pide GET /api/movies/{id}", async () => {
    mockBackend.setReviews([
      ...Array.from({ length: 10 }, (_, index) =>
        makeReview({ user_id: "usr_0042", movie_id: IDS.matrix, date: `2026-11-${String(20 - index).padStart(2, "0")}T10:00:00Z` }),
      ),
      makeReview({ user_id: "usr_0042", movie_id: IDS.godfather, date: "2026-01-01T10:00:00Z" }),
    ]);
    const { user } = renderWithProviders(`/users/${IDS.userWithReviews}`);
    const list = await findReviewList();
    await waitFor(() => expect(within(list).getAllByRole("link", { name: "The Matrix" })).toHaveLength(10));

    await user.click(screen.getByRole("button", { name: "Siguiente" }));
    expect(await screen.findByRole("link", { name: "The Godfather" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Anterior" }));
    await waitFor(() => expect(within(list).getAllByRole("link", { name: "The Matrix" })).toHaveLength(10));
    expect(mockBackend.requests("GET", "/api/movies/:movieId")).toHaveLength(0);
  });

  it("F6: paginación: 'Página 1 de 2'; 'Siguiente' muestra las 2 restantes y la página va en la URL", async () => {
    const { user, router } = renderWithProviders(`/users/${IDS.userWithReviews}`);
    const list = await findReviewList();
    await waitFor(() => expect(movieLinks(list)).toEqual(PAGE_1_TITLES));
    expect(screen.getByText("Página 1 de 2")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Anterior" })).toBeDisabled();

    await user.click(screen.getByRole("button", { name: "Siguiente" }));
    expect(await screen.findByText("Página 2 de 2")).toBeInTheDocument();
    await waitFor(() => expect(movieLinks(screen.getByRole("list", { name: "Reseñas de Isabella Sanchez" }))).toEqual(PAGE_2_TITLES));
    expect(router.state.location.search).toBe("?page=2");
    expect(Object.fromEntries(mockBackend.requests("GET", "/api/users/:userId/reviews").at(-1)!.search)).toEqual({ page: "2", page_size: "10" });

    // "Atrás" del navegador vuelve a la página 1.
    await router.navigate(-1);
    expect(await screen.findByText("Página 1 de 2")).toBeInTheDocument();
  });

  it("F6: una página inválida en la URL pasa a la 1; una que no existe dice 'Esta página no existe'", async () => {
    const { unmount } = renderWithProviders(`/users/${IDS.userWithReviews}?page=abc&page=2`);
    expect(await screen.findByText("Página 1 de 2")).toBeInTheDocument();
    expect(Object.fromEntries(mockBackend.requests("GET", "/api/users/:userId/reviews")[0].search)).toEqual({ page: "1", page_size: "10" });
    unmount();

    const { user } = renderWithProviders(`/users/${IDS.userWithReviews}?page=9`);
    expect(await screen.findByText("Esta página no existe")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Ir a la página 1" }));
    expect(await screen.findByText("Página 1 de 2")).toBeInTheDocument();
  });

  it("F6: un user_id con formato inválido (400) muestra 'Usuario no encontrado'", async () => {
    renderWithProviders("/users/zzz");
    expect(await screen.findByRole("heading", { level: 1, name: "Usuario no encontrado" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Volver al catálogo" })).toHaveAttribute("href", "/");
    expect(document.title).toBe("Usuario no encontrado · DCIC-Flix26");
  });

  it("F6: un usuario que no está en la lista (404) muestra 'Usuario no encontrado'", async () => {
    renderWithProviders("/users/usr_9999");
    expect(await screen.findByRole("heading", { level: 1, name: "Usuario no encontrado" })).toBeInTheDocument();
    expect(mockBackend.requests("GET", "/api/users/usr_9999/reviews")).toHaveLength(1);
  });

  it("F6: sin reseñas: 'Todavía no hay reseñas de este usuario.'", async () => {
    renderWithProviders(`/users/${IDS.userWithoutReviews}`);
    expect(await screen.findByText("Todavía no hay reseñas de este usuario.")).toBeInTheDocument();
    expect(screen.queryByRole("navigation", { name: /Paginación/ })).not.toBeInTheDocument();
  });

  it("F6: si el backend no responde, se ve el error y 'Reintentar' vuelve a pedir", async () => {
    // El primer pedido y sus 2 reintentos fallan (spec §12).
    mockBackend.failNext("GET", "/api/users/:userId/reviews", { status: 503, code: "dependency_unavailable" }, 3);
    const { user } = renderWithProviders(`/users/${IDS.userWithReviews}`);
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("El servicio no responde en este momento. Probá de nuevo en unos segundos.");
    await user.click(within(alert).getByRole("button", { name: "Reintentar" }));
    const list = await findReviewList();
    expect(within(list).getAllByRole("listitem")).toHaveLength(10);
  });

  it("F6: 'Actualizar' vuelve a pedir la página actual (para ver una reseña recién guardada, F7)", async () => {
    const { user } = renderWithProviders(`/users/${IDS.userWithoutReviews}`);
    expect(await screen.findByText("Todavía no hay reseñas de este usuario.")).toBeInTheDocument();
    mockBackend.addReviews(makeReview({ user_id: IDS.userWithoutReviews, movie_id: IDS.matrix, comment: "Recién guardada" }));
    await user.click(screen.getByRole("button", { name: "Actualizar" }));
    expect(await screen.findByText("Recién guardada")).toBeInTheDocument();
    expect(mockBackend.requests("GET", "/api/users/:userId/reviews")).toHaveLength(2);
  });

  it("F6: si es el usuario activo, se indica", async () => {
    renderWithProviders(`/users/${IDS.userWithReviews}`, { userId: IDS.userWithReviews });
    await screen.findByRole("heading", { level: 1, name: "Isabella Sanchez" });
    expect(within(screen.getByRole("main")).getByText("Usuario activo")).toBeInTheDocument();
  });

  it("T19: la cabecera es un div, no un segundo banner, con iniciales, nombre, cantidad y sin '·'", async () => {
    renderWithProviders(`/users/${IDS.userWithReviews}`);
    const heading = await screen.findByRole("heading", { level: 1, name: "Isabella Sanchez" });
    // Sin `<header>` propio: ya existe el del armazón (un solo landmark `banner`).
    expect(heading.closest("header")).toBeNull();
    const header = heading.parentElement!.parentElement!.parentElement!;
    expect(header.tagName).toBe("DIV");
    expect(within(header).getByText("IS")).toBeInTheDocument();
    await waitFor(() => expect(within(header).getByText("12 reseñas")).toBeInTheDocument());
    expect(header).not.toHaveTextContent("·");
  });

  it("T19: cada reseña lleva la miniatura del poster de su película", async () => {
    renderWithProviders(`/users/${IDS.userWithReviews}`);
    const list = await findReviewList();
    const first = within(list).getAllByRole("listitem")[0];
    await within(first).findByRole("link", { name: "The Godfather" });
    // El enlace del poster es un duplicado oculto: el único enlace accesible es el del título.
    expect(within(first).getAllByRole("link")).toHaveLength(1);
    expect(first.querySelector("img")).toHaveAttribute("src", expect.stringContaining("http"));
  });

  it("F27: con la interfaz en español, el aviso 'Traducido con IA' va arriba de la lista; sin encabezado, 'Se muestra en inglés'", async () => {
    mockBackend.setContentLanguage("es");
    const { unmount } = renderWithProviders(`/users/${IDS.userWithReviews}`);
    const list = await findReviewList();
    const notice = await screen.findByText("Traducido con IA");
    expect(notice.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    unmount();

    mockBackend.setContentLanguage(null);
    renderWithProviders(`/users/${IDS.userWithReviews}`);
    expect(await screen.findByText(/Se muestra en inglés/)).toBeInTheDocument();
  });

  it("B11: con Content-Language 'es, en', el aviso parcial va arriba de la lista", async () => {
    mockBackend.setContentLanguage("es, en");
    renderWithProviders(`/users/${IDS.userWithReviews}`);
    const list = await findReviewList();
    const partial = await screen.findByText("Algunos textos se muestran en inglés: no se pudieron traducir.");
    expect(partial.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.getByText("Traducido con IA")).toBeInTheDocument();
    expect(screen.queryByText(/la traducción no está disponible/)).not.toBeInTheDocument();
  });

  it("L6: paginación y enlaces sin lang", async () => {
    const { user, router } = renderWithProviders(`/users/${IDS.userWithReviews}`);
    const list = await findReviewList();
    const link = await within(list).findByRole("link", { name: "The Godfather" });
    expect(link.getAttribute("href")).toBe(`/movies/${IDS.godfather}`);
    await user.click(screen.getByRole("button", { name: "Siguiente" }));
    await screen.findByText("Página 2 de 2");
    expect(router.state.location.search).toBe("?page=2");
  });

  it("L1: en inglés, la pantalla se ve en inglés y no pide lang", async () => {
    mockBackend.setContentLanguage("es");
    const { user, router } = renderWithProviders(`/users/${IDS.userWithReviews}`, { lang: "en", userId: IDS.userWithReviews });
    expect(await screen.findByRole("heading", { level: 1, name: "Isabella Sanchez" })).toBeInTheDocument();
    const list = await screen.findByRole("list", { name: "Reviews by Isabella Sanchez" });
    await waitFor(() => expect(within(list).getAllByRole("link", { name: "The Godfather" })).toHaveLength(1));
    expect(await screen.findByText("12 reviews")).toBeInTheDocument();
    expect(within(screen.getByRole("main")).getByText("Active user")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: "Reviews" })).toBeInTheDocument();
    expect(screen.getByText("Page 1 of 2")).toBeInTheDocument();
    // El aviso del idioma del contenido solo existe con la interfaz en español.
    expect(screen.queryByText("Translated with AI")).not.toBeInTheDocument();
    expect(document.title).toBe("Reviews by Isabella Sanchez · DCIC-Flix26");
    expect(within(list).getAllByRole("link")[0]).toHaveAttribute("href", `/movies/${IDS.godfather}`);

    await user.click(screen.getByRole("button", { name: "Next" }));
    await screen.findByText("Page 2 of 2");
    expect(router.state.location.search).toBe("?page=2");
    expect(mockBackend.requestsSeen().every((request) => request.langs.length === 0)).toBe(true);
  });

  it("L1: en inglés, 'User not found' y el enlace de vuelta", async () => {
    renderWithProviders("/users/usr_9999", { lang: "en" });
    expect(await screen.findByRole("heading", { level: 1, name: "User not found" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Back to the catalog" })).toHaveAttribute("href", "/");
  });
});
