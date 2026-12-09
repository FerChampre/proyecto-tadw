import { act, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { queryKeys } from "../../api/queryKeys";
import { dirty, findMovie, IDS, makeMovie, makeReview } from "../../test/fixtures";
import { mockBackend } from "../../test/mockBackend";
import { renderWithProviders } from "../../test/render";

/** Ficha de película y reseñas de la comunidad (spec §8), por el árbol de rutas real. */

/** Textos del aviso del idioma del contenido (cambio 01 §4.3). */
const TRANSLATED = "Traducido con IA";
const UNTRANSLATED = "Se muestra en inglés: la traducción no está disponible en este momento.";
const PARTIAL = "Algunos textos se muestran en inglés: no se pudieron traducir.";

/** El valor (`<dd>`) de un dato de la ficha, buscado por su etiqueta (`<dt>`). */
function fact(label: string): HTMLElement {
  const term = screen.getByText(label, { selector: "dt" });
  return term.nextElementSibling as HTMLElement;
}
const queryFact = (label: string) => screen.queryByText(label, { selector: "dt" });
const reviewsSection = () => screen.getByRole("region", { name: "Reseñas de la comunidad" });
const findReviewList = async () => within(await screen.findByRole("region", { name: "Reseñas de la comunidad" })).findByRole("list", { name: "Reseñas" });
const reviewItems = () => within(within(reviewsSection()).getByRole("list", { name: "Reseñas" })).getAllByRole("listitem");
const reviewRequests = () => mockBackend.requests("GET", "/api/movies/:movieId/reviews");

async function openMovie(movieId: string, options: Parameters<typeof renderWithProviders>[1] = {}) {
  const result = renderWithProviders(`/movies/${movieId}`, options);
  await screen.findByRole("heading", { level: 1 });
  return result;
}

describe("ficha de película (spec §8)", () => {
  it("D1: abrir una película desde el catálogo muestra todos los campos que no son null y la primera página de reseñas", async () => {
    const { user, router } = renderWithProviders("/");
    const catalog = await screen.findByRole("list", { name: "Catálogo" });
    await user.click(await within(catalog).findByRole("link", { name: "The Matrix" }));
    expect(router.state.location.pathname).toBe(`/movies/${IDS.matrix}`);
    expect(await screen.findByRole("heading", { level: 1, name: "The Matrix" })).toBeInTheDocument();
    expect(document.title).toBe("The Matrix · DCIC-Flix26");

    const movie = findMovie(IDS.matrix);
    expect(screen.getByRole("img", { name: "The Matrix" })).toHaveAttribute("src", movie.poster);
    expect(fact("Año")).toHaveTextContent("1999");
    expect(fact("Duración")).toHaveTextContent("2 h 16 min");
    expect(fact("Clasificación")).toHaveTextContent("R");
    expect(fact("Estreno")).toHaveTextContent("31 de marzo de 1999");
    expect(within(fact("Géneros")).getAllByRole("link").map((link) => link.textContent)).toEqual(["Action", "Sci-Fi"]);
    expect(fact("Rating de IMDb")).toHaveTextContent("8,7/10");
    expect(fact("Rating de IMDb")).toHaveTextContent("1.080.566 votos");
    expect(fact("Dirección")).toHaveTextContent("Andy Wachowski, Lana Wachowski");
    expect(fact("Guion")).toHaveTextContent("Andy Wachowski, Lana Wachowski");
    expect(fact("Reparto")).toHaveTextContent("Keanu Reeves, Laurence Fishburne, Carrie-Anne Moss, Hugo Weaving");
    expect(fact("Países")).toHaveTextContent("USA, Australia");
    expect(fact("Idiomas")).toHaveTextContent("English");
    expect(screen.getByText(movie.plot!)).toBeInTheDocument();
    expect(screen.queryByText("Serie")).not.toBeInTheDocument();
    // El título va en la voz de cartelera, sobre el `Billboard` con el poster (cambio 01 §5.5).
    expect(screen.getByRole("heading", { level: 1 })).toHaveClass("cartelera", "text-4xl", "sm:text-5xl", "xl:text-7xl");
    expect(screen.getByTestId("billboard")).toContainElement(screen.getByRole("heading", { level: 1 }));
    // Guion, países, idiomas y estreno van en "Detalles", al final.
    const details = screen.getByRole("region", { name: "Detalles" });
    for (const label of ["Guion", "Países", "Idiomas", "Estreno"]) expect(within(details).getByText(label, { selector: "dt" }), label).toBeInTheDocument();
    expect(within(screen.getByTestId("billboard")).queryByText("Guion", { selector: "dt" })).not.toBeInTheDocument();
    // Sin puntos medios entre los datos (spec §5.4).
    expect(screen.getByTestId("billboard")).not.toHaveTextContent("·");

    const list = await findReviewList();
    expect(within(list).getAllByRole("listitem")).toHaveLength(10);
    expect(within(reviewsSection()).getByText("25 reseñas")).toBeInTheDocument();
    expect(within(reviewsSection()).getByText("Página 1 de 3")).toBeInTheDocument();
    expect(reviewRequests().at(-1)!.search.toString()).toBe("page=1&page_size=10");
  });

  it("D1: los géneros llevan al catálogo filtrado por ese género", async () => {
    const { user, router } = await openMovie(IDS.matrix);
    await user.click(within(fact("Géneros")).getByRole("link", { name: "Sci-Fi" }));
    expect(router.state.location.pathname).toBe("/");
    expect(router.state.location.search).toBe("?genre=Sci-Fi");
  });

  it("D2: un ID con formato inválido o inexistente muestra 'Película no encontrada', sin reintentar", async () => {
    for (const movieId of ["zzz", "ffffffffffffffffffffffff"]) {
      const { unmount, user, router } = renderWithProviders(`/movies/${movieId}`);
      expect(await screen.findByRole("heading", { level: 1, name: "Película no encontrada" })).toBeInTheDocument();
      expect(document.title).toBe("Película no encontrada · DCIC-Flix26");
      await user.click(screen.getByRole("link", { name: "Volver al catálogo" }));
      expect(router.state.location.pathname).toBe("/");
      unmount();
    }
    expect(mockBackend.requests("GET", "/api/movies/:movieId")).toHaveLength(2);
    expect(reviewRequests()).toHaveLength(0);
    expect(mockBackend.requests("GET", "/api/movies/:movieId/similar")).toHaveLength(0);
  });

  it("si la ficha no responde (después de los reintentos), un error con 'Reintentar'", async () => {
    mockBackend.failNext("GET", "/api/movies/:movieId", { status: 503, code: "dependency_unavailable" }, 3);
    const { user } = renderWithProviders(`/movies/${IDS.matrix}`);
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("No pudimos cargar la película.");
    await user.click(within(alert).getByRole("button", { name: "Reintentar" }));
    expect(await screen.findByRole("heading", { level: 1, name: "The Matrix" })).toBeInTheDocument();
  });

  it("D3: con fullplot distinto de plot se ve plot y el botón 'Leer sinopsis completa'", async () => {
    const movie = findMovie(IDS.godfather);
    const { user } = await openMovie(IDS.godfather);
    expect(screen.getByText(movie.plot!)).toBeInTheDocument();
    expect(screen.queryByText(movie.fullplot!)).not.toBeInTheDocument();
    const toggle = screen.getByRole("button", { name: "Leer sinopsis completa" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    await user.click(toggle);
    expect(screen.getByText(movie.fullplot!)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Mostrar menos" })).toHaveAttribute("aria-expanded", "true");
  });

  it("D3: con fullplot igual a plot (o null) no hay botón", async () => {
    await openMovie(IDS.armitage);
    expect(screen.getByText(findMovie(IDS.armitage).plot!)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Leer sinopsis completa" })).not.toBeInTheDocument();
  });

  it("D4: runtime null, rated null y cast [] no aparecen; el resto de la ficha se ve normal", async () => {
    const movie = makeMovie({ title: "Sin algunos datos", runtime: null, rated: null, cast: [] });
    mockBackend.addMovies(movie);
    await openMovie(movie.id);
    expect(screen.getByRole("heading", { level: 1, name: "Sin algunos datos" })).toBeInTheDocument();
    for (const label of ["Duración", "Clasificación", "Reparto"]) expect(queryFact(label), label).not.toBeInTheDocument();
    expect(fact("Año")).toHaveTextContent("2001");
    expect(fact("Estreno")).toHaveTextContent("4 de mayo de 2001");
    expect(fact("Dirección")).toHaveTextContent("Directora");
    expect(fact("Guion")).toHaveTextContent("Guionista");
    expect(fact("Países")).toHaveTextContent("Argentina");
    expect(fact("Idiomas")).toHaveTextContent("Spanish");
    expect(fact("Rating de IMDb")).toHaveTextContent("7,1/10");
    expect(screen.getByText("Una sinopsis de prueba.")).toBeInTheDocument();
  });

  it("D4: una ficha con solo id y título no se rompe: poster genérico y 'Sin sinopsis'", async () => {
    const movie = dirty.movie({ title: "Película sucia" });
    mockBackend.addMovies(movie);
    await openMovie(movie.id);
    expect(screen.getByRole("heading", { level: 1, name: "Película sucia" })).toBeInTheDocument();
    expect(screen.getByTestId("poster-fallback")).toHaveAccessibleName("Película sucia");
    expect(screen.getByText("Sin sinopsis")).toBeInTheDocument();
    for (const label of ["Año", "Duración", "Clasificación", "Estreno", "Géneros", "Rating de IMDb", "Dirección", "Guion", "Reparto", "Países", "Idiomas"]) {
      expect(queryFact(label), label).not.toBeInTheDocument();
    }
  });

  it("una serie lleva la etiqueta 'Serie'", async () => {
    await openMovie(IDS.bandOfBrothers);
    expect(screen.getByText("Serie")).toBeInTheDocument();
  });

  it("D8: released se muestra en UTC: '1 de octubre de 2002'", async () => {
    await openMovie(IDS.armitage);
    expect(fact("Estreno")).toHaveTextContent("1 de octubre de 2002");
  });
});

describe("reseñas de la comunidad (spec §8)", () => {
  it("D5: una reseña con rating, comment y date null muestra 'Sin nota', 'Sin comentario' y 'Sin fecha'", async () => {
    const movie = makeMovie();
    mockBackend.addMovies(movie);
    mockBackend.setReviews([dirty.review({ movie_id: movie.id })]);
    await openMovie(movie.id);
    await findReviewList();
    const [item] = reviewItems();
    expect(within(item!).getByText("Sin nota")).toBeInTheDocument();
    expect(within(item!).getByText("Sin comentario")).toBeInTheDocument();
    expect(within(item!).getByText("Sin fecha")).toBeInTheDocument();
    expect(within(reviewsSection()).getByText("1 reseña")).toBeInTheDocument();
  });

  it("D6: una reseña con rating_source llm muestra 'Nota inferida por IA'", async () => {
    const movie = makeMovie();
    mockBackend.addMovies(movie);
    mockBackend.setReviews([makeReview({ movie_id: movie.id, rating_source: "llm", rating: 3 }), makeReview({ movie_id: movie.id, user_id: "usr_0042", user_name: "Isabella Sanchez" })]);
    await openMovie(movie.id);
    await findReviewList();
    expect(within(reviewsSection()).getAllByText("Nota inferida por IA")).toHaveLength(1);
  });

  it("D7: con 25 reseñas hay 3 páginas de 10, y 'Siguiente' muestra las siguientes", async () => {
    const { user } = await openMovie(IDS.matrix);
    await findReviewList();
    const firstPage = reviewItems().map((item) => item.textContent);
    expect(firstPage).toHaveLength(10);
    await user.click(within(reviewsSection()).getByRole("button", { name: "Siguiente" }));
    expect(within(reviewsSection()).getByText("Página 2 de 3")).toBeInTheDocument();
    await waitFor(() => expect(reviewRequests().at(-1)!.search.toString()).toBe("page=2&page_size=10"));
    await waitFor(() => expect(reviewItems().map((item) => item.textContent)).not.toEqual(firstPage));
    expect(reviewItems()).toHaveLength(10);
    expect(screen.getByRole("heading", { level: 2, name: "Reseñas de la comunidad" })).toHaveFocus();

    await user.click(within(reviewsSection()).getByRole("button", { name: "Siguiente" }));
    await waitFor(() => expect(reviewItems()).toHaveLength(5));
    expect(within(reviewsSection()).getByText("Página 3 de 3")).toBeInTheDocument();
    expect(within(reviewsSection()).getByRole("button", { name: "Siguiente" })).toBeDisabled();
  });

  it("el nombre enlaza a la página del usuario solo si está en la lista de usuarios", async () => {
    const movie = makeMovie();
    mockBackend.addMovies(movie);
    mockBackend.setReviews([
      makeReview({ movie_id: movie.id, user_id: "usr_0042", user_name: "Isabella Sanchez", date: "2026-11-02T10:00:00Z" }),
      dirty.anonymousReview({ movie_id: movie.id, date: "2026-11-01T10:00:00Z" }),
    ]);
    await openMovie(movie.id);
    await findReviewList();
    expect(await within(reviewsSection()).findByRole("link", { name: "Isabella Sanchez" })).toHaveAttribute("href", "/users/usr_0042");
    expect(within(reviewsSection()).getByText("Anonymous")).not.toHaveAttribute("href");
    expect(within(reviewsSection()).queryByRole("link", { name: "Anonymous" })).not.toBeInTheDocument();
  });

  it("sin reseñas: 'Todavía no hay reseñas de esta película.'", async () => {
    const movie = makeMovie();
    mockBackend.addMovies(movie);
    await openMovie(movie.id);
    expect(await within(reviewsSection()).findByText("Todavía no hay reseñas de esta película.")).toBeInTheDocument();
    expect(within(reviewsSection()).queryByRole("navigation")).not.toBeInTheDocument();
  });

  it("F7: 'Actualizar' vuelve a pedir la página actual", async () => {
    const movie = makeMovie();
    mockBackend.addMovies(movie);
    mockBackend.setReviews([makeReview({ movie_id: movie.id, comment: "La primera." })]);
    const { user } = await openMovie(movie.id);
    await findReviewList();
    mockBackend.addReviews(makeReview({ movie_id: movie.id, user_id: "usr_0042", user_name: "Isabella Sanchez", comment: "Una nueva.", date: "2026-12-01T12:00:00Z" }));
    expect(within(reviewsSection()).queryByText("Una nueva.")).not.toBeInTheDocument();
    await user.click(within(reviewsSection()).getByRole("button", { name: "Actualizar" }));
    expect(await within(reviewsSection()).findByText("Una nueva.")).toBeInTheDocument();
    expect(within(reviewsSection()).getByText("2 reseñas")).toBeInTheDocument();
    expect(reviewRequests()).toHaveLength(2);
  });

  it("si las reseñas no responden, un error con 'Reintentar'", async () => {
    mockBackend.failNext("GET", "/api/movies/:movieId/reviews", { status: 500, code: "internal_error" }, 1);
    const { user } = await openMovie(IDS.matrix);
    const alert = await within(reviewsSection()).findByRole("alert");
    expect(alert).toHaveTextContent("No pudimos cargar las reseñas.");
    await user.click(within(alert).getByRole("button", { name: "Reintentar" }));
    await findReviewList();
    expect(reviewItems()).toHaveLength(10);
  });
});

describe("cabecera de la ficha (cambio 01 §5.5)", () => {
  it("V8: una película con poster null tiene la cabecera lisa, con el poster genérico y sin imagen rota", async () => {
    const movie = makeMovie({ title: "Sin poster", poster: null });
    mockBackend.addMovies(movie);
    await openMovie(movie.id);
    const billboard = screen.getByTestId("billboard");
    expect(billboard).toHaveAttribute("data-glow", "none");
    expect(billboard).toHaveClass("bg-butaca");
    expect(billboard.querySelector("img")).toBeNull();
    expect(screen.queryByTestId("billboard-glow")).not.toBeInTheDocument();
    expect(within(billboard).getByTestId("poster-fallback")).toHaveAccessibleName("Sin poster");
    expect(within(billboard).getByRole("heading", { level: 1, name: "Sin poster" })).toBeInTheDocument();
  });

  it("con poster, la cabecera lleva el poster nítido y un resplandor decorativo", async () => {
    await openMovie(IDS.matrix);
    const billboard = screen.getByTestId("billboard");
    expect(within(billboard).getByRole("img", { name: "The Matrix" })).toHaveAttribute("src", findMovie(IDS.matrix).poster);
    expect(screen.getByTestId("billboard-glow")).toHaveAttribute("aria-hidden", "true");
  });

  it("I7: con plot vacío y fullplot presente se muestra fullplot; sin ninguno, 'Sin sinopsis'", async () => {
    const withFull = makeMovie({ plot: "", fullplot: "Solo la sinopsis completa." });
    const withNone = makeMovie({ plot: null, fullplot: null });
    mockBackend.addMovies(withFull, withNone);
    const first = await openMovie(withFull.id);
    expect(screen.getByText("Solo la sinopsis completa.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Leer sinopsis completa" })).not.toBeInTheDocument();
    first.unmount();
    await openMovie(withNone.id);
    expect(screen.getByText("Sin sinopsis")).toBeInTheDocument();
    // Sin sinopsis no hay nada que avisar del idioma.
    expect(screen.queryByText(UNTRANSLATED)).not.toBeInTheDocument();
  });

  it("L6: los géneros muestran la etiqueta de la lista y filtran por el valor, sin lang", async () => {
    mockBackend.setGenresShape("pairs");
    const { user, router } = renderWithProviders(`/movies/${IDS.matrix}`);
    const link = await within(await screen.findByRole("heading", { level: 1 }).then(() => fact("Géneros"))).findByRole("link", { name: "Ciencia ficción" });
    expect(link).toHaveAttribute("href", "/?genre=Sci-Fi");
    await user.click(link);
    expect(router.state.location.pathname).toBe("/");
    expect(router.state.location.search).toBe("?genre=Sci-Fi");
  });

  it("L6: todos los enlaces de la ficha (géneros, autores, similares) no llevan lang", async () => {
    mockBackend.setReviews([makeReview({ movie_id: IDS.matrix, user_id: "usr_0042", user_name: "Isabella Sanchez" })]);
    renderWithProviders(`/movies/${IDS.matrix}`);
    await findReviewList();
    await within(await screen.findByRole("region", { name: "Más como esta" })).findByRole("list", { name: "Más como esta" });
    await within(reviewsSection()).findByRole("link", { name: "Isabella Sanchez" });
    const links = within(document.getElementById("contenido")!).getAllByRole("link");
    expect(links.length).toBeGreaterThan(4);
    for (const link of links) {
      const href = link.getAttribute("href")!;
      expect(href, href).not.toContain("lang");
    }
  });

  it("el nombre del autor tiene sus iniciales, y una reseña anónima, un signo de pregunta", async () => {
    const movie = makeMovie();
    mockBackend.addMovies(movie);
    mockBackend.setReviews([
      makeReview({ movie_id: movie.id, user_id: "usr_0042", user_name: "Isabella Sanchez", date: "2026-11-02T10:00:00Z" }),
      makeReview({ movie_id: movie.id, user_id: null, user_name: null, date: "2026-11-01T10:00:00Z" }),
    ]);
    await openMovie(movie.id);
    await findReviewList();
    const [named, anonymous] = reviewItems();
    expect(within(named!).getByText("IS")).toBeInTheDocument();
    expect(within(anonymous!).getByText("?")).toBeInTheDocument();
    expect(within(anonymous!).getByText("Usuario anónimo")).toBeInTheDocument();
  });
});

describe("'Calificar' y el foco en el formulario (V5)", () => {
  const star = (n: number) => screen.getByRole("radio", { name: n === 1 ? "1 estrella" : `${n} estrellas` });

  it("el botón 'Calificar' lleva el foco al grupo de estrellas y desplaza el formulario a la vista", async () => {
    const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
    const { user } = await openMovie(IDS.matrix, { userId: "usr_0042" });
    await waitFor(() => expect(screen.getByRole("textbox", { name: "Comentario" })).toBeEnabled());
    scroll.mockClear();
    await user.click(screen.getByRole("button", { name: "Calificar" }));
    expect(star(1)).toHaveFocus();
    expect(scroll).toHaveBeenCalled();
    expect(scroll.mock.contexts.at(-1)).toContainElement(screen.getByRole("region", { name: "Tu reseña" }));
    scroll.mockRestore();
  });

  it("si ya hay una nota elegida, el foco va a esa opción", async () => {
    const { user } = await openMovie(IDS.matrix, { userId: "usr_0042" });
    await waitFor(() => expect(screen.getByRole("textbox", { name: "Comentario" })).toBeEnabled());
    await user.click(star(4));
    await user.click(screen.getByRole("button", { name: "Calificar" }));
    expect(star(4)).toHaveFocus();
  });

  it("V5: al abrir la ficha con state.focusReview, el foco queda en el grupo de estrellas y se desplaza a la vista", async () => {
    const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
    const { router } = renderWithProviders("/", { userId: "usr_0042" });
    // "Calificar" en la destacada del inicio navega así (T17).
    await act(() => router.navigate(`/movies/${IDS.matrix}`, { state: { focusReview: true } }));
    await screen.findByRole("heading", { level: 1, name: "The Matrix" });
    await waitFor(() => expect(star(1)).toHaveFocus());
    expect(screen.getByRole("radio", { name: "1 estrella" })).toBeEnabled();
    expect(scroll.mock.contexts.some((element) => (element as Element).contains(screen.getByRole("region", { name: "Tu reseña" })))).toBe(true);
    scroll.mockRestore();
  });

  it("V5: sin state.focusReview el foco no se mueve al formulario", async () => {
    const { router } = renderWithProviders("/", { userId: "usr_0042" });
    await act(() => router.navigate(`/movies/${IDS.matrix}`));
    await screen.findByRole("heading", { level: 1, name: "The Matrix" });
    await waitFor(() => expect(screen.getByRole("textbox", { name: "Comentario" })).toBeEnabled());
    expect(document.activeElement?.closest("form")).toBeNull();
  });

  it("V5: sin usuario elegido, el foco va a 'Elegir usuario' del formulario", async () => {
    const { router } = renderWithProviders("/", { userId: null });
    await act(() => router.navigate(`/movies/${IDS.matrix}`, { state: { focusReview: true } }));
    const form = await screen.findByRole("region", { name: "Tu reseña" });
    await waitFor(() => expect(within(form).getByRole("button", { name: "Elegir usuario" })).toHaveFocus());
  });
});

describe("idioma de la ficha (cambio 01 §3.2, §4)", () => {
  const switchTo = (name: "English" | "Español") => within(screen.getByRole("group", { name: /^(Language|Idioma)$/ })).getByRole("button", { name });

  it("L4: en la página 2 de reseñas, con media reseña escrita, cambiar a español conserva la página y lo escrito", async () => {
    const { user, router } = renderWithProviders(`/movies/${IDS.matrix}`, { lang: "en", userId: "usr_0042" });
    await screen.findByRole("heading", { level: 1, name: "The Matrix" });
    const reviews = await screen.findByRole("region", { name: "Community reviews" });
    await within(reviews).findByRole("list", { name: "Reviews" });
    await user.click(within(reviews).getByRole("button", { name: "Next" }));
    await within(reviews).findByText("Page 2 of 3");
    await waitFor(() => expect(mockBackend.requests("GET", "/api/movies/:movieId/reviews").at(-1)!.search.get("page")).toBe("2"));
    const comment = await screen.findByRole("textbox", { name: "Comment" });
    await waitFor(() => expect(comment).toBeEnabled());
    await user.click(comment);
    await user.paste("Una reseña a medio escribir");

    await user.click(switchTo("Español"));

    expect(router.state.location.pathname).toBe(`/movies/${IDS.matrix}`);
    expect(router.state.location.search).toBe("");
    expect(await screen.findByRole("region", { name: "Reseñas de la comunidad" })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Comentario" })).toBe(comment);
    expect(comment).toHaveValue("Una reseña a medio escribir");
    await within(reviewsSection()).findByText("Página 2 de 3");
    // La misma página de reseñas, pedida en español.
    await waitFor(() => {
      const last = reviewRequests().at(-1)!;
      expect(last.search.get("page")).toBe("2");
      expect(last.langs).toEqual(["es"]);
    });
    expect(within(reviewsSection()).getByRole("button", { name: "Anterior" })).toBeEnabled();
  });

  it("B3: en una ficha en inglés, cambiar a español pide la ficha y las reseñas con la cookie lang=es; al volver, el inglés sale de la caché", async () => {
    const { user, queryClient } = renderWithProviders(`/movies/${IDS.matrix}`, { lang: "en" });
    await screen.findByRole("heading", { level: 1, name: "The Matrix" });
    const reviews = await screen.findByRole("region", { name: "Community reviews" });
    await within(reviews).findByRole("list", { name: "Reviews" });
    const movieRequests = () => mockBackend.requests("GET", "/api/movies/:movieId").filter((request) => request.path === `/api/movies/${IDS.matrix}`);
    expect(movieRequests().map((request) => request.langs)).toEqual([[]]);

    await user.click(switchTo("Español"));
    await screen.findByRole("region", { name: "Reseñas de la comunidad" });
    await within(reviewsSection()).findByText("25 reseñas");
    await waitFor(() => expect(movieRequests().map((request) => request.langs)).toEqual([[], ["es"]]));
    expect(reviewRequests().map((request) => request.langs)).toEqual([[], ["es"]]);
    expect(queryClient.getQueryData(queryKeys.movie(IDS.matrix, "en"))).toBeDefined();
    expect(queryClient.getQueryData(queryKeys.movie(IDS.matrix, "es"))).toBeDefined();

    await user.click(switchTo("English"));
    // Los datos en inglés ya estaban: se ven enseguida y no se vuelven a pedir.
    expect(await screen.findByRole("region", { name: "Community reviews" })).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Community reviews" })).getByRole("list", { name: "Reviews" })).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Community reviews" })).getByText("25 reviews")).toBeInTheDocument();
    expect(movieRequests()).toHaveLength(2);
    expect(reviewRequests()).toHaveLength(2);
  });

  it("B4: en español contra el backend actual (sin Content-Language), sinopsis y reseñas dicen que se ven en inglés", async () => {
    mockBackend.setContentLanguage(null);
    await openMovie(IDS.matrix);
    await findReviewList();
    const synopsis = screen.getByRole("region", { name: "Sinopsis" });
    expect(within(synopsis).getByText(UNTRANSLATED)).toBeInTheDocument();
    expect(within(synopsis).getByText(findMovie(IDS.matrix).plot!)).toBeInTheDocument();
    expect(within(reviewsSection()).getByText(UNTRANSLATED)).toBeInTheDocument();
    expect(screen.queryByText(TRANSLATED)).not.toBeInTheDocument();
    // No es un error: nada bloquea la ficha.
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("B5: con Content-Language es, sinopsis y reseñas se ven como vienen, con 'Traducido con IA'", async () => {
    mockBackend.setContentLanguage("es");
    await openMovie(IDS.matrix);
    await findReviewList();
    expect(within(screen.getByRole("region", { name: "Sinopsis" })).getByText(TRANSLATED)).toBeInTheDocument();
    expect(within(reviewsSection()).getByText(TRANSLATED)).toBeInTheDocument();
    expect(screen.queryByText(UNTRANSLATED)).not.toBeInTheDocument();
  });

  it("B5: cada respuesta lleva su aviso (ficha traducida y reseñas en inglés)", async () => {
    mockBackend.setContentLanguage({ movie: "es", reviews: "en" });
    await openMovie(IDS.matrix);
    await findReviewList();
    expect(within(screen.getByRole("region", { name: "Sinopsis" })).getByText(TRANSLATED)).toBeInTheDocument();
    expect(within(reviewsSection()).getByText(UNTRANSLATED)).toBeInTheDocument();
  });

  it("B11: con Content-Language 'es, en', cada sección dice que está traducida con IA y que algunos textos quedaron en inglés", async () => {
    mockBackend.setContentLanguage("es, en");
    await openMovie(IDS.matrix);
    await findReviewList();
    for (const section of [screen.getByRole("region", { name: "Sinopsis" }), reviewsSection()]) {
      expect(within(section).getByText(TRANSLATED)).toBeInTheDocument();
      expect(within(section).getByText(PARTIAL)).toBeInTheDocument();
      expect(within(section).queryByText(UNTRANSLATED)).not.toBeInTheDocument();
    }
    // No es un error: nada bloquea la ficha.
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("B11: cada respuesta lleva su aviso (sinopsis entera y reseñas en parte) y una región como es-AR cuenta como español", async () => {
    mockBackend.setContentLanguage({ movie: "es-AR", reviews: "en, es" });
    await openMovie(IDS.matrix);
    await findReviewList();
    const synopsis = screen.getByRole("region", { name: "Sinopsis" });
    expect(within(synopsis).getByText(TRANSLATED)).toBeInTheDocument();
    expect(within(synopsis).queryByText(PARTIAL)).not.toBeInTheDocument();
    expect(within(reviewsSection()).getByText(PARTIAL)).toBeInTheDocument();
  });

  it("en inglés no hay aviso de idioma, aunque el backend responda Content-Language", async () => {
    mockBackend.setContentLanguage("es");
    renderWithProviders(`/movies/${IDS.matrix}`, { lang: "en" });
    await screen.findByRole("heading", { level: 1, name: "The Matrix" });
    await within(await screen.findByRole("region", { name: "Community reviews" })).findByRole("list", { name: "Reviews" });
    expect(screen.queryByText(TRANSLATED)).not.toBeInTheDocument();
    expect(screen.queryByText(UNTRANSLATED)).not.toBeInTheDocument();
    expect(screen.queryByText(PARTIAL)).not.toBeInTheDocument();
  });

  it("mientras se ve el contenido del idioma anterior no se anuncia el idioma de lo que está por cambiar", async () => {
    mockBackend.setContentLanguage("es");
    const { user } = renderWithProviders(`/movies/${IDS.matrix}`, { lang: "en" });
    await screen.findByRole("heading", { level: 1, name: "The Matrix" });
    await within(await screen.findByRole("region", { name: "Community reviews" })).findByRole("list", { name: "Reviews" });
    const releaseMovie = mockBackend.pause("GET", `/api/movies/${IDS.matrix}`);
    await user.click(switchTo("Español"));
    // La ficha en inglés sigue en pantalla, atenuada, sin aviso.
    expect(screen.getByRole("heading", { level: 1, name: "The Matrix" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Sinopsis" })).toHaveAttribute("aria-busy", "true");
    expect(within(screen.getByRole("region", { name: "Sinopsis" })).queryByText(TRANSLATED)).not.toBeInTheDocument();
    releaseMovie();
    expect(await within(screen.getByRole("region", { name: "Sinopsis" })).findByText(TRANSLATED)).toBeInTheDocument();
  });
});

describe("ficha en inglés (cambio 01 §3)", () => {
  it("la ficha, las reseñas y los detalles se ven en inglés, con el formato de en-US", async () => {
    const movie = makeMovie({ title: "A Series", type: "series", runtime: 90, released: "2002-10-01T00:00:00Z", imdb: { id: 1, rating: 6.5, votes: 14245 } });
    mockBackend.addMovies(movie);
    mockBackend.setReviews([makeReview({ movie_id: movie.id, rating_source: "llm", rating: 3 }), dirty.review({ movie_id: movie.id })]);
    renderWithProviders(`/movies/${movie.id}`, { lang: "en" });
    expect(await screen.findByRole("heading", { level: 1, name: "A Series" })).toBeInTheDocument();
    expect(document.documentElement.lang).toBe("en");
    expect(fact("Year")).toHaveTextContent("2001");
    expect(fact("Runtime")).toHaveTextContent("1h 30m");
    expect(fact("Rated")).toHaveTextContent("PG-13");
    expect(screen.getByText("Series")).toBeInTheDocument();
    expect(fact("IMDb rating")).toHaveTextContent("6.5/10");
    expect(fact("IMDb rating")).toHaveTextContent("14,245 IMDb votes");
    expect(fact("Genres")).toBeInTheDocument();
    expect(fact("Directed by")).toHaveTextContent("Directora");
    expect(fact("Cast")).toHaveTextContent("Actriz Uno, Actor Dos");
    expect(screen.getByRole("button", { name: "Rate it" })).toBeInTheDocument();
    const details = screen.getByRole("region", { name: "Details" });
    expect(within(details).getByText("Writers", { selector: "dt" })).toBeInTheDocument();
    expect(within(details).getByText("Countries", { selector: "dt" })).toBeInTheDocument();
    expect(within(details).getByText("Languages", { selector: "dt" })).toBeInTheDocument();
    expect(within(details).getByText("October 1, 2002", { selector: "dd" })).toBeInTheDocument();

    const reviews = await screen.findByRole("region", { name: "Community reviews" });
    const list = await within(reviews).findByRole("list", { name: "Reviews" });
    expect(within(reviews).getByText("2 reviews")).toBeInTheDocument();
    expect(within(list).getByText("Rating inferred by AI")).toBeInTheDocument();
    expect(within(list).getByText("No rating")).toBeInTheDocument();
    expect(within(list).getByText("No comment")).toBeInTheDocument();
    expect(within(list).getByText("No date")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "More like this" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Your review" })).toBeInTheDocument();
    // Sin textos en español, sin puntos medios ni flechas en los botones (reglas de redacción del inglés).
    expect(screen.queryByText(/Reseñas|Detalles|Calificar|Sinopsis/)).not.toBeInTheDocument();
    expect(document.getElementById("contenido")).not.toHaveTextContent("→");
  });

  it("D3 en inglés: 'Read full synopsis' y 'Show less'", async () => {
    const movie = findMovie(IDS.godfather);
    const { user } = renderWithProviders(`/movies/${IDS.godfather}`, { lang: "en" });
    await screen.findByRole("heading", { level: 1 });
    await user.click(screen.getByRole("button", { name: "Read full synopsis" }));
    expect(screen.getByText(movie.fullplot!)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Show less" })).toBeInTheDocument();
  });

  it("D8 en inglés: released se muestra en UTC, 'October 1, 2002'", async () => {
    renderWithProviders(`/movies/${IDS.armitage}`, { lang: "en" });
    await screen.findByRole("heading", { level: 1 });
    expect(fact("Released")).toHaveTextContent("October 1, 2002");
  });

  it("D2 en inglés: 'Movie not found', con el enlace al catálogo sin lang", async () => {
    renderWithProviders("/movies/zzz", { lang: "en" });
    expect(await screen.findByRole("heading", { level: 1, name: "Movie not found" })).toBeInTheDocument();
    expect(document.title).toBe("Movie not found · DCIC-Flix26");
    expect(screen.getByRole("link", { name: "Back to the catalog" })).toHaveAttribute("href", "/");
  });
});
