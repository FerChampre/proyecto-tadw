import { screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { useRecommendations } from "../api/queries";
import { useActiveUser, USER_STORAGE_KEY } from "../state/activeUser";
import { mockBackend } from "../test/mockBackend";
import { renderWithProviders } from "../test/render";
import { UserSelector } from "./UserSelector";

const combobox = () => screen.getByRole("combobox", { name: "Usuario activo" });
const options = () => within(screen.getByRole("listbox", { name: "Usuarios" })).queryAllByRole("option");
/** El botón del encabezado: "Elegir usuario" sin usuario, "Usuario activo: <nombre>" con uno (spec §5.5). */
const trigger = () => screen.getByRole("button", { name: /^(Elegir usuario|Usuario activo: )/ });
const openPanel = async (user: { click: (element: Element) => Promise<void> }) => {
  await user.click(trigger());
  expect(combobox()).toHaveFocus();
};

/** Lo que verían "Recomendadas para vos" y el formulario: el usuario activo y sus recomendaciones. */
function ActiveUserProbe() {
  const { userId, user } = useActiveUser();
  const recommendations = useRecommendations(userId);
  return (
    <p data-testid="probe">
      {userId ? `${user?.user_name ?? "?"} (${userId})` : "sin usuario"}
      {recommendations.data ? ` · ${recommendations.data.items.length} recomendaciones` : ""}
    </p>
  );
}

function renderSelector(options: Parameters<typeof renderWithProviders>[1] = {}) {
  return renderWithProviders(
    <>
      <UserSelector />
      <ActiveUserProbe />
    </>,
    options,
  );
}

describe("usuario activo y selector (spec §6)", () => {
  it("U1: en la primera visita no hay usuario elegido ni 'Mis reseñas'", async () => {
    renderWithProviders("/");
    await waitFor(() => expect(mockBackend.requests("GET", "/api/users")).toHaveLength(1));
    // En la pantalla completa, "Recomendadas para vos" también ofrece "Elegir usuario": se mira el del encabezado.
    const headerTrigger = within(screen.getByRole("banner")).getByRole("button", { name: "Elegir usuario" });
    expect(headerTrigger).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("combobox", { name: "Usuario activo" })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Mis reseñas" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Quitar usuario" })).not.toBeInTheDocument();
  });

  it("U2: escribir 'perez' o '0042' muestra los usuarios que coinciden, por nombre o por ID y sin acentos", async () => {
    const { user } = renderSelector();
    await openPanel(user);
    await user.type(combobox(), "perez");
    await waitFor(() => expect(options().length).toBeGreaterThan(0));
    const names = options().map((option) => option.textContent ?? "");
    expect(names).toContain("Nathan Perez usr_0001");
    expect(names).toContain("Lucía Pérez usr_0100");
    expect(names.every((name) => /p[eé]rez/i.test(name))).toBe(true);

    await user.clear(combobox());
    await user.type(combobox(), "0042");
    expect(options().map((option) => option.textContent)).toEqual(["Isabella Sanchez usr_0042"]);
  });

  it("muestra como máximo 50 coincidencias", async () => {
    const { user } = renderSelector();
    await openPanel(user);
    await waitFor(() => expect(options()).toHaveLength(50));
    expect(screen.getByText(/Mostrando 50 de 2\.000/)).toBeInTheDocument();
  });

  it("se maneja con el teclado: Enter abre, flechas, Enter elige y Escape cierra", async () => {
    const { user } = renderSelector();
    trigger().focus();
    await user.keyboard("{Enter}");
    expect(trigger()).toHaveAttribute("aria-expanded", "true");
    expect(combobox()).toHaveFocus();
    await user.type(combobox(), "Pérez");
    await waitFor(() => expect(options().length).toBeGreaterThan(1));
    expect(combobox()).toHaveAttribute("aria-expanded", "true");
    await user.keyboard("{ArrowDown}");
    const second = options()[1]!;
    const secondName = second.querySelector("span > span")!.textContent!;
    expect(combobox()).toHaveAttribute("aria-activedescendant", second.id);
    await user.keyboard("{Enter}");
    // Elegir cierra el panel y devuelve el foco al botón, que ahora nombra al usuario.
    expect(trigger()).toHaveAttribute("aria-expanded", "false");
    expect(trigger()).toHaveFocus();
    expect(trigger()).toHaveAccessibleName(`Usuario activo: ${secondName}`);

    await user.keyboard("{Enter}");
    expect(combobox()).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(trigger()).toHaveAttribute("aria-expanded", "false");
    expect(trigger()).toHaveFocus();
    expect(trigger()).toHaveAccessibleName(`Usuario activo: ${secondName}`);
  });

  it("U3: el usuario elegido se guarda en localStorage y sigue elegido al recargar", async () => {
    const first = renderSelector();
    await openPanel(first.user);
    await first.user.type(combobox(), "0042");
    await first.user.click(await screen.findByRole("option", { name: "Isabella Sanchez usr_0042" }));
    expect(localStorage.getItem(USER_STORAGE_KEY)).toBe("usr_0042");
    first.unmount();

    renderSelector();
    expect(await screen.findByText("Isabella Sanchez (usr_0042) · 12 recomendaciones")).toBeInTheDocument();
    expect(trigger()).toHaveAccessibleName("Usuario activo: Isabella Sanchez");
  });

  it("el usuario guardado se usa enseguida, sin esperar a la lista", async () => {
    const release = mockBackend.pause("GET", "/api/users");
    renderSelector({ userId: "usr_0042" });
    expect(screen.getByTestId("probe")).toHaveTextContent("? (usr_0042)");
    expect(await screen.findByText("? (usr_0042) · 12 recomendaciones")).toBeInTheDocument();
    expect(trigger()).toHaveAccessibleName("Usuario activo: usr_0042");
    release();
    expect(await screen.findByText("Isabella Sanchez (usr_0042) · 12 recomendaciones")).toBeInTheDocument();
  });

  it("U4: un user_id guardado que no está en la lista se descarta", async () => {
    mockBackend.setUsers(mockBackend.db.users.filter((candidate) => candidate.user_id !== "usr_0042"));
    renderSelector({ userId: "usr_0042" });
    await waitFor(() => expect(screen.getByTestId("probe")).toHaveTextContent("sin usuario"));
    expect(localStorage.getItem(USER_STORAGE_KEY)).toBeNull();
    expect(trigger()).toHaveAccessibleName("Elegir usuario");
  });

  it("si un pedido con el usuario activo responde 404, se descarta", async () => {
    mockBackend.failNext("GET", "/api/users/:userId/recommendations", { status: 404, code: "not_found" });
    renderSelector({ userId: "usr_0042" });
    await waitFor(() => expect(screen.getByTestId("probe")).toHaveTextContent("sin usuario"));
    expect(localStorage.getItem(USER_STORAGE_KEY)).toBeNull();
  });

  it("U5: cambiar de usuario vuelve a pedir las recomendaciones para el nuevo", async () => {
    const { user } = renderSelector({ userId: "usr_0042" });
    expect(await screen.findByText(/Isabella Sanchez \(usr_0042\) · 12 recomendaciones/)).toBeInTheDocument();
    await openPanel(user);
    await user.type(combobox(), "usr_0001");
    await user.keyboard("{Enter}");
    expect(await screen.findByText("Nathan Perez (usr_0001) · 12 recomendaciones")).toBeInTheDocument();
    expect(mockBackend.requests("GET", "/api/users/:userId/recommendations").map((request) => request.path)).toEqual([
      "/api/users/usr_0042/recommendations",
      "/api/users/usr_0001/recommendations",
    ]);
  });

  it("tiene una opción para quitar el usuario", async () => {
    const { user } = renderSelector({ userId: "usr_0042" });
    expect(screen.queryByRole("button", { name: "Quitar usuario" })).not.toBeInTheDocument();
    await openPanel(user);
    await user.click(screen.getByRole("button", { name: "Quitar usuario" }));
    expect(screen.getByTestId("probe")).toHaveTextContent("sin usuario");
    expect(localStorage.getItem(USER_STORAGE_KEY)).toBeNull();
    expect(trigger()).toHaveAccessibleName("Elegir usuario");
    expect(trigger()).toHaveFocus();
  });

  it("'Quitar usuario' también se alcanza con el teclado: Tab desde el selector (Q2)", async () => {
    const { user } = renderSelector({ userId: "usr_0042" });
    await user.tab();
    expect(trigger()).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(combobox()).toHaveFocus();
    await user.tab();
    // El panel sigue abierto mientras el foco está adentro.
    expect(screen.getByRole("button", { name: "Quitar usuario" })).toHaveFocus();
    expect(trigger()).toHaveAttribute("aria-expanded", "true");
    await user.keyboard("{Enter}");
    expect(screen.getByTestId("probe")).toHaveTextContent("sin usuario");
  });

  it("con usuario elegido, el encabezado muestra 'Mis reseñas' con el enlace a su página (F6)", async () => {
    renderWithProviders("/", { userId: "usr_0042" });
    expect(await screen.findByRole("link", { name: "Mis reseñas" })).toHaveAttribute("href", "/users/usr_0042");
  });

  it("R2: openUserSelector() abre el selector y le da el foco", async () => {
    function OpenButton() {
      const { openUserSelector } = useActiveUser();
      return <button onClick={openUserSelector}>Elegí un usuario</button>;
    }
    const { user } = renderWithProviders(
      <>
        <UserSelector />
        <OpenButton />
      </>,
    );
    await user.click(screen.getByRole("button", { name: "Elegí un usuario" }));
    expect(combobox()).toHaveFocus();
    expect(combobox()).toHaveAttribute("aria-expanded", "true");
  });
});
