import { screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { findMovie, IDS, toSummary } from "../test/fixtures";
import { mockBackend, server } from "../test/mockBackend";
import { renderWithProviders } from "../test/render";

describe("ChatDrawer desde el Header", () => {
  it("se abre desde el botón del Header, bloquea envíos antes de indexed y se cierra con Escape", async () => {
    mockBackend.setSystemState("curation_finished");
    const { user } = renderWithProviders("/");

    const trigger = await screen.findByRole("button", { name: "Asistente" });
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    await user.click(trigger);

    const dialog = screen.getByRole("dialog", { name: "Asistente cinéfilo" });
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    expect(within(dialog).getByText(/se habilita apenas termine la indexación/i)).toBeInTheDocument();
    expect(within(dialog).getByRole("textbox")).toBeDisabled();
    expect(mockBackend.requests("POST", "/api/chat")).toHaveLength(0);

    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(trigger).toHaveAttribute("aria-expanded", "false");
  });

  it("envía user_id, historial e idioma, muestra tarjetas clickeables y conserva el hilo al navegar", async () => {
    mockBackend.setChatHandler((_req, lang) => ({
      reply: `(${lang}) Te recomiendo The Matrix.`,
      movies: [toSummary(findMovie(IDS.matrix))],
    }));

    const { user, router } = renderWithProviders("/", { userId: "usr_0042" });
    await user.click(await screen.findByRole("button", { name: "Asistente" }));

    const dialog = screen.getByRole("dialog", { name: "Asistente cinéfilo" });
    const suggestion = within(dialog).getByRole("button", { name: /según mis gustos/i });
    await user.click(suggestion);

    expect(await within(dialog).findByText("(es) Te recomiendo The Matrix.")).toBeInTheDocument();
    const movieLink = within(dialog).getByRole("link", { name: /The Matrix/ });
    expect(movieLink).toHaveAttribute("href", `/movies/${IDS.matrix}`);

    const [firstReq] = mockBackend.requests("POST", "/api/chat");
    expect(firstReq?.langs).toEqual(["es"]);
    expect(firstReq?.body).toMatchObject({ user_id: "usr_0042" });

    // Navegar a la ficha desde la tarjeta recomendada conserva el hilo abierto en desktop.
    await user.click(movieLink);
    await waitFor(() => expect(router.state.location.pathname).toBe(`/movies/${IDS.matrix}`));
    expect(screen.getByRole("dialog", { name: "Asistente cinéfilo" })).toBeInTheDocument();
    expect(screen.getByText("(es) Te recomiendo The Matrix.")).toBeInTheDocument();

    // Limpiar charla vuelve al estado inicial con sugerencias.
    await user.click(screen.getByRole("button", { name: "Limpiar charla" }));
    expect(screen.queryByText("(es) Te recomiendo The Matrix.")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /según mis gustos/i })).toBeInTheDocument();
  });

  it("muestra error traducido ante 503 sin filtrar el mensaje crudo y permite reintentar", async () => {
    mockBackend.failNext("POST", "/api/chat", { status: 503, code: "dependency_unavailable", message: "raw internal secret" });
    const { user } = renderWithProviders("/");

    await user.click(await screen.findByRole("button", { name: "Asistente" }));
    const dialog = screen.getByRole("dialog", { name: "Asistente cinéfilo" });
    const input = within(dialog).getByRole("textbox");
    await user.type(input, "Algo de Nolan{Enter}");

    const alert = await within(dialog).findByRole("alert");
    expect(alert).toHaveTextContent(/No pudimos conectar con el asistente/i);
    expect(alert).not.toHaveTextContent("raw internal secret");

    await user.click(within(alert).getByRole("button", { name: "Reintentar" }));
    expect(await within(dialog).findByText(/Recomendación para: Algo de Nolan/)).toBeInTheDocument();
    expect(within(dialog).queryByRole("alert")).not.toBeInTheDocument();
  });

  it("usa aria-modal, atrapa Tab/Shift+Tab dentro del diálogo y restaura el foco al cerrar", async () => {
    const { user } = renderWithProviders("/");

    const trigger = await screen.findByRole("button", { name: "Asistente" });
    await user.click(trigger);

    const dialog = screen.getByRole("dialog", { name: "Asistente cinéfilo" });
    expect(dialog).toHaveAttribute("aria-modal", "true");

    const closeBtn = within(dialog).getByRole("button", { name: "Cerrar asistente" });
    const input = within(dialog).getByRole("textbox");
    await waitFor(() => expect(input).toHaveFocus());

    // Desde el primer foco (botón cerrar), Shift+Tab salta al último elemento enfocable (el textarea, ya que Enviar está deshabilitado).
    closeBtn.focus();
    await user.tab({ shift: true });
    expect(document.activeElement).toBe(input);

    // Desde el último elemento enfocable, Tab vuelve al primero (botón cerrar).
    await user.tab();
    expect(document.activeElement).toBe(closeBtn);

    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(document.activeElement).toBe(trigger);
  });

  it("si el usuario envía otro mensaje tras un 503 en lugar de reintentar, reemplaza el turno fallido y no duplica role user", async () => {
    mockBackend.failNext("POST", "/api/chat", { status: 503, code: "dependency_unavailable", message: "down" });
    const { user } = renderWithProviders("/");

    await user.click(await screen.findByRole("button", { name: "Asistente" }));
    const dialog = screen.getByRole("dialog", { name: "Asistente cinéfilo" });
    const input = within(dialog).getByRole("textbox");

    await user.type(input, "Mensaje fallido{Enter}");
    expect(await within(dialog).findByRole("alert")).toBeInTheDocument();

    await user.type(input, "Segundo intento{Enter}");
    expect(await within(dialog).findByText(/Recomendación para: Segundo intento/)).toBeInTheDocument();
    expect(within(dialog).queryByText("Mensaje fallido")).not.toBeInTheDocument();

    const requests = mockBackend.requests("POST", "/api/chat");
    expect(requests).toHaveLength(2);
    expect(requests[1]?.body).toMatchObject({ message: "Segundo intento" });
    expect((requests[1]?.body as { history?: unknown[] } | undefined)?.history).toBeUndefined();
  });

  it("usa voseo rioplatense en las sugerencias iniciales", async () => {
    const { user } = renderWithProviders("/", { userId: "usr_0042" });
    await user.click(await screen.findByRole("button", { name: "Asistente" }));

    const dialog = screen.getByRole("dialog", { name: "Asistente cinéfilo" });
    expect(within(dialog).getByRole("button", { name: "Recomendame ciencia ficción de los 90 con un giro inesperado" })).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "Recomendame algo según mis gustos" })).toBeInTheDocument();
  });

  it("habilita el asistente según features.chat y no según features.recommendations", async () => {
    server.use(
      http.get("/api/status", () =>
        HttpResponse.json({
          state: "indexed",
          features: { vote: true, recommendations: false, chat: true },
        }),
      ),
    );
    const { user } = renderWithProviders("/");
    await user.click(await screen.findByRole("button", { name: "Asistente" }));

    const dialog = screen.getByRole("dialog", { name: "Asistente cinéfilo" });
    expect(within(dialog).getByRole("textbox")).toBeEnabled();
  });
});
