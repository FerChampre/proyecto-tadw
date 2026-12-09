import { screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { IDS } from "./test/fixtures";
import { mockBackend } from "./test/mockBackend";
import { renderWithProviders } from "./test/render";

describe("rutas (spec §4)", () => {
  it("una ruta desconocida muestra 'Página no encontrada' con un enlace al inicio", async () => {
    const { user, router } = renderWithProviders("/esto/no/existe");
    expect(await screen.findByRole("heading", { name: "Página no encontrada" })).toBeInTheDocument();
    expect(document.title).toBe("Página no encontrada · DCIC-Flix26");
    await user.click(screen.getByRole("link", { name: "Volver al inicio" }));
    expect(router.state.location.pathname).toBe("/");
  });

  it("todas las pantallas tienen el encabezado con el nombre (enlace a /), la búsqueda, el idioma y el selector de usuario", async () => {
    for (const path of ["/", `/movies/${IDS.matrix}`, "/users/usr_0042", "/audit", "/x"]) {
      const { unmount } = renderWithProviders(path);
      // El encabezado de la aplicación es el primer `banner` (alguna pantalla tiene su propio `<header>`).
      const header = within(screen.getAllByRole("banner")[0]!);
      expect(header.getByRole("link", { name: "DCIC-Flix26" })).toHaveAttribute("href", "/");
      expect(header.getByRole("searchbox", { name: "Buscar películas" })).toBeInTheDocument();
      expect(header.getByRole("group", { name: "Idioma" })).toBeInTheDocument();
      expect(header.getByRole("button", { name: "Elegir usuario" })).toBeInTheDocument();
      unmount();
    }
  });

  it("A1: ninguna pantalla enlaza a /audit (con usuario elegido y el contenido ya cargado, para ver todos los enlaces)", async () => {
    const loaded: Record<string, () => Promise<unknown>> = {
      "/": () => Promise.all([screen.findByRole("list", { name: "Catálogo" }), screen.findByRole("list", { name: /Recomendadas para vos|Populares/ })]),
      [`/movies/${IDS.matrix}`]: () =>
        Promise.all([screen.findByRole("list", { name: "Reseñas" }), screen.findByRole("list", { name: "Más como esta" })]),
      "/users/usr_0042": async () => {
        await screen.findByRole("list", { name: /^Reseñas de / });
        await waitFor(() => expect(screen.queryByText("Cargando película…")).not.toBeInTheDocument());
      },
      "/audit": () => screen.findByRole("table"),
      "/x": () => screen.findByRole("heading", { name: "Página no encontrada" }),
    };
    for (const [path, ready] of Object.entries(loaded)) {
      const { unmount } = renderWithProviders(path, { userId: "usr_0042" });
      await screen.findByRole("link", { name: "Mis reseñas" });
      await ready();
      const anchors = Array.from(document.querySelectorAll("a[href]"));
      const links = anchors.map((anchor) => anchor.getAttribute("href") ?? "");
      expect(links.length).toBeGreaterThan(0);
      expect(links.filter((href) => /(^|\/)audit\b/.test(href))).toEqual([]);
      unmount();
    }
  });

  it("/audit lleva <meta name='robots' content='noindex'>", async () => {
    renderWithProviders("/audit");
    await waitFor(() => expect(document.head.querySelector('meta[name="robots"]')).toHaveAttribute("content", "noindex"));
  });

  it("el estado del sistema y la lista de usuarios se piden una sola vez al navegar", async () => {
    const { router } = renderWithProviders("/", { config: { statusSlowMs: 60_000 } });
    await waitFor(() => expect(mockBackend.requests("GET", "/api/users")).toHaveLength(1));
    await router.navigate(`/movies/${IDS.matrix}`);
    await router.navigate("/audit");
    expect(mockBackend.requests("GET", "/api/users")).toHaveLength(1);
    expect(mockBackend.requests("GET", "/api/status")).toHaveLength(1);
  });
});
