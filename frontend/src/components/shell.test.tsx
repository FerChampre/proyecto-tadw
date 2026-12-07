import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { findMovie, IDS, toSummary } from "../test/fixtures";
import { mockBackend } from "../test/mockBackend";
import { renderWithProviders } from "../test/render";
import { Badge } from "./Badge";
import { Billboard } from "./Billboard";
import { GenreRail } from "./GenreRail";
import { Header } from "./Header";
import { MovieCard } from "./MovieCard";
import { HeaderProvider, useHeaderOverlayRequested } from "./headerContext";
import { HeaderSearch } from "./HeaderSearch";
import { Pagination } from "./Pagination";
import { Row } from "./Row";
import { Section } from "./Section";
import { Skeleton } from "./Skeleton";

/**
 * Sistema de diseño y armazón (cambio 01, T16): idioma del encabezado y del pie (L1, L2, L6, L8),
 * fila con flechas (V6), búsqueda del encabezado (V7), movimiento reducido (V9) y los
 * componentes nuevos (`Billboard`, `GenreRail`, `LanguageSwitch`).
 */

/** El encabezado de la aplicación (alguna pantalla tiene su propio `<header>`). */
const appHeader = () => within(screen.getAllByRole("banner")[0]!);

/** Ninguno de los textos aparece en el armazón: encabezado, pie y salto al contenido. */
function expectNoShellText(texts: string[]) {
  const shell = [screen.getAllByRole("banner")[0]!, screen.getByRole("contentinfo"), document.querySelector('a[href="#contenido"]')!];
  for (const element of shell) {
    for (const text of texts) {
      expect(element.textContent ?? "").not.toContain(text);
      const labelled = Array.from(element.querySelectorAll("[aria-label],[placeholder]")).map(
        (node) => `${node.getAttribute("aria-label") ?? ""} ${node.getAttribute("placeholder") ?? ""}`,
      );
      expect(labelled.join(" | ")).not.toContain(text);
    }
  }
}

describe("idioma del armazón (spec §3.1–§3.3)", () => {
  it("L1: en / la interfaz está en inglés y <html lang='en'>", async () => {
    renderWithProviders("/", { lang: "en" });
    await waitFor(() => expect(document.documentElement.lang).toBe("en"));
    const header = appHeader();
    expect(header.getByRole("navigation", { name: "Main" })).toBeInTheDocument();
    expect(header.getByRole("link", { name: "Home" })).toHaveAttribute("href", "/");
    expect(header.getByRole("searchbox", { name: "Search movies" })).toHaveAttribute("placeholder", "Search movies…");
    expect(header.getByRole("group", { name: "Language" })).toBeInTheDocument();
    expect(header.getByRole("button", { name: "Choose a user" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Skip to content" })).toBeInTheDocument();
    expect(screen.getByRole("status", { name: "System status" })).toBeInTheDocument();
    expect(screen.getByRole("status", { name: "Notifications" })).toBeInTheDocument();
    expect(screen.getByRole("contentinfo")).toHaveTextContent("TADW 2026 final project");
    // Nada del armazón en español (las pantallas las pasan a mensajes T17–T19).
    expectNoShellText(["Inicio", "Buscar películas", "Idioma", "Elegir usuario", "Saltar al contenido", "Proyecto final"]);
  });

  it("L2: en / la interfaz está en español con voseo y <html lang='es'>", async () => {
    renderWithProviders("/");
    await waitFor(() => expect(document.documentElement.lang).toBe("es"));
    const header = appHeader();
    expect(header.getByRole("navigation", { name: "Principal" })).toBeInTheDocument();
    expect(header.getByRole("link", { name: "Inicio" })).toHaveAttribute("href", "/");
    expect(header.getByRole("searchbox", { name: "Buscar películas" })).toHaveAttribute("placeholder", "Buscar películas…");
    expect(header.getByRole("group", { name: "Idioma" })).toBeInTheDocument();
    expect(header.getByRole("button", { name: "Elegir usuario" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Saltar al contenido" })).toBeInTheDocument();
    expect(screen.getByRole("status", { name: "Estado del sistema" })).toBeInTheDocument();
    expect(screen.getByRole("contentinfo")).toHaveTextContent("Proyecto final de TADW 2026");
    expectNoShellText(["Home", "Search movies", "Language", "Choose a user", "Skip to content"]);
  });

  it("<html lang> sigue al idioma de la cookie al cambiarlo con el selector", async () => {
    const { user, router } = renderWithProviders("/", { lang: "en" });
    await waitFor(() => expect(document.documentElement.lang).toBe("en"));
    await user.click(appHeader().getByRole("button", { name: "Español" }));
    expect(router.state.location.search).toBe("");
    await waitFor(() => expect(document.documentElement.lang).toBe("es"));
    expect(appHeader().getByRole("link", { name: "Inicio" })).toBeInTheDocument();
  });

  it("L3: elegir Español y recargar una ficha o /audit sigue en español: la cookie se conserva", async () => {
    for (const route of [`/movies/${IDS.matrix}`, "/audit"]) {
      const first = renderWithProviders(route, { lang: "en" });
      await first.user.click(await screen.findByRole("button", { name: "Español" }));
      first.unmount();
      // "Recargar": la cookie sigue ahí y no se vuelve a escribir.
      renderWithProviders(route, { lang: null });
      await waitFor(() => expect(document.documentElement.lang).toBe("es"));
      expect(appHeader().getByRole("button", { name: "Español" })).toHaveAttribute("aria-pressed", "true");
      cleanup();
      document.cookie = "lang=; Path=/; Max-Age=0";
    }
  });

  it("L16: otra pestaña cambia la cookie; al volver a primer plano esta pasa a español", async () => {
    renderWithProviders("/", { lang: "en" });
    expect(appHeader().getByRole("group", { name: "Language" })).toBeInTheDocument();
    document.cookie = "lang=es; Path=/";
    act(() => {
      document.dispatchEvent(new Event("visibilitychange"));
    });
    expect(appHeader().getByRole("group", { name: "Idioma" })).toBeInTheDocument();
    await waitFor(() => expect(document.documentElement.lang).toBe("es"));
  });

  it("L8: /inventada muestra 'Page not found' y el enlace al inicio no lleva lang", async () => {
    renderWithProviders("/inventada", { lang: "en" });
    expect(await screen.findByRole("heading", { level: 1, name: "Page not found" })).toBeInTheDocument();
    expect(document.title).toBe("Page not found · DCIC-Flix26");
    expect(within(screen.getByRole("main")).getByRole("link", { name: "Back to home" })).toHaveAttribute("href", "/");
  });

  it("L8: /inventada muestra 'Página no encontrada' y el enlace al inicio sigue en español", async () => {
    const { user, router } = renderWithProviders("/inventada");
    expect(await screen.findByRole("heading", { level: 1, name: "Página no encontrada" })).toBeInTheDocument();
    expect(document.title).toBe("Página no encontrada · DCIC-Flix26");
    const home = within(screen.getByRole("main")).getByRole("link", { name: "Volver al inicio" });
    expect(home).toHaveAttribute("href", "/");
    await user.click(home);
    expect(router.state.location.pathname).toBe("/");
    expect(router.state.location.search).toBe("");
  });
});

describe("L6: enlaces del encabezado y del pie sin lang", () => {
  it("ningún enlace interno del encabezado y del pie lleva lang", async () => {
    const { user } = renderWithProviders("/?q=matrix&genre=Drama&page=2", { userId: "usr_0042" });
    const header = appHeader();
    await header.findByRole("link", { name: "Mis reseñas" });
    // Se abre el panel del usuario, que en pantallas chicas también tiene "Mis reseñas".
    await user.click(header.getByRole("button", { name: /^Usuario activo:/ }));

    const internal = Array.from(document.querySelectorAll<HTMLAnchorElement>("header a[href], footer a[href]")).filter(
      (anchor) => !anchor.getAttribute("href")!.startsWith("#"),
    );
    expect(internal.length).toBeGreaterThanOrEqual(4);
    for (const anchor of internal) expect(anchor.getAttribute("href")!, anchor.getAttribute("href")!).not.toContain("lang");
    expect(header.getByRole("link", { name: "DCIC-Flix26" })).toHaveAttribute("href", "/");
    expect(header.getAllByRole("link", { name: "Mis reseñas" }).map((link) => link.getAttribute("href"))).toEqual([
      "/users/usr_0042",
      "/users/usr_0042",
    ]);
  });

  it("L3/L5: el selector son dos botones con el actual en aria-pressed; elegir un idioma no navega ni agrega historial", async () => {
    const { user, router } = renderWithProviders("/?q=matrix&genre=Drama&page=2");
    const languages = appHeader().getByRole("group", { name: "Idioma" });
    const spanish = within(languages).getByRole("button", { name: "Español" });
    const english = within(languages).getByRole("button", { name: "English" });
    expect(spanish).toHaveAttribute("aria-pressed", "true");
    expect(english).toHaveAttribute("aria-pressed", "false");
    expect(english).toHaveAttribute("lang", "en");
    expect(spanish).toHaveAttribute("lang", "es");

    const entries = router.state.historyAction;
    await user.click(english);
    expect(router.state.location.pathname + router.state.location.search).toBe("/?q=matrix&genre=Drama&page=2");
    expect(router.state.historyAction).toBe(entries);
    expect(document.cookie).not.toContain("lang=");
    expect(appHeader().getByRole("button", { name: "English" })).toHaveAttribute("aria-pressed", "true");
    expect(appHeader().getByRole("group", { name: "Language" })).toBeInTheDocument();
    await waitFor(() => expect(document.documentElement.lang).toBe("en"));

    await user.click(appHeader().getByRole("button", { name: "Español" }));
    expect(document.cookie).toBe("lang=es");
    expect(appHeader().getByRole("button", { name: "Español" })).toHaveAttribute("aria-pressed", "true");
    expect(router.state.location.search).toBe("?q=matrix&genre=Drama&page=2");
  });

  it("en una ficha, el selector mantiene la ruta", async () => {
    const { user, router } = renderWithProviders(`/movies/${IDS.matrix}`);
    await user.click(appHeader().getByRole("button", { name: "English" }));
    expect(router.state.location.pathname).toBe(`/movies/${IDS.matrix}`);
    expect(router.state.location.search).toBe("");
  });
});

describe("HeaderSearch (spec §5.5, F32)", () => {
  it("V7: escribir 'matrix' desde una ficha lleva a /?q=matrix y el foco sigue en el campo", async () => {
    const { user, router } = renderWithProviders(`/movies/${IDS.matrix}`, { config: { searchDebounceMs: 120 } });
    const searchbox = appHeader().getByRole("searchbox", { name: "Buscar películas" });
    await user.type(searchbox, "matrix");
    // Una sola navegación, después de la espera: no una por tecla.
    expect(router.state.location.pathname).toBe(`/movies/${IDS.matrix}`);
    await waitFor(() => expect(router.state.location.pathname).toBe("/"));
    expect(router.state.location.search).toBe("?q=matrix");
    // Desde otra pantalla es una entrada nueva: "atrás" vuelve a la ficha.
    expect(router.state.historyAction).toBe("PUSH");
    const after = appHeader().getByRole("searchbox", { name: "Buscar películas" });
    expect(after).toBe(searchbox);
    expect(after).toHaveFocus();
    expect(after).toHaveValue("matrix");
    await waitFor(() => expect(mockBackend.requests("GET", "/api/movies").map((request) => request.search.get("q"))).toEqual(["matrix"]));
  });

  it("en el inicio cambia q, conserva genre y vuelve a la página 1, reemplazando la entrada del historial", async () => {
    const { user, router } = renderWithProviders("/?genre=Drama&page=2", { config: { searchDebounceMs: 60_000 } });
    const searchbox = appHeader().getByRole("searchbox", { name: "Buscar películas" });
    await user.type(searchbox, "love{Enter}");
    expect(router.state.location.search).toBe("?q=love&genre=Drama");
    expect(router.state.historyAction).toBe("REPLACE");
    expect(searchbox).toHaveFocus();
  });

  it("al salir del inicio el campo queda vacío, y al volver muestra la búsqueda de la URL", async () => {
    const { router } = renderWithProviders("/?q=matrix");
    const searchbox = () => appHeader().getByRole("searchbox", { name: "Buscar películas" });
    expect(searchbox()).toHaveValue("matrix");
    await act(() => router.navigate(`/movies/${IDS.matrix}`));
    expect(searchbox()).toHaveValue("");
    await act(() => router.navigate(-1));
    expect(searchbox()).toHaveValue("matrix");
  });

  it("en inglés, el campo y su botón para borrar están en inglés y la URL no lleva lang", async () => {
    const { user, router } = renderWithProviders(<HeaderSearch />, { lang: "en", route: "/movies/1" });
    await user.type(screen.getByRole("searchbox", { name: "Search movies" }), "matrix{Enter}");
    expect(router.state.location.pathname).toBe("/");
    expect(router.state.location.search).toBe("?q=matrix");
    await user.click(screen.getByRole("button", { name: "Clear search" }));
    expect(router.state.location.search).toBe("");
  });

  it("en pantallas chicas, la lupa abre el campo y Escape lo cierra", async () => {
    const { user } = renderWithProviders(<HeaderSearch />);
    const toggle = screen.getByRole("button", { name: "Buscar películas" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    await waitFor(() => expect(screen.getByRole("searchbox", { name: "Buscar películas" })).toHaveFocus());
    await user.keyboard("{Escape}");
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(toggle).toHaveFocus();
  });
});

describe("Row (spec §5.5)", () => {
  const items = Array.from({ length: 10 }, (_, index) => `Película ${index + 1}`);

  function renderRow() {
    const result = renderWithProviders(
      <Section title="Fila">
        <Row items={items} getKey={(item) => item} label="Fila de prueba" renderItem={(item) => <a href={`#${item}`}>{item}</a>} />
      </Section>,
    );
    const list = screen.getByRole("list", { name: "Fila de prueba" });
    const scrollBy = vi.fn();
    // jsdom no calcula el diseño: se simulan las medidas de la lista.
    Object.defineProperties(list, {
      scrollWidth: { configurable: true, value: 1000 },
      clientWidth: { configurable: true, value: 400 },
      scrollLeft: { configurable: true, writable: true, value: 0 },
    });
    list.scrollBy = scrollBy as unknown as HTMLElement["scrollBy"];
    const scrollTo = (left: number) => {
      list.scrollLeft = left;
      fireEvent.scroll(list);
    };
    return { ...result, list, scrollBy, scrollTo };
  }

  const previous = () => screen.queryByRole("button", { name: "Ver anteriores" });
  const next = () => screen.queryByRole("button", { name: "Ver más" });

  it("V6: las flechas desplazan un ancho visible y la de cada lado no está si no hay más para ver", async () => {
    const { user, list, scrollBy, scrollTo } = renderRow();
    scrollTo(0);
    expect(previous()).not.toBeInTheDocument();
    expect(next()).toBeVisible();
    // Las flechas van en el encabezado de la sección, a la derecha del título (antes de la lista).
    const heading = screen.getByRole("heading", { name: "Fila" });
    expect(heading.compareDocumentPosition(next()!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(next()!.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    await user.click(next()!);
    expect(scrollBy).toHaveBeenCalledWith({ left: 360, behavior: "smooth" });

    scrollTo(300);
    expect(previous()).toBeVisible();
    expect(next()).toBeVisible();
    await user.click(previous()!);
    expect(scrollBy).toHaveBeenLastCalledWith({ left: -360, behavior: "smooth" });

    scrollTo(600);
    expect(previous()).toBeVisible();
    expect(next()).not.toBeInTheDocument();
  });

  it("V6: si la flecha con el foco se oculta al llegar al borde, el foco pasa a la otra", async () => {
    const { user, scrollTo } = renderRow();
    scrollTo(300);
    await user.click(next()!);
    expect(next()).toHaveFocus();
    scrollTo(600);
    expect(previous()).toHaveFocus();
  });

  it("V6: el tabulador recorre todas las tarjetas", async () => {
    const { user } = renderRow();
    for (const item of items) {
      await user.tab();
      expect(screen.getByRole("link", { name: item })).toHaveFocus();
    }
  });

  it("sin desbordar, no hay flechas", () => {
    const { list } = renderRow();
    Object.defineProperty(list, "scrollWidth", { configurable: true, value: 400 });
    fireEvent.scroll(list);
    expect(previous()).not.toBeInTheDocument();
    expect(next()).not.toBeInTheDocument();
  });

  it("V9: con prefers-reduced-motion, el desplazamiento no se anima", async () => {
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query.includes("reduce"), media: query, addEventListener() {}, removeEventListener() {} }));
    const { user, scrollBy, scrollTo } = renderRow();
    scrollTo(0);
    await user.click(next()!);
    expect(scrollBy).toHaveBeenCalledWith({ left: 360, behavior: "auto" });
  });

  it("en inglés, las flechas se llaman 'Show previous' y 'Show more'", () => {
    renderWithProviders(<Row items={items} getKey={(item) => item} label="Row" renderItem={(item) => <span>{item}</span>} />, { lang: "en" });
    const list = screen.getByRole("list", { name: "Row" });
    Object.defineProperties(list, {
      scrollWidth: { configurable: true, value: 1000 },
      clientWidth: { configurable: true, value: 400 },
      scrollLeft: { configurable: true, writable: true, value: 200 },
    });
    fireEvent.scroll(list);
    expect(screen.getByRole("button", { name: "Show previous" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Show more" })).toBeVisible();
  });
});

describe("GenreRail (spec §5.5, §3.5)", () => {
  const genres = [
    { value: "Drama", label: "Drama" },
    { value: "Sci-Fi", label: "Ciencia ficción" },
  ];

  it("enlaces con la etiqueta, el valor en la URL, 'Todos' primero y el actual marcado", () => {
    renderWithProviders(<GenreRail genres={genres} current="Sci-Fi" q="matrix" />);
    const list = screen.getByRole("list", { name: "Géneros" });
    const links = within(list).getAllByRole("link");
    expect(links.map((link) => link.textContent)).toEqual(["Todos", "Drama", "Ciencia ficción"]);
    expect(links.map((link) => link.getAttribute("href"))).toEqual(["/?q=matrix", "/?q=matrix&genre=Drama", "/?q=matrix&genre=Sci-Fi"]);
    expect(within(list).getByRole("link", { name: "Ciencia ficción" })).toHaveAttribute("aria-current", "page");
    expect(within(list).getByRole("link", { name: "Todos" })).not.toHaveAttribute("aria-current");
  });

  it("en inglés: 'All' y sin lang", () => {
    renderWithProviders(<GenreRail genres={genres} current={null} />, { lang: "en" });
    const list = screen.getByRole("list", { name: "Genres" });
    expect(within(list).getByRole("link", { name: "All" })).toHaveAttribute("aria-current", "page");
    expect(within(list).getByRole("link", { name: "Drama" })).toHaveAttribute("href", "/?genre=Drama");
  });

  it("C3: con una búsqueda escrita en el encabezado que todavía no se aplicó, el género la incluye", async () => {
    const { user, router } = renderWithProviders(
      <HeaderProvider>
        <HeaderSearch />
        <GenreRail genres={genres} current={null} />
      </HeaderProvider>,
      { config: { searchDebounceMs: 60_000 } },
    );
    await user.type(screen.getByRole("searchbox", { name: "Buscar películas" }), " love ");
    await user.click(screen.getByRole("link", { name: "Drama" }));
    expect(router.state.location.search).toBe("?q=love&genre=Drama");
  });
});

describe("Billboard (spec §5.2, plan §5)", () => {
  function OverlayProbe() {
    return <output>{useHeaderOverlayRequested() ? "transparente" : "sólido"}</output>;
  }

  it("el resplandor aparece cuando el poster termina de cargar, y no se anima con movimiento reducido (V9)", () => {
    const movie = findMovie(IDS.matrix);
    renderWithProviders(
      <Billboard poster={movie.poster} title={movie.title}>
        <h1>{movie.title}</h1>
      </Billboard>,
    );
    const billboard = screen.getByTestId("billboard");
    expect(billboard).toHaveAttribute("data-glow", "off");
    const glow = screen.getByTestId("billboard-glow").firstElementChild as HTMLElement;
    expect(glow).toHaveClass("opacity-0", "transition-opacity", "motion-reduce:transition-none");
    expect(glow.style.backgroundImage).toContain(movie.poster!);
    fireEvent.load(screen.getByRole("img", { name: movie.title }));
    expect(billboard).toHaveAttribute("data-glow", "on");
    expect(glow).not.toHaveClass("opacity-0");
    expect(screen.getByRole("heading", { level: 1, name: movie.title })).toBeInTheDocument();
  });

  it("V8: sin poster, la cabecera es lisa, con el poster genérico y sin resplandor", () => {
    renderWithProviders(
      <Billboard poster={null} title="Sin poster">
        <h1>Sin poster</h1>
      </Billboard>,
    );
    const billboard = screen.getByTestId("billboard");
    expect(billboard).toHaveAttribute("data-glow", "none");
    expect(billboard).toHaveClass("bg-butaca");
    expect(screen.queryByTestId("billboard-glow")).not.toBeInTheDocument();
    expect(screen.getByTestId("poster-fallback")).toHaveAccessibleName("Sin poster");
  });

  it("si el poster no carga, se apaga el resplandor y queda el poster genérico", () => {
    renderWithProviders(
      <Billboard poster="https://example.com/roto.jpg" title="Roto">
        <p>Roto</p>
      </Billboard>,
    );
    fireEvent.error(screen.getByRole("img", { name: "Roto" }));
    expect(screen.getByTestId("billboard")).toHaveAttribute("data-glow", "none");
    expect(screen.getByTestId("poster-fallback")).toBeInTheDocument();
  });

  it("pide el encabezado transparente mientras está montado (useHeaderOverlay)", () => {
    const { rerender } = renderWithProviders(
      <HeaderProvider>
        <OverlayProbe />
        <Billboard poster={null} title="X">
          <p>X</p>
        </Billboard>
      </HeaderProvider>,
    );
    expect(screen.getByRole("status")).toHaveTextContent("transparente");
    rerender(
      <HeaderProvider>
        <OverlayProbe />
      </HeaderProvider>,
    );
    expect(screen.getByRole("status")).toHaveTextContent("sólido");
  });

  it("el encabezado es transparente con overlay y la página arriba, y sólido si no", () => {
    const { rerender } = renderWithProviders(<Header overlay />);
    expect(screen.getByRole("banner")).toHaveAttribute("data-transparent", "true");
    rerender(<Header />);
    expect(screen.getByRole("banner")).not.toHaveAttribute("data-transparent");
  });
});

describe("primitivos", () => {
  it("Badge 'ia' va en proyector, con su marca", () => {
    renderWithProviders(<Badge tone="ia">Traducido con IA</Badge>);
    const badge = screen.getByText("Traducido con IA");
    expect(badge).toHaveClass("text-proyector");
    expect(badge.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
  });

  it("V9: el pulso de los esqueletos se apaga con movimiento reducido", () => {
    const { container } = renderWithProviders(<Skeleton className="h-4" />);
    expect(container.querySelector("span")).toHaveClass("animate-pulso", "motion-reduce:animate-none");
  });

  it("Pagination en inglés: 'Page X of Y', 'Previous' y 'Next'", () => {
    renderWithProviders(<Pagination page={2} totalPages={1200} onPageChange={() => {}} />, { lang: "en" });
    expect(screen.getByRole("navigation", { name: "Pagination" })).toBeInTheDocument();
    expect(screen.getByText("Page 2 of 1,200")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Previous" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Next" })).toBeEnabled();
  });

  it("MovieCard: el hover del poster es el mismo anillo del foco, sin desplazamientos ni sombras", () => {
    renderWithProviders(<MovieCard movie={toSummary(findMovie(IDS.matrix))} />);
    const poster = screen.getByRole("img", { name: "The Matrix" }).parentElement!;
    expect(poster).toHaveClass("group-hover:outline-2", "group-focus-visible:outline-2", "outline-marquesina", "rounded-poster");
    expect(poster.className).not.toMatch(/translate|shadow|scale/);
  });
});

describe("módulos de mensajes del armazón (L13, L14)", () => {
  const modules = import.meta.glob<Record<string, Record<string, { en: unknown; es: unknown }>>>(
    ["./*.messages.ts", "../state/*.messages.ts", "../pages/NotFoundPage.messages.ts"],
    { eager: true },
  );

  it("cada texto tiene sus dos versiones, no vacías y distintas de una función rota", () => {
    expect(Object.keys(modules).length).toBeGreaterThanOrEqual(15);
    for (const [file, exports] of Object.entries(modules)) {
      for (const [name, table] of Object.entries(exports)) {
        for (const [key, entry] of Object.entries(table)) {
          for (const lang of ["en", "es"] as const) {
            const value = entry[lang];
            const text = typeof value === "function" ? (value as (...args: unknown[]) => string)(...Array.from({ length: value.length }, () => "2")) : value;
            expect(typeof text, `${file} ${name}.${key}.${lang}`).toBe("string");
            expect((text as string).trim(), `${file} ${name}.${key}.${lang}`).not.toBe("");
          }
        }
      }
    }
  });
});
