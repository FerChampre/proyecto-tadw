import { screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { MOVIES } from "../../test/fixtures";
import { mockBackend } from "../../test/mockBackend";
import { renderWithProviders } from "../../test/render";

/**
 * "Recomendadas para vos" en `/` (spec §10, F14), por el árbol de rutas real. Con la estructura
 * nueva (cambio 01, F31) la primera recomendada va en la destacada y la fila empieza en la segunda.
 */

const RECS_PATH = "/api/users/:userId/recommendations";
const recRequests = () => mockBackend.requests("GET", RECS_PATH);
const findSection = (name = "Recomendadas para vos") => screen.findByRole("region", { name });
const billboard = () => screen.getByTestId("billboard");
const featuredTitle = () => within(billboard()).getByRole("heading", { level: 2 }).textContent!;
const statusPolls = () => mockBackend.requests("GET", "/api/status").length;

async function waitForStatusPolls(n: number) {
  const target = statusPolls() + n;
  await waitFor(() => expect(statusPolls()).toBeGreaterThanOrEqual(target), { timeout: 2000 });
}

describe("Recomendadas para vos (spec §10)", () => {
  it("M1: indexed, usuario elegido y strategy personalized: 'Recomendadas para vos' con hasta 12 películas", async () => {
    renderWithProviders("/", { userId: "usr_0042" });
    const section = await findSection();
    const row = await within(section).findByRole("list", { name: "Recomendadas para vos" });
    // Hasta 12 películas: la primera está en la destacada y la fila empieza en la segunda (V1).
    expect(within(row).getAllByRole("listitem")).toHaveLength(11);
    expect(within(row).getAllByRole("link")[0]).toHaveAttribute("href", expect.stringMatching(/^\/movies\/[0-9a-f]{24}$/));
    expect(within(row).queryByRole("link", { name: featuredTitle() })).not.toBeInTheDocument();
    // El motivo está en la destacada; la sección no lo repite.
    expect(await within(billboard()).findByText("Elegida para Isabella Sanchez según sus reseñas")).toBeInTheDocument();
    expect(within(section).queryByText(/Elegida/)).not.toBeInTheDocument();
    const requests = recRequests();
    expect(requests).toHaveLength(1);
    expect(requests[0]!.path).toBe("/api/users/usr_0042/recommendations");
    expect(requests[0]!.search.toString()).toBe("limit=12");
    // El score no se muestra.
    expect(within(section).queryByText(/0[.,]9\d/)).not.toBeInTheDocument();
  });

  it("M2: strategy popular_fallback: el título y la aclaración de populares", async () => {
    mockBackend.setRecommendations("usr_0042", { strategy: "popular_fallback", movieIds: MOVIES.slice(0, 4).map((movie) => movie.id) });
    renderWithProviders("/", { userId: "usr_0042" });
    const section = await findSection("Populares en DCIC-Flix26");
    expect(within(section).getByRole("heading", { level: 2, name: "Populares en DCIC-Flix26" })).toBeInTheDocument();
    expect(await within(section).findByText("Todavía no hay suficientes reseñas de Isabella Sanchez para personalizar")).toBeInTheDocument();
    // La primera va en la destacada, con "Popular en DCIC-Flix26" como motivo.
    expect(within(section).getAllByRole("listitem")).toHaveLength(3);
    expect(within(billboard()).getByText("Populares en DCIC-Flix26")).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Recomendadas para vos" })).not.toBeInTheDocument();
  });

  it("M3: en curation_finished la sección está en espera, con el motivo, y no se pide", async () => {
    mockBackend.setSystemState("curation_finished");
    renderWithProviders("/", { userId: "usr_0042" });
    const section = await findSection();
    expect(await within(section).findByText("Las recomendaciones se habilitan cuando termine el entrenamiento del recomendador.")).toBeInTheDocument();
    await waitForStatusPolls(2);
    expect(recRequests()).toHaveLength(0);
  });

  it("E1: en curation_started la sección está en espera con su motivo", async () => {
    mockBackend.setSystemState("curation_started");
    renderWithProviders("/", { userId: "usr_0042" });
    const section = await findSection();
    expect(
      await within(section).findByText("Las recomendaciones se habilitan cuando terminen la curación de datos y el entrenamiento del recomendador."),
    ).toBeInTheDocument();
    expect(recRequests()).toHaveLength(0);
  });

  it("M4: cuando el estado pasa a indexed, la sección se pide sola (E3)", async () => {
    mockBackend.setSystemState("curation_finished");
    renderWithProviders("/", { userId: "usr_0042" });
    const section = await findSection();
    await within(section).findByText("Las recomendaciones se habilitan cuando termine el entrenamiento del recomendador.");
    mockBackend.setSystemState("indexed");
    const row = await within(section).findByRole("list", { name: "Recomendadas para vos" });
    expect(within(row).getAllByRole("listitem")).toHaveLength(11);
    expect(recRequests()).toHaveLength(1);
  });

  it("M5: 503 dependency_unavailable dos veces y después 200: 'Cargando recomendaciones…' y, sin intervención, las películas", async () => {
    mockBackend.failNext("GET", RECS_PATH, { status: 503, code: "dependency_unavailable" }, 2);
    renderWithProviders("/", { userId: "usr_0042", config: { retryAfterUnitMs: 15 } });
    const section = await findSection();
    expect(await within(section).findByText("Cargando recomendaciones…")).toBeInTheDocument();
    const row = await within(section).findByRole("list", { name: "Recomendadas para vos" });
    expect(within(row).getAllByRole("listitem")).toHaveLength(11);
    expect(within(section).queryByText("Cargando recomendaciones…")).not.toBeInTheDocument();
    expect(recRequests()).toHaveLength(3);
  });

  it("503 not_ready: vuelve a consultar el estado y reintenta como con dependency_unavailable", async () => {
    mockBackend.failNext("GET", RECS_PATH, { status: 503, code: "not_ready", details: { state: "initializing" } }, 1);
    renderWithProviders("/", { userId: "usr_0042", config: { statusSlowMs: 60_000, retryAfterUnitMs: 15 } });
    const section = await findSection();
    expect(await within(section).findByText("Cargando recomendaciones…")).toBeInTheDocument();
    await within(section).findByRole("list", { name: "Recomendadas para vos" });
    expect(statusPolls()).toBeGreaterThanOrEqual(2);
    expect(recRequests()).toHaveLength(2);
  });

  it("M7: se piden 12 y llegan 9 (el backend descarta las que el catálogo no devuelve): se muestran las 9", async () => {
    const ids = [...MOVIES.slice(0, 9).map((movie) => movie.id), "ffffffffffffffffffffff01", "ffffffffffffffffffffff02", "ffffffffffffffffffffff03"];
    mockBackend.setRecommendations("usr_0042", { movieIds: ids });
    renderWithProviders("/", { userId: "usr_0042" });
    const section = await findSection();
    const row = await within(section).findByRole("list", { name: "Recomendadas para vos" });
    // 9 películas: la destacada y 8 en la fila.
    expect(within(row).getAllByRole("listitem")).toHaveLength(8);
  });

  it("lista vacía: 'No hay recomendaciones por ahora.'", async () => {
    mockBackend.setRecommendations("usr_0042", { movieIds: [] });
    renderWithProviders("/", { userId: "usr_0042" });
    const section = await findSection();
    expect(await within(section).findByText("No hay recomendaciones por ahora.")).toBeInTheDocument();
    // Sin destacada: la cabecera es la bienvenida.
    expect(screen.getByTestId("welcome")).toBeInTheDocument();
    expect(screen.queryByTestId("billboard")).not.toBeInTheDocument();
  });

  it("si la destacada es la única recomendada, la fila no se muestra", async () => {
    mockBackend.setRecommendations("usr_0042", { movieIds: [MOVIES[0]!.id] });
    renderWithProviders("/", { userId: "usr_0042" });
    expect(await screen.findByTestId("billboard")).toBeInTheDocument();
    await screen.findByRole("list", { name: "Catálogo" });
    expect(screen.queryByRole("region", { name: "Recomendadas para vos" })).not.toBeInTheDocument();
  });

  it("otro error: un mensaje y 'Reintentar', que vuelve a pedirlas", async () => {
    mockBackend.failNext("GET", RECS_PATH, { status: 500, code: "internal_error" }, 1);
    const { user } = renderWithProviders("/", { userId: "usr_0042" });
    const section = await findSection();
    const alert = await within(section).findByRole("alert");
    expect(alert).toHaveTextContent("No pudimos cargar las recomendaciones.");
    expect(alert).toHaveTextContent("Ocurrió un error inesperado.");
    await user.click(within(alert).getByRole("button", { name: "Reintentar" }));
    expect(await within(section).findByRole("list", { name: "Recomendadas para vos" })).toBeInTheDocument();
    expect(recRequests()).toHaveLength(2);
  });

  it("M8: con búsqueda, filtro de género o en otra página no se muestra ni se pide", async () => {
    for (const path of ["/?q=matrix", "/?genre=Drama", "/?page=2"]) {
      const { unmount } = renderWithProviders(path, { userId: "usr_0042" });
      await screen.findByRole("list", { name: "Catálogo" });
      expect(screen.queryByRole("region", { name: "Recomendadas para vos" }), path).not.toBeInTheDocument();
      expect(screen.queryByTestId("billboard"), path).not.toBeInTheDocument();
      expect(screen.queryByTestId("welcome"), path).not.toBeInTheDocument();
      unmount();
    }
    expect(recRequests()).toHaveLength(0);
    // Tampoco se pidió ninguna ficha para la destacada.
    expect(mockBackend.requests("GET", "/api/movies/:movieId")).toHaveLength(0);
  });

  it("M8: un género inválido en la URL no cuenta como filtro", async () => {
    renderWithProviders("/?genre=Inventado", { userId: "usr_0042" });
    const section = await findSection();
    expect(await within(section).findByRole("list", { name: "Recomendadas para vos" })).toBeInTheDocument();
  });

  it("U1: sin usuario elegido pide elegir uno, y el botón abre el selector", async () => {
    const { user } = renderWithProviders("/");
    const section = await findSection();
    expect(await within(section).findByText("Elegí un usuario para ver recomendaciones personalizadas.")).toBeInTheDocument();
    await user.click(within(section).getByRole("button", { name: "Elegir usuario" }));
    const combobox = screen.getByRole("combobox", { name: "Usuario activo" });
    expect(combobox).toHaveFocus();
    expect(combobox).toHaveAttribute("aria-expanded", "true");
    expect(recRequests()).toHaveLength(0);
  });

  it("antes de la primera respuesta de /api/status: 'Consultando el estado del sistema…'", async () => {
    const release = mockBackend.pause("GET", "/api/status");
    renderWithProviders("/", { userId: "usr_0042" });
    const section = await findSection();
    expect(within(section).getByText("Consultando el estado del sistema…")).toBeInTheDocument();
    release();
    expect(await within(section).findByRole("list", { name: "Recomendadas para vos" })).toBeInTheDocument();
  });

  it("U5: cambiar de usuario en el inicio vuelve a pedir 'Recomendadas para vos' para el usuario nuevo", async () => {
    const { user } = renderWithProviders("/", { userId: "usr_0042" });
    const section = await findSection();
    await within(section).findByRole("list", { name: "Recomendadas para vos" });
    // El selector del encabezado es un botón que abre el panel con el campo (spec §5.5).
    await user.click(screen.getByRole("button", { name: /^Usuario activo:/ }));
    const combobox = screen.getByRole("combobox", { name: "Usuario activo" });
    expect(combobox).toHaveFocus();
    await user.type(combobox, "usr_0003");
    await user.keyboard("{Enter}");
    await waitFor(() => expect(recRequests().map((request) => request.path)).toContain("/api/users/usr_0003/recommendations"));
    expect(await screen.findByText("Elegida para Benjamin Williams según sus reseñas")).toBeInTheDocument();
  });
});
