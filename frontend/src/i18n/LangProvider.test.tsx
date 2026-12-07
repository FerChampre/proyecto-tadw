import { act, screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { useGenreLabel, useGenres, useMovie } from "../api/queries";
import { queryKeys } from "../api/queryKeys";
import { IDS } from "../test/fixtures";
import { mockBackend } from "../test/mockBackend";
import { renderWithProviders } from "../test/render";
import { useFormat } from "./format";
import { writeLangCookie } from "./lang";
import { useLang } from "./LangProvider";

/** Idioma de la interfaz derivado de la cookie `lang` (cambio 01, spec §3.1, plan §4.2). */

function LangProbe() {
  const lang = useLang();
  const { locale, formatRuntime } = useFormat();
  return (
    <p data-testid="probe">
      {lang} {locale} {formatRuntime(90)}
    </p>
  );
}

describe("LangProvider", () => {
  it("L1: sin lang la interfaz está en inglés y <html lang> vale 'en'", async () => {
    renderWithProviders(<LangProbe />, { lang: "en" });
    expect(screen.getByTestId("probe")).toHaveTextContent("en en-US 1h 30m");
    await waitFor(() => expect(document.documentElement.lang).toBe("en"));
  });

  it("L2: con la cookie lang=es está en español y <html lang> vale 'es'", async () => {
    renderWithProviders(<LangProbe />);
    expect(screen.getByTestId("probe")).toHaveTextContent("es es-AR 1 h 30 min");
    await waitFor(() => expect(document.documentElement.lang).toBe("es"));
  });

  it("L7: un lang en la URL se ignora (lang=es sin cookie sigue en inglés; lang=en con cookie sigue en español)", () => {
    for (const route of ["/movies/1?lang=es", "/?lang=es&lang=en"]) {
      const { unmount } = renderWithProviders(<LangProbe />, { route, lang: "en" });
      expect(screen.getByTestId("probe")).toHaveTextContent("en en-US");
      unmount();
    }
    renderWithProviders(<LangProbe />, { route: "/?lang=en" });
    expect(screen.getByTestId("probe")).toHaveTextContent("es es-AR");
  });

  it("L15: con la cookie lang=fr está en inglés", () => {
    document.cookie = "lang=fr; Path=/";
    renderWithProviders(<LangProbe />, { lang: null });
    expect(screen.getByTestId("probe")).toHaveTextContent("en en-US");
  });

  it("cambia cuando se escribe la cookie, sin navegar, y actualiza <html lang>", async () => {
    const { router } = renderWithProviders(<LangProbe />, { lang: "en", route: "/?q=x" });
    expect(screen.getByTestId("probe")).toHaveTextContent("en en-US");
    act(() => writeLangCookie("es"));
    expect(screen.getByTestId("probe")).toHaveTextContent("es es-AR");
    await waitFor(() => expect(document.documentElement.lang).toBe("es"));
    act(() => writeLangCookie("en"));
    expect(screen.getByTestId("probe")).toHaveTextContent("en en-US");
    await waitFor(() => expect(document.documentElement.lang).toBe("en"));
    expect(router.state.location.search).toBe("?q=x");
  });

  it("L16: escribir la cookie desde otra pestaña y recuperar el foco o la visibilidad cambia el idioma", async () => {
    renderWithProviders(<LangProbe />, { lang: "en" });
    expect(screen.getByTestId("probe")).toHaveTextContent("en en-US");
    // Otra pestaña escribe la cookie directamente: esta no se entera hasta que vuelve a primer plano.
    document.cookie = "lang=es; Path=/";
    expect(screen.getByTestId("probe")).toHaveTextContent("en en-US");
    act(() => {
      document.dispatchEvent(new Event("visibilitychange"));
    });
    expect(screen.getByTestId("probe")).toHaveTextContent("es es-AR");
    await waitFor(() => expect(document.documentElement.lang).toBe("es"));

    document.cookie = "lang=; Path=/; Max-Age=0";
    act(() => {
      window.dispatchEvent(new Event("focus"));
    });
    expect(screen.getByTestId("probe")).toHaveTextContent("en en-US");
  });
});

describe("L9: cambiar de idioma no reinicia el estado de la sesión ni el usuario", () => {
  it("con indexed ya visto y un usuario elegido, la banda, los avisos y el usuario siguen igual", async () => {
    mockBackend.setSystemState("curation_finished");
    const { queryClient } = renderWithProviders("/", { userId: "usr_0042" });
    // Los nombres de las regiones siguen al idioma (T16).
    const toasts = () => screen.getByRole("status", { name: /^(Avisos|Notifications)$/ });
    const banner = () => screen.getByRole("status", { name: /^(Estado del sistema|System status)$/ });

    // La sesión vio curation_finished (con banda) y pasa a indexed: se avisa el desbloqueo.
    await waitFor(() => expect(banner()).toHaveTextContent("Catálogo curado"));
    mockBackend.setSystemState("indexed");
    await waitFor(() => expect(toasts()).toHaveTextContent("Ya están las recomendaciones"));
    await waitFor(() => expect(banner()).toBeEmptyDOMElement());
    expect(await screen.findByRole("link", { name: "Mis reseñas" })).toBeInTheDocument();
    const toastsBefore = toasts().textContent;
    expect(toastsBefore).toContain("Ya están las recomendaciones");

    const usersBefore = mockBackend.requests("GET", "/api/users").length;
    const statusBefore = mockBackend.requests("GET", "/api/status").length;
    const stateBefore = queryClient.getQueryState(queryKeys.status)?.data;

    // Cambiar de idioma no navega: no hay avisos nuevos y el usuario sigue elegido.
    act(() => writeLangCookie("en"));
    await waitFor(() => expect(document.documentElement.lang).toBe("en"));
    // La banda se vacía otra vez, aunque el backend se reinicie (el estado de la sesión no baja).
    mockBackend.setSystemState("initializing");
    await waitFor(() => expect(mockBackend.requests("GET", "/api/status").length).toBeGreaterThan(statusBefore + 1));

    expect(banner()).toBeEmptyDOMElement();
    expect(queryClient.getQueryState(queryKeys.status)?.data).toEqual(stateBefore);
    expect(screen.getByRole("link", { name: "My reviews" })).toBeInTheDocument();
    expect(localStorage.getItem("dcic-flix26.user_id")).toBe("usr_0042");
    // Los 2.000 usuarios no se vuelven a pedir.
    expect(mockBackend.requests("GET", "/api/users")).toHaveLength(usersBefore);
    expect(usersBefore).toBe(1);

    // Los pedidos siguientes de estado salen con el idioma vigente: en inglés, sin lang.
    expect(mockBackend.requests("GET", "/api/status").at(-1)!.langs).toEqual([]);
    expect(mockBackend.requests("GET", "/api/status")[0]!.langs).toEqual(["es"]);

    // Y de vuelta a español: el estado sigue siendo el mismo y los avisos no se repiten.
    act(() => writeLangCookie("es"));
    await waitFor(() => expect(mockBackend.requests("GET", "/api/status").at(-1)!.langs).toEqual(["es"]));
    expect(toasts().textContent).toBe(toastsBefore);
  });

  it("la clave del estado y la de los usuarios no llevan el idioma", () => {
    expect(queryKeys.status).toEqual(["status"]);
    expect(queryKeys.users).toEqual(["users"]);
    expect(queryKeys.auditSummary).toEqual(["audit", "summary"]);
  });
});

function MovieProbe({ movieId }: { movieId: string }) {
  const movie = useMovie(movieId);
  return (
    <p data-testid="movie">
      {movie.data ? `${movie.data.title}|${movie.data.contentLanguage ?? "sin-encabezado"}|${movie.isPlaceholderData ? "placeholder" : "fresco"}` : "cargando"}
    </p>
  );
}

describe("claves con idioma y caché (spec §4.2, B3)", () => {
  it("B3: al cambiar a español se pide con la cookie lang=es y al volver a inglés se ve enseguida, desde la caché", async () => {
    renderWithProviders(<MovieProbe movieId={IDS.matrix} />, { lang: "en" });
    await waitFor(() => expect(screen.getByTestId("movie")).toHaveTextContent("The Matrix|sin-encabezado|fresco"));
    expect(mockBackend.requests("GET", "/api/movies/:movieId")[0]!.langs).toEqual([]);

    mockBackend.setContentLanguage("es");
    const release = mockBackend.pause("GET", "/api/movies/:movieId");
    act(() => writeLangCookie("es"));
    // Mientras llega el español se ve lo anterior (atenuado: es un placeholder).
    expect(screen.getByTestId("movie")).toHaveTextContent("The Matrix|sin-encabezado|placeholder");
    release();
    await waitFor(() => expect(screen.getByTestId("movie")).toHaveTextContent("The Matrix|es|fresco"));
    expect(mockBackend.requests("GET", "/api/movies/:movieId").at(-1)!.langs).toEqual(["es"]);

    const requests = mockBackend.requests("GET", "/api/movies/:movieId").length;
    act(() => writeLangCookie("en"));
    expect(screen.getByTestId("movie")).toHaveTextContent("The Matrix|sin-encabezado|fresco");
    expect(mockBackend.requests("GET", "/api/movies/:movieId")).toHaveLength(requests);
  });

  it("no se muestra la película de antes cuando cambia la película: el placeholder solo cruza idiomas", async () => {
    const { rerender } = renderWithProviders(<MovieProbe movieId={IDS.matrix} />, { lang: "en" });
    await waitFor(() => expect(screen.getByTestId("movie")).toHaveTextContent("The Matrix"));
    const release = mockBackend.pause("GET", "/api/movies/:movieId");
    rerender(<MovieProbe movieId={IDS.armitage} />);
    expect(screen.getByTestId("movie")).toHaveTextContent("cargando");
    release();
  });

  it("las claves traducibles llevan lang al final y los prefijos de invalidación siguen valiendo", () => {
    expect(queryKeys.genres("es")).toEqual(["genres", "es"]);
    expect(queryKeys.movie("a", "en")).toEqual(["movie", "a", "en"]);
    expect(queryKeys.movies({ q: null, genre: null, page: 1, pageSize: 24 }, "es").at(-1)).toBe("es");
    expect(queryKeys.movieReviews("a", 1, 10, "es").at(-1)).toBe("es");
    expect(queryKeys.userReviews("u", 1, 10, "en").at(-1)).toBe("en");
    expect(queryKeys.recommendations("u", 12, "es").at(-1)).toBe("es");
    expect(queryKeys.similar("a", 12, "en").at(-1)).toBe("en");
    expect(queryKeys.movieReviews("a", 2, 10, "es").slice(0, 2)).toEqual(queryKeys.movieReviewsAll("a"));
    expect(queryKeys.userReviews("u", 2, 10, "es").slice(0, 2)).toEqual(queryKeys.userReviewsAll("u"));
  });
});

function GenresProbe({ values }: { values: string[] }) {
  const genres = useGenres();
  const label = useGenreLabel();
  return (
    <ul>
      <li data-testid="count">{genres.data?.length ?? "cargando"}</li>
      {values.map((value) => (
        <li key={value} data-testid={`label-${value}`}>
          {label(value)}
        </li>
      ))}
    </ul>
  );
}

describe("géneros (spec §3.5, F26)", () => {
  it("L11: con pares y la cookie lang=es, 'Sci-Fi' se muestra 'Ciencia ficción'; un valor desconocido, tal cual", async () => {
    mockBackend.setGenresShape("pairs");
    renderWithProviders(<GenresProbe values={["Sci-Fi", "Inventado"]} />);
    // Mientras la lista no llegó, se muestra el valor.
    expect(screen.getByTestId("label-Sci-Fi")).toHaveTextContent("Sci-Fi");
    await waitFor(() => expect(screen.getByTestId("label-Sci-Fi")).toHaveTextContent("Ciencia ficción"));
    expect(screen.getByTestId("label-Inventado")).toHaveTextContent("Inventado");
    expect(mockBackend.requests("GET", "/api/genres")[0]!.langs).toEqual(["es"]);
  });

  it("B9: con strings las etiquetas son los valores, en los dos idiomas", async () => {
    renderWithProviders(<GenresProbe values={["Sci-Fi"]} />);
    await waitFor(() => expect(screen.getByTestId("count")).toHaveTextContent("25"));
    expect(screen.getByTestId("label-Sci-Fi")).toHaveTextContent("Sci-Fi");
  });

  it("la lista se pide una vez por idioma y por sesión", async () => {
    mockBackend.setGenresShape("pairs");
    renderWithProviders(<GenresProbe values={["Sci-Fi"]} />, { lang: "en" });
    await waitFor(() => expect(screen.getByTestId("count")).toHaveTextContent("25"));
    expect(screen.getByTestId("label-Sci-Fi")).toHaveTextContent("Sci-Fi");
    act(() => writeLangCookie("es"));
    await waitFor(() => expect(screen.getByTestId("label-Sci-Fi")).toHaveTextContent("Ciencia ficción"));
    act(() => writeLangCookie("en"));
    await waitFor(() => expect(screen.getByTestId("label-Sci-Fi")).toHaveTextContent("Sci-Fi"));
    act(() => writeLangCookie("es"));
    expect(screen.getByTestId("label-Sci-Fi")).toHaveTextContent("Ciencia ficción");
    expect(mockBackend.requests("GET", "/api/genres")).toHaveLength(2);
  });

  it("B10: el catálogo filtra por el valor y un genre de la URL que no es un valor se ignora (C5)", async () => {
    mockBackend.setGenresShape("pairs");
    const { router } = renderWithProviders("/?genre=Ciencia%20ficci%C3%B3n");
    await waitFor(() => expect(mockBackend.requests("GET", "/api/movies")).not.toHaveLength(0));
    for (const request of mockBackend.requests("GET", "/api/movies")) expect(request.search.has("genre")).toBe(false);
    expect(router.state.location.search).toBe("?genre=Ciencia%20ficci%C3%B3n");

    await act(() => router.navigate("/?genre=Sci-Fi"));
    await waitFor(() => expect(mockBackend.requests("GET", "/api/movies").at(-1)!.search.get("genre")).toBe("Sci-Fi"));
    expect(mockBackend.requests("GET", "/api/movies").at(-1)!.langs).toEqual(["es"]);
  });
});
