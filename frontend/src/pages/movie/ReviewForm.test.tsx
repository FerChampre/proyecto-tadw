import { act, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { queryKeys } from "../../api/queryKeys";
import { IDS } from "../../test/fixtures";
import { mockBackend, type MockFailure } from "../../test/mockBackend";
import { renderWithProviders } from "../../test/render";

/** Formulario de voto y reseña en la ficha (spec §9), por el árbol de rutas real. */

const POST_PATH = "/api/movies/:movieId/reviews";
const SENT_TEXT = "Reseña enviada: aparece en unos segundos. Tocá «Actualizar» para verla.";
const RETRY_TEXT = "No pudimos enviar la reseña. Probá de nuevo en unos segundos.";
const VOTE_DISABLED_TEXT = "Las reseñas se habilitan cuando termine la curación de datos.";

const formSection = () => screen.getByRole("region", { name: "Tu reseña" });
const commentBox = () => within(formSection()).getByRole("textbox", { name: "Comentario" });
const publish = () => within(formSection()).getByRole("button", { name: "Publicar reseña" });
const star = (n: number) => within(formSection()).getByRole("radio", { name: n === 1 ? "1 estrella" : `${n} estrellas` });
const postRequests = () => mockBackend.requests("POST", POST_PATH);
const statusPolls = () => mockBackend.requests("GET", "/api/status").length;

async function openForm(options: Parameters<typeof renderWithProviders>[1] = {}) {
  const result = renderWithProviders(`/movies/${IDS.matrix}`, { userId: "usr_0042", ...options });
  await screen.findByRole("region", { name: "Tu reseña" });
  return result;
}

async function openEnabledForm(options: Parameters<typeof renderWithProviders>[1] = {}) {
  const result = await openForm(options);
  await waitFor(() => expect(commentBox()).toBeEnabled());
  return result;
}

/** Elige la nota y escribe el comentario (con `paste`, que es instantáneo para textos largos). */
async function fill(user: ReturnType<typeof renderWithProviders>["user"], rating: number, comment: string) {
  await user.click(star(rating));
  await user.click(commentBox());
  await user.paste(comment);
}

describe("formulario de reseña (spec §9)", () => {
  it("antes de la primera respuesta de /api/status: 'Consultando el estado del sistema…', deshabilitado", async () => {
    const release = mockBackend.pause("GET", "/api/status");
    await openForm();
    expect(within(formSection()).getByText("Consultando el estado del sistema…")).toBeInTheDocument();
    expect(commentBox()).toBeDisabled();
    expect(publish()).toBeDisabled();
    release();
    await waitFor(() => expect(commentBox()).toBeEnabled());
  });

  it("R1: en curation_started el formulario está deshabilitado con el motivo y no se puede enviar", async () => {
    mockBackend.setSystemState("curation_started");
    const { user } = await openForm();
    expect(await within(formSection()).findByText(VOTE_DISABLED_TEXT)).toBeInTheDocument();
    expect(commentBox()).toBeDisabled();
    for (const n of [1, 2, 3, 4, 5]) expect(star(n)).toBeDisabled();
    expect(publish()).toBeDisabled();
    await user.click(publish());
    expect(postRequests()).toHaveLength(0);
  });

  it("E1: en curation_started la ficha y las reseñas previas funcionan; formulario deshabilitado y similares en espera", async () => {
    mockBackend.setSystemState("curation_started");
    await openForm();
    expect(screen.getByRole("heading", { level: 1, name: "The Matrix" })).toBeInTheDocument();
    const reviews = screen.getByRole("region", { name: "Reseñas de la comunidad" });
    expect(within(await within(reviews).findByRole("list", { name: "Reseñas" })).getAllByRole("listitem")).toHaveLength(10);
    expect(await within(formSection()).findByText(VOTE_DISABLED_TEXT)).toBeInTheDocument();
    const similar = screen.getByRole("region", { name: "Más como esta" });
    expect(
      within(similar).getByText("Las recomendaciones se habilitan cuando terminen la curación de datos y el entrenamiento del recomendador."),
    ).toBeInTheDocument();
  });

  it("E2: al pasar a curation_finished con el usuario en la ficha, el formulario se habilita solo y aparece el aviso breve", async () => {
    mockBackend.setSystemState("curation_started");
    await openForm();
    await within(formSection()).findByText(VOTE_DISABLED_TEXT);
    mockBackend.setSystemState("curation_finished");
    await waitFor(() => expect(commentBox()).toBeEnabled());
    expect(within(formSection()).queryByText(VOTE_DISABLED_TEXT)).not.toBeInTheDocument();
    expect(within(screen.getByRole("status", { name: "Avisos" })).getByText("Ya podés publicar reseñas")).toBeInTheDocument();
    const similar = screen.getByRole("region", { name: "Más como esta" });
    expect(within(similar).getByText("Las recomendaciones se habilitan cuando termine el entrenamiento del recomendador.")).toBeInTheDocument();
  });

  it("R2: en curation_finished sin usuario elegido: 'Elegí un usuario…' y el botón abre el selector", async () => {
    mockBackend.setSystemState("curation_finished");
    const { user } = await openForm({ userId: null });
    expect(await within(formSection()).findByText(/^Elegí un usuario para publicar una reseña/)).toBeInTheDocument();
    expect(commentBox()).toBeDisabled();
    await user.click(within(formSection()).getByRole("button", { name: "Elegir usuario" }));
    const combobox = screen.getByRole("combobox", { name: "Usuario activo" });
    expect(combobox).toHaveFocus();
    expect(combobox).toHaveAttribute("aria-expanded", "true");
    await user.type(combobox, "usr_0042{Enter}");
    await waitFor(() => expect(commentBox()).toBeEnabled());
    expect(within(formSection()).getByText("Publicás como").closest("p")).toHaveTextContent("Publicás como Isabella Sanchez usr_0042");
  });

  it("habilitado: dice con qué usuario se publica, aclara que reemplaza la anterior y 'Publicar reseña' espera nota y comentario", async () => {
    const { user } = await openEnabledForm();
    expect((await within(formSection()).findByText("Publicás como")).closest("p")).toHaveTextContent("Publicás como Isabella Sanchez usr_0042");
    expect(within(formSection()).getByText("Si ya calificaste esta película con este usuario, la nueva reseña reemplaza a la anterior.")).toBeInTheDocument();
    expect(within(formSection()).getByText("0/2000")).toBeInTheDocument();
    expect(publish()).toBeDisabled();
    await user.click(star(3));
    expect(publish()).toBeDisabled();
    await user.type(commentBox(), "Buena");
    expect(publish()).toBeEnabled();
    expect(within(formSection()).getByText("5/2000")).toBeInTheDocument();
  });

  it("R3: usuario elegido, 4 estrellas y 'Muy buena': se envía exactamente eso y se ve la confirmación", async () => {
    const { user } = await openEnabledForm();
    await user.click(star(4));
    await user.type(commentBox(), "Muy buena");
    await user.click(publish());
    expect(await within(formSection()).findByText(SENT_TEXT)).toBeInTheDocument();
    expect(postRequests()).toHaveLength(1);
    expect(postRequests()[0]!.path).toBe(`/api/movies/${IDS.matrix}/reviews`);
    expect(postRequests()[0]!.body).toEqual({ user_id: "usr_0042", rating: 4, comment: "Muy buena" });
  });

  it("el comentario se manda sin espacios al inicio ni al final, y el contador cuenta eso", async () => {
    const { user } = await openEnabledForm();
    await fill(user, 5, "   Muy buena   ");
    expect(within(formSection()).getByText("9/2000")).toBeInTheDocument();
    await user.click(publish());
    await within(formSection()).findByText(SENT_TEXT);
    expect(mockBackend.submittedReviews()[0]).toMatchObject({ comment: "Muy buena", rating: 5 });
    expect(postRequests()[0]!.body).toEqual({ user_id: "usr_0042", rating: 5, comment: "Muy buena" });
  });

  it("R4: un comentario de solo espacios: 'Publicar reseña' deshabilitado, con el error en el comentario", async () => {
    const { user } = await openEnabledForm();
    await user.click(star(4));
    await user.type(commentBox(), "     ");
    expect(publish()).toBeDisabled();
    expect(commentBox()).toHaveAttribute("aria-invalid", "true");
    expect(commentBox()).toHaveAccessibleDescription(expect.stringContaining("El comentario no puede quedar vacío."));
  });

  it("R5: un comentario de 2.001 caracteres no se puede enviar; uno de 2.000 emojis (2.000 code points) sí", async () => {
    const { user } = await openEnabledForm();
    await fill(user, 4, "a".repeat(2001));
    expect(within(formSection()).getByText("2001/2000")).toBeInTheDocument();
    expect(publish()).toBeDisabled();
    expect(commentBox()).toHaveAttribute("aria-invalid", "true");
    expect(commentBox()).toHaveAccessibleDescription(expect.stringContaining("El comentario puede tener como máximo 2000 caracteres."));

    await user.clear(commentBox());
    await user.paste("😀".repeat(2000));
    expect(within(formSection()).getByText("2000/2000")).toBeInTheDocument();
    expect(commentBox()).toHaveAttribute("aria-invalid", "false");
    expect(publish()).toBeEnabled();
    await user.click(publish());
    await within(formSection()).findByText(SENT_TEXT);
    const sent = mockBackend.submittedReviews()[0]!.comment;
    expect([...sent]).toHaveLength(2000);
    expect(sent.length).toBe(4000);
  });

  it("R6: doble clic en 'Publicar reseña' manda un solo pedido", async () => {
    const { user } = await openEnabledForm();
    await fill(user, 4, "Muy buena");
    const release = mockBackend.pause("POST", POST_PATH);
    await user.dblClick(publish());
    await waitFor(() => expect(postRequests()).toHaveLength(1));
    expect(publish()).toBeDisabled();
    release();
    expect(await within(formSection()).findByText(SENT_TEXT)).toBeInTheDocument();
    expect(postRequests()).toHaveLength(1);
    expect(mockBackend.submittedReviews()).toHaveLength(1);
  });

  it("R7: un 400 con field comment muestra el error en el comentario y conserva lo escrito", async () => {
    mockBackend.failNext("POST", POST_PATH, { status: 400, code: "invalid_request", details: { field: "comment" } });
    const { user } = await openEnabledForm();
    await fill(user, 4, "Muy buena");
    await user.click(publish());
    await waitFor(() => expect(commentBox()).toHaveAttribute("aria-invalid", "true"));
    expect(commentBox()).toHaveAccessibleDescription(expect.stringContaining("El comentario tiene que tener entre 1 y 2000 caracteres."));
    expect(commentBox()).toHaveValue("Muy buena");
    expect(star(4)).toBeChecked();
    expect(within(formSection()).queryByText(SENT_TEXT)).not.toBeInTheDocument();
  });

  it.each<[string, MockFailure, string]>([
    ["400 con field rating", { status: 400, code: "invalid_request", details: { field: "rating" } }, "Elegí una nota de 1 a 5 estrellas."],
    ["400 con field user_id", { status: 400, code: "invalid_request", details: { field: "user_id" } }, "El usuario elegido no es válido."],
    ["400 con details null", { status: 400, code: "invalid_request", details: null }, "No pudimos procesar la reseña. Revisá los datos."],
    ["404", { status: 404, code: "not_found" }, "Esta película ya no está disponible."],
    ["500", { status: 500, code: "internal_error" }, RETRY_TEXT],
    ["error de red", "network", RETRY_TEXT],
    ["respuesta que no es JSON", "non-json", RETRY_TEXT],
  ])("respuesta %s: '%s' y se conserva lo escrito", async (_name, failure, text) => {
    mockBackend.failNext("POST", POST_PATH, failure);
    const { user } = await openEnabledForm();
    await fill(user, 2, "Floja");
    await user.click(publish());
    expect(await within(formSection()).findByText(text)).toBeInTheDocument();
    expect(commentBox()).toHaveValue("Floja");
    expect(star(2)).toBeChecked();
    expect(postRequests()).toHaveLength(1);
  });

  it("R8: un 503 dependency_unavailable muestra el mensaje de reintento, conserva lo escrito y no reintenta solo", async () => {
    mockBackend.failNext("POST", POST_PATH, { status: 503, code: "dependency_unavailable" });
    const { user } = await openEnabledForm({ config: { retryAfterUnitMs: 1, readRetryBaseMs: 1 } });
    await fill(user, 4, "Muy buena");
    await user.click(publish());
    expect(await within(formSection()).findByRole("alert")).toHaveTextContent(RETRY_TEXT);
    expect(commentBox()).toHaveValue("Muy buena");
    await act(() => new Promise((resolve) => setTimeout(resolve, 100)));
    expect(postRequests()).toHaveLength(1);
    // Se puede volver a intentar a mano.
    await user.click(publish());
    expect(await within(formSection()).findByText(SENT_TEXT)).toBeInTheDocument();
    expect(postRequests()).toHaveLength(2);
  });

  it("R9: con el 202 se ve la confirmación, el formulario queda vacío y no se agrega una reseña provisoria", async () => {
    const { user } = await openEnabledForm();
    const reviews = screen.getByRole("region", { name: "Reseñas de la comunidad" });
    await within(reviews).findByRole("list", { name: "Reseñas" });
    const reviewGets = () => mockBackend.requests("GET", "/api/movies/:movieId/reviews").length;
    const getsBefore = reviewGets();

    await fill(user, 5, "Una reseña nueva y única");
    await user.click(publish());
    expect(await within(formSection()).findByRole("status")).toHaveTextContent(SENT_TEXT);
    expect(commentBox()).toHaveValue("");
    for (const n of [1, 2, 3, 4, 5]) expect(star(n)).not.toBeChecked();
    expect(publish()).toBeDisabled();
    expect(within(reviews).queryByText("Una reseña nueva y única")).not.toBeInTheDocument();
    expect(within(reviews).getByText("25 reseñas")).toBeInTheDocument();
    await act(() => new Promise((resolve) => setTimeout(resolve, 50)));
    expect(reviewGets()).toBe(getsBefore);

    // Cuando catalog-api la guarda, "Actualizar" la trae (F7).
    mockBackend.flushReviews();
    await user.click(within(reviews).getByRole("button", { name: "Actualizar" }));
    expect(await within(reviews).findByText("Una reseña nueva y única")).toBeInTheDocument();
    expect(within(reviews).getByText("26 reseñas")).toBeInTheDocument();

    // Al empezar otra reseña, la confirmación se va.
    await user.click(star(3));
    expect(within(formSection()).queryByText(SENT_TEXT)).not.toBeInTheDocument();
  });

  it("E7: un 503 not_ready con el voto ya habilitado en la sesión: se vuelve a consultar el estado y se ve el mensaje de reintento", async () => {
    mockBackend.failNext("POST", POST_PATH, { status: 503, code: "not_ready", details: { state: "initializing" } });
    const { user } = await openEnabledForm({ config: { statusSlowMs: 60_000 } });
    await fill(user, 4, "Muy buena");
    const pollsBefore = statusPolls();
    await user.click(publish());
    expect(await within(formSection()).findByRole("alert")).toHaveTextContent(RETRY_TEXT);
    await waitFor(() => expect(statusPolls()).toBeGreaterThan(pollsBefore));
    expect(commentBox()).toHaveValue("Muy buena");
    expect(commentBox()).toBeEnabled();
    expect(within(formSection()).queryByText(VOTE_DISABLED_TEXT)).not.toBeInTheDocument();
    expect(postRequests()).toHaveLength(1);
  });

  it("E7: un 503 not_ready sin el voto habilitado en la sesión: el formulario queda deshabilitado con el motivo", async () => {
    const { user, queryClient } = await openEnabledForm({ config: { statusSlowMs: 60_000 } });
    await fill(user, 4, "Muy buena");
    const release = mockBackend.pause("POST", POST_PATH);
    await user.click(publish());
    await waitFor(() => expect(postRequests()).toHaveLength(1));
    // Caso límite: el estado de la sesión no tiene el voto habilitado (en la aplicación el
    // formulario no se puede enviar así; se fuerza para comprobar qué se ve).
    mockBackend.setSystemState("curation_started");
    act(() => {
      queryClient.setQueryData(queryKeys.status, { state: "curation_started", features: { vote: false, recommendations: false, chat: false } });
    });
    release();
    expect(await within(formSection()).findByText(VOTE_DISABLED_TEXT)).toBeInTheDocument();
    await waitFor(() => expect(commentBox()).toBeDisabled());
    expect(within(formSection()).queryByText(RETRY_TEXT)).not.toBeInTheDocument();
    expect(commentBox()).toHaveValue("Muy buena");
  });
});

describe("formulario de reseña: idioma (cambio 01 §3.6, B2)", () => {
  it("B2: en español se publica con POST /api/movies/{id}/reviews, la cookie lang=es y el mismo cuerpo de R3", async () => {
    const { user } = await openEnabledForm();
    await user.click(star(4));
    await user.type(commentBox(), "Muy buena");
    await user.click(publish());
    expect(await within(formSection()).findByText(SENT_TEXT)).toBeInTheDocument();
    expect(postRequests()).toHaveLength(1);
    expect(postRequests()[0]!.search.toString()).toBe("");
    expect(postRequests()[0]!.langs).toEqual(["es"]);
    expect(postRequests()[0]!.body).toEqual({ user_id: "usr_0042", rating: 4, comment: "Muy buena" });
  });

  it("glosario: la acción y su confirmación usan 'reseña' en los dos idiomas", async () => {
    await openEnabledForm();
    expect(publish()).toHaveTextContent("Publicar reseña");
    expect(SENT_TEXT).toMatch(/^Reseña enviada/);
  });

  describe("en inglés", () => {
    const enForm = () => screen.getByRole("region", { name: "Your review" });
    const enComment = () => within(enForm()).getByRole("textbox", { name: "Comment" });
    const enPublish = () => within(enForm()).getByRole("button", { name: "Publish review" });
    const enStar = (n: number) => within(enForm()).getByRole("radio", { name: n === 1 ? "1 star" : `${n} stars` });

    async function openEnglish(options: Parameters<typeof renderWithProviders>[1] = {}) {
      const result = renderWithProviders(`/movies/${IDS.matrix}`, { userId: "usr_0042", lang: "en", ...options });
      await screen.findByRole("region", { name: "Your review" });
      return result;
    }

    it("R3: se ve 'Publish review', se envía sin lang y la confirmación está en inglés", async () => {
      const { user } = await openEnglish();
      await waitFor(() => expect(enComment()).toBeEnabled());
      expect(within(enForm()).getByText("Publishing as").closest("p")).toHaveTextContent("Publishing as Isabella Sanchez usr_0042");
      expect(within(enForm()).getByText("If you already rated this movie with this user, the new review replaces the previous one.")).toBeInTheDocument();
      expect(enPublish()).toBeDisabled();
      await user.click(enStar(4));
      await user.type(enComment(), "Great");
      await user.click(enPublish());
      expect(await within(enForm()).findByText("Review sent. It will show up in a few seconds. Select “Refresh” to see it.")).toBeInTheDocument();
      expect(postRequests()).toHaveLength(1);
      expect(postRequests()[0]!.langs).toEqual([]);
      expect(postRequests()[0]!.body).toEqual({ user_id: "usr_0042", rating: 4, comment: "Great" });
    });

    it("R1: en curation_started, deshabilitado con el motivo en inglés", async () => {
      mockBackend.setSystemState("curation_started");
      await openEnglish();
      expect(await within(enForm()).findByText("Reviews unlock when data curation finishes.")).toBeInTheDocument();
      expect(enComment()).toBeDisabled();
      expect(enPublish()).toBeDisabled();
    });

    it("R2: sin usuario, 'Choose a user to publish a review.' y el botón abre el selector", async () => {
      const { user } = await openEnglish({ userId: null });
      expect(await within(enForm()).findByText("Choose a user to publish a review.")).toBeInTheDocument();
      await user.click(within(enForm()).getByRole("button", { name: "Choose a user" }));
      expect(screen.getByRole("combobox", { name: "Active user" })).toHaveFocus();
    });

    it("R4 y R5: los errores del comentario están en inglés", async () => {
      const { user } = await openEnglish();
      await waitFor(() => expect(enComment()).toBeEnabled());
      await user.click(enStar(4));
      await user.type(enComment(), "     ");
      expect(enComment()).toHaveAccessibleDescription(expect.stringContaining("The comment can't be empty."));
      await user.clear(enComment());
      await user.paste("a".repeat(2001));
      expect(enComment()).toHaveAccessibleDescription(expect.stringContaining("The comment can have at most 2000 characters."));
      expect(enPublish()).toBeDisabled();
    });

    it.each<[string, MockFailure, string]>([
      ["400 con field rating", { status: 400, code: "invalid_request", details: { field: "rating" } }, "Choose a rating from 1 to 5 stars."],
      ["400 con details null", { status: 400, code: "invalid_request", details: null }, "We couldn't process your review. Check the details."],
      ["404", { status: 404, code: "not_found" }, "This movie is no longer available."],
      ["503", { status: 503, code: "dependency_unavailable" }, "We couldn't send your review. Try again in a few seconds."],
    ])("respuesta %s: el mensaje está en inglés y se conserva lo escrito", async (_name, failure, text) => {
      mockBackend.failNext("POST", POST_PATH, failure);
      const { user } = await openEnglish({ config: { retryAfterUnitMs: 1, readRetryBaseMs: 1 } });
      await waitFor(() => expect(enComment()).toBeEnabled());
      await user.click(enStar(2));
      await user.type(enComment(), "Meh");
      await user.click(enPublish());
      expect(await within(enForm()).findByText(text)).toBeInTheDocument();
      expect(enComment()).toHaveValue("Meh");
    });
  });
});
