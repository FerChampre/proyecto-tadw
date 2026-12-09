import { act, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { statusBannerText } from "../i18n/vocabulary";
import { mockBackend } from "../test/mockBackend";
import { renderWithProviders } from "../test/render";
import { useSystemStatus } from "./status";

/** Textos de la banda en español (los tests de la base corren con la cookie `lang=es`). */
const STATUS_BANNER_TEXT = {
  initializing: statusBannerText("initializing", "es"),
  curation_started: statusBannerText("curation_started", "es"),
  curation_finished: statusBannerText("curation_finished", "es"),
};

/** Muestra lo que expone `useSystemStatus()`, como lo usarán el formulario y las recomendaciones. */
function StatusProbe() {
  const { known, state, features, connectionError } = useSystemStatus();
  return (
    <dl>
      <dt>known</dt>
      <dd data-testid="known">{String(known)}</dd>
      <dt>state</dt>
      <dd data-testid="state">{String(state)}</dd>
      <dt>vote</dt>
      <dd data-testid="vote">{String(features.vote)}</dd>
      <dt>recommendations</dt>
      <dd data-testid="recommendations">{String(features.recommendations)}</dd>
      <dt>chat</dt>
      <dd data-testid="chat">{String(features.chat)}</dd>
      <dt>connection</dt>
      <dd data-testid="connection">{String(connectionError)}</dd>
    </dl>
  );
}

const banner = () => screen.getByRole("status", { name: "Estado del sistema" });
const toasts = () => screen.getByRole("status", { name: "Avisos" });
const statusRequests = () => mockBackend.requests("GET", "/api/status").length;

/** Espera a que lleguen `n` consultas nuevas de `/api/status`. */
async function waitForPolls(n: number) {
  const target = statusRequests() + n;
  await waitFor(() => expect(statusRequests()).toBeGreaterThanOrEqual(target), { timeout: 2000 });
}

/** Cuenta las consultas de `/api/status` durante `ms`. */
async function pollsDuring(ms: number): Promise<number> {
  const before = statusRequests();
  await act(() => new Promise((resolve) => setTimeout(resolve, ms)));
  return statusRequests() - before;
}

let visibility: DocumentVisibilityState = "visible";
afterEach(() => {
  visibility = "visible";
});

describe("estado del sistema (spec §5)", () => {
  it("antes de la primera respuesta: sin aviso y todo deshabilitado", async () => {
    const release = mockBackend.pause("GET", "/api/status");
    renderWithProviders("/");
    await screen.findByRole("heading", { level: 1 });
    expect(banner()).toBeEmptyDOMElement();
    release();
    await waitFor(() => expect(statusRequests()).toBe(1));
  });

  it("E1: curation_started muestra el aviso de curación y deshabilita voto y recomendaciones", async () => {
    mockBackend.setSystemState("curation_started");
    renderWithProviders(<StatusProbe />);
    await waitFor(() => expect(screen.getByTestId("known")).toHaveTextContent("true"));
    expect(screen.getByTestId("state")).toHaveTextContent("curation_started");
    expect(screen.getByTestId("vote")).toHaveTextContent("false");
    expect(screen.getByTestId("recommendations")).toHaveTextContent("false");
    expect(screen.getByTestId("chat")).toHaveTextContent("false");

    renderWithProviders("/");
    expect(await within(banner()).findByText(STATUS_BANNER_TEXT.curation_started!)).toBeInTheDocument();
  });

  it("E5: initializing muestra su aviso y deshabilita todo", async () => {
    mockBackend.setSystemState("initializing");
    renderWithProviders("/");
    expect(await within(banner()).findByText(STATUS_BANNER_TEXT.initializing!)).toBeInTheDocument();
  });

  it("E2: pasa a curation_finished sin recargar: se habilita el voto y aparece el aviso breve", async () => {
    mockBackend.setSystemState("curation_started");
    renderWithProviders("/");
    expect(await within(banner()).findByText(STATUS_BANNER_TEXT.curation_started!)).toBeInTheDocument();

    mockBackend.setSystemState("curation_finished");
    expect(await within(banner()).findByText(STATUS_BANNER_TEXT.curation_finished!)).toBeInTheDocument();
    expect(within(toasts()).getByText("Ya podés publicar reseñas")).toBeInTheDocument();
    expect(within(toasts()).queryByText("Ya están las recomendaciones")).not.toBeInTheDocument();
  });

  it("E3: pasa a indexed: desaparece la banda, aviso de recomendaciones y la consulta pasa a cada statusSlowMs", async () => {
    mockBackend.setSystemState("curation_finished");
    renderWithProviders("/", { config: { statusFastMs: 20, statusSlowMs: 5_000 } });
    expect(await within(banner()).findByText(STATUS_BANNER_TEXT.curation_finished!)).toBeInTheDocument();
    expect(await pollsDuring(200)).toBeGreaterThanOrEqual(3);

    mockBackend.setSystemState("indexed");
    await waitFor(() => expect(banner()).toBeEmptyDOMElement());
    expect(within(toasts()).getByText("Ya están las recomendaciones")).toBeInTheDocument();
    expect(await pollsDuring(300)).toBe(0);
  });

  it("E4: warm start (indexed desde la primera consulta): sin banda ni avisos breves", async () => {
    renderWithProviders(<StatusProbe />);
    await waitFor(() => expect(screen.getByTestId("recommendations")).toHaveTextContent("true"));
    expect(screen.getByTestId("chat")).toHaveTextContent("true");
    expect(screen.getByTestId("vote")).toHaveTextContent("true");

    renderWithProviders("/", { config: { statusSlowMs: 30 } });
    await waitForPolls(3);
    expect(banner()).toBeEmptyDOMElement();
    expect(toasts()).toBeEmptyDOMElement();
  });

  it("E4: si la primera respuesta es initializing, la banda se ve hasta indexed y ahí aparecen los avisos breves", async () => {
    mockBackend.setSystemState("initializing");
    renderWithProviders("/");
    expect(await within(banner()).findByText(STATUS_BANNER_TEXT.initializing!)).toBeInTheDocument();
    mockBackend.setSystemState("indexed");
    await waitFor(() => expect(banner()).toBeEmptyDOMElement());
    expect(within(toasts()).getByText("Ya podés publicar reseñas")).toBeInTheDocument();
    expect(within(toasts()).getByText("Ya están las recomendaciones")).toBeInTheDocument();
  });

  it("E6: el backend se cae y vuelve: 'No hay conexión…', se sigue consultando rápido y se recupera solo", async () => {
    renderWithProviders("/", { config: { statusFastMs: 20, statusSlowMs: 20 } });
    await waitFor(() => expect(statusRequests()).toBeGreaterThan(0));

    mockBackend.setBackendDown(true);
    expect(await within(banner()).findByText("No hay conexión con el servidor; reintentando…")).toBeInTheDocument();
    await waitForPolls(2);

    mockBackend.setBackendDown(false);
    await waitFor(() => expect(banner()).toBeEmptyDOMElement());
  });

  it("E6: una pantalla que no pudo cargar con el backend caído se recupera sola cuando vuelve, sin 'Reintentar'", async () => {
    mockBackend.setBackendDown(true);
    renderWithProviders("/", { config: { statusFastMs: 20 } });
    expect(await screen.findByText("No pudimos cargar el catálogo.")).toBeInTheDocument();
    expect(within(banner()).getByText("No hay conexión con el servidor; reintentando…")).toBeInTheDocument();

    mockBackend.setBackendDown(false);
    expect(await screen.findByRole("list", { name: "Catálogo" })).toBeInTheDocument();
    expect(screen.queryByText("No pudimos cargar el catálogo.")).not.toBeInTheDocument();
  });

  it("E6: con la sesión en indexed, una falla vuelve a consultar cada statusFastMs", async () => {
    renderWithProviders(<StatusProbe />, { config: { statusFastMs: 20, statusSlowMs: 5_000 } });
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("indexed"));
    mockBackend.setBackendDown(true);
    // Fuerza la próxima consulta: con statusSlowMs de 5 s no llegaría durante el test.
    act(() => {
      window.dispatchEvent(new Event("visibilitychange"));
    });
    await waitFor(() => expect(screen.getByTestId("connection")).toHaveTextContent("true"));
    expect(await pollsDuring(200)).toBeGreaterThanOrEqual(3);
    expect(screen.getByTestId("state")).toHaveTextContent("indexed");
    expect(screen.getByTestId("vote")).toHaveTextContent("true");
  });

  it("E8: con indexed ya visto, un initializing (backend reiniciado) no bloquea nada ni trae la banda", async () => {
    renderWithProviders("/", { config: { statusSlowMs: 20 } });
    await waitFor(() => expect(statusRequests()).toBeGreaterThan(0));

    mockBackend.setSystemState("initializing");
    await waitForPolls(3);
    expect(banner()).toBeEmptyDOMElement();

    renderWithProviders(<StatusProbe />, { config: { statusSlowMs: 20 } });
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("initializing"));
    mockBackend.setSystemState("indexed");
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("indexed"));
    mockBackend.setSystemState("initializing");
    await waitForPolls(3);
    expect(screen.getByTestId("state")).toHaveTextContent("indexed");
    expect(screen.getByTestId("recommendations")).toHaveTextContent("true");
  });

  it("con la pestaña en segundo plano la consulta se pausa, y se repite al volver a estar visible", async () => {
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => visibility });
    renderWithProviders(<StatusProbe />, { config: { statusFastMs: 20 } });
    mockBackend.setSystemState("curation_started");
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("curation_started"));

    act(() => {
      visibility = "hidden";
      window.dispatchEvent(new Event("visibilitychange"));
    });
    await pollsDuring(60);
    expect(await pollsDuring(200)).toBe(0);

    mockBackend.setSystemState("curation_finished");
    act(() => {
      visibility = "visible";
      window.dispatchEvent(new Event("visibilitychange"));
    });
    await waitFor(() => expect(screen.getByTestId("state")).toHaveTextContent("curation_finished"));
  });
});
