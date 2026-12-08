import { screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { SystemState } from "../../api/types";
import { LOCALES } from "../../i18n/lang";
import { formatDateTime } from "../../lib/format";
import { IDS, makeAuditRecord } from "../../test/fixtures";
import { mockBackend } from "../../test/mockBackend";
import { renderWithProviders } from "../../test/render";

const LAST_RECORD_AT = "2026-12-06T06:18:18.751Z";
const DOCUMENT_ERROR = "Tiene que ser un ID de 24 caracteres hexadecimales (0-9 y a-f).";

const summary = () => screen.getByRole("region", { name: "Resumen" });
const explorer = () => screen.getByRole("region", { name: "Explorador de registros" });

/** Valor de una tarjeta del resumen ("Registros", "Último registro", "Resueltos por el LLM"). */
function stat(name: string): string | null | undefined {
  return within(summary()).getByText(name, { selector: "dt" }).nextElementSibling?.textContent;
}

/** Filas de registros del explorador (cada una tiene su botón de detalle). */
function recordRows(): HTMLElement[] {
  const table = within(explorer()).queryByRole("table");
  if (!table) return [];
  return within(table)
    .queryAllByRole("button", { name: "Ver detalle del registro" })
    .map((button) => button.closest("tr")!);
}

/** Pedidos del explorador (20 por página); el total del LLM usa `page_size=1`. */
function explorerRequests() {
  return mockBackend.requests("GET", "/api/audit/records").filter((request) => request.search.get("page_size") === "20");
}

function lastExplorerQuery(): Record<string, string> {
  return Object.fromEntries(explorerRequests().at(-1)!.search);
}

async function waitForRows(count: number) {
  await waitFor(() => expect(recordRows()).toHaveLength(count));
}

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

describe("Auditoría (spec §11)", () => {
  it("A2: entrar a /audit por URL muestra el resumen y la primera página del explorador", async () => {
    renderWithProviders("/audit");

    expect(await screen.findByRole("heading", { level: 1, name: "Auditoría de la curación" })).toBeInTheDocument();
    expect(document.title).toBe("Auditoría · DCIC-Flix26");
    await waitFor(() => expect(document.head.querySelector('meta[name="robots"]')).toHaveAttribute("content", "noindex"));

    // Resumen: total, último registro (hora local), cuántos resolvió el LLM y una fila por (categoría, acción).
    await waitFor(() => expect(stat("Registros")).toBe("32"));
    expect(stat("Último registro")).toBe(formatDateTime(LAST_RECORD_AT, LOCALES.es));
    expect(stat("Último registro")?.replace(/\s/g, " ")).toBe("6 dic 2026, 3:18 a. m.");
    await waitFor(() => expect(stat("Resueltos por el LLM")).toBe("6"));
    const rows = within(summary()).getAllByRole("button", { name: /registros?$/ });
    expect(rows).toHaveLength(15);
    // Por cantidad y, a igual cantidad, por etiqueta.
    expect(rows.slice(0, 3).map((row) => row.getAttribute("aria-label"))).toEqual([
      "Nota faltante, imputado: 3 registros",
      "Nota fuera de rango, imputado: 3 registros",
      "Año inválido, normalizado: 2 registros",
    ]);
    expect(within(summary()).getByText(/Las cantidades son registros, no documentos/)).toBeInTheDocument();

    // Explorador: primera página de 20, el más reciente primero.
    await waitForRows(20);
    const first = recordRows()[0];
    expect(within(first).getByText(formatDateTime(LAST_RECORD_AT, LOCALES.es)!)).toBeInTheDocument();
    expect(within(first).getByText("Comentario basura")).toBeInTheDocument();
    expect(within(first).getByText("Normalizado")).toBeInTheDocument();
    expect(within(first).getByText("Reseñas")).toBeInTheDocument();
    expect(within(first).getByText("6af3753f68313c9a2da18a2b")).toBeInTheDocument();
    expect(within(first).getByText("comment")).toBeInTheDocument();
    expect(within(first).getByText("Regla")).toBeInTheDocument();
    expect(within(explorer()).getByText("Página 1 de 2")).toBeInTheDocument();
    expect(lastExplorerQuery()).toEqual({ page: "1", page_size: "20" });
  });

  it("A3: filtrar por origen 'LLM' muestra solo registros imputados con su justificación; el total coincide con el del resumen", async () => {
    const { user, router } = renderWithProviders("/audit");
    await waitForRows(20);
    await waitFor(() => expect(stat("Resueltos por el LLM")).toBe("6"));

    await user.selectOptions(within(explorer()).getByLabelText("Origen"), "LLM");
    expect(router.state.location.search).toBe("?source=llm");
    await waitForRows(6);
    expect(lastExplorerQuery()).toEqual({ source: "llm", page: "1", page_size: "20" });
    expect(within(explorer()).getByText("6 registros")).toBeInTheDocument();
    expect(stat("Resueltos por el LLM")).toBe("6");

    for (const row of recordRows()) {
      expect(within(row).getByText("Imputado")).toBeInTheDocument();
      expect(within(row).getByText("LLM")).toBeInTheDocument();
      await user.click(within(row).getByRole("button", { name: "Ver detalle del registro" }));
    }
    expect(within(explorer()).getAllByText("Justificación del LLM")).toHaveLength(6);
    expect(within(explorer()).getByText(/doesn't leave a lasting impression/)).toBeInTheDocument();
  });

  it("A4: clic en la fila 'Película duplicada, fusionado' filtra el explorador por category=duplicate_movie&action=merged", async () => {
    const { user, router } = renderWithProviders("/audit?source=rule&page=2");
    await waitForRows(6);

    const row = await within(summary()).findByRole("button", { name: /^Película duplicada, fusionado/ });
    expect(row).toHaveAttribute("aria-pressed", "false");
    await user.click(row);

    expect(router.state.location.search).toBe("?category=duplicate_movie&action=merged");
    await waitForRows(2);
    expect(lastExplorerQuery()).toEqual({ category: "duplicate_movie", action: "merged", page: "1", page_size: "20" });
    expect(within(explorer()).getByLabelText("Categoría")).toHaveValue("duplicate_movie");
    expect(within(explorer()).getByLabelText("Acción")).toHaveValue("merged");
    expect(within(explorer()).getByLabelText("Origen")).toHaveValue("");
    expect(row).toHaveAttribute("aria-pressed", "true");
    for (const record of recordRows()) {
      expect(within(record).getByText("Película duplicada")).toBeInTheDocument();
      expect(within(record).getByText("Fusionado")).toBeInTheDocument();
    }
  });

  it("A5: al expandir un registro con before 999 y after 3 se ven 'Antes: 999', 'Después: 3' y la justificación", async () => {
    mockBackend.setAuditRecords([
      makeAuditRecord({
        category: "rating_out_of_range",
        action: "imputed",
        collection: "reviews",
        document_id: "6af3753f68313c9a2da189bb",
        field: "rating",
        before: 999,
        after: 3,
        source: "llm",
        justification: "Es tibia: no deja huella, pero se deja ver.",
        llm_input: "Not bad, but it doesn't leave a lasting impression.\nWatchable.",
      }),
    ]);
    const { user } = renderWithProviders("/audit");
    await waitForRows(1);
    const toggle = within(recordRows()[0]).getByRole("button", { name: "Ver detalle del registro" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("group", { name: "Antes" })).not.toBeInTheDocument();

    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(within(screen.getByRole("group", { name: "Antes" })).getByText("999")).toBeInTheDocument();
    expect(within(screen.getByRole("group", { name: "Después" })).getByText("3")).toBeInTheDocument();
    expect(screen.getByText("Es tibia: no deja huella, pero se deja ver.")).toBeInTheDocument();
    // La reseña que leyó el LLM, tal cual (con su salto de línea), para poder juzgar la nota.
    const review = screen.getByText((_, element) => element?.tagName === "BLOCKQUOTE" && element.textContent === "Not bad, but it doesn't leave a lasting impression.\nWatchable.");
    expect(review.closest("figure")).toHaveTextContent("Reseña que calificó el LLM");

    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("group", { name: "Antes" })).not.toBeInTheDocument();
  });

  it("A5: los textos van entre comillas, los objetos como JSON con sangría y null como '—'", async () => {
    mockBackend.setAuditRecords([
      makeAuditRecord({ record_id: "a", field: "title", before: "Jeruzalem ", after: "Jeruzalem", occurred_at: "2026-12-06T06:00:03Z" }),
      makeAuditRecord({
        record_id: "b",
        category: "orphan_review",
        action: "deleted",
        collection: "reviews",
        field: null,
        before: { id: "6af3753f68313c9a2da18b96", rating: 2, user_email: "morgan@uns.edu.ar" },
        after: null,
        occurred_at: "2026-12-06T06:00:02Z",
      }),
    ]);
    const { user } = renderWithProviders("/audit");
    await waitForRows(2);
    const [title, orphan] = recordRows();

    await user.click(within(title).getByRole("button", { name: "Ver detalle del registro" }));
    expect(within(screen.getByRole("group", { name: "Antes" })).getByText('"Jeruzalem "')).toBeInTheDocument();
    expect(within(screen.getByRole("group", { name: "Después" })).getByText('"Jeruzalem"')).toBeInTheDocument();
    await user.click(within(title).getByRole("button", { name: "Ver detalle del registro" }));

    await user.click(within(orphan).getByRole("button", { name: "Ver detalle del registro" }));
    const before = within(screen.getByRole("group", { name: "Antes" })).getByText(/user_email/);
    expect(before.textContent).toBe('{\n  "id": "6af3753f68313c9a2da18b96",\n  "rating": 2,\n  "user_email": "morgan@uns.edu.ar"\n}');
    expect(within(screen.getByRole("group", { name: "Después" })).getByText("—")).toBeInTheDocument();
    // Un registro de regla no tiene justificación ni reseña del LLM (el comentario va en "Antes").
    expect(screen.queryByText("Justificación del LLM")).not.toBeInTheDocument();
    expect(screen.queryByText("Reseña que calificó el LLM")).not.toBeInTheDocument();
  });

  it("A6: document_id 'abc' da error en el campo y no se pide; uno válido en mayúsculas se pide en minúsculas", async () => {
    const { user, router } = renderWithProviders("/audit");
    await waitForRows(20);
    const requestsBefore = explorerRequests().length;
    const field = within(explorer()).getByLabelText("Documento");

    await user.type(field, "abc{Enter}");
    expect(await within(explorer()).findByText(DOCUMENT_ERROR)).toBeInTheDocument();
    expect(field).toHaveAttribute("aria-invalid", "true");
    expect(field).toHaveAccessibleDescription(DOCUMENT_ERROR);
    expect(router.state.location.search).toBe("?document_id=abc");
    await sleep(30);
    expect(explorerRequests()).toHaveLength(requestsBefore);
    expect(mockBackend.requests("GET", "/api/audit/records").filter((request) => request.search.has("document_id"))).toEqual([]);
    expect(recordRows()).toEqual([]);

    const input = within(explorer()).getByLabelText("Documento");
    await user.clear(input);
    await user.type(input, "6AF3753F68313C9A2DA189BB{Enter}");
    await waitForRows(1);
    expect(lastExplorerQuery()).toEqual({ document_id: "6af3753f68313c9a2da189bb", page: "1", page_size: "20" });
    expect(router.state.location.search).toBe("?document_id=6af3753f68313c9a2da189bb");
    expect(within(explorer()).getByLabelText("Documento")).toHaveValue("6af3753f68313c9a2da189bb");
    expect(within(explorer()).getByLabelText("Documento")).not.toHaveAttribute("aria-invalid", "true");
    expect(within(explorer()).queryByText(DOCUMENT_ERROR)).not.toBeInTheDocument();
  });

  it("A6: un document_id inválido en la URL también da el error y no se pide nada", async () => {
    renderWithProviders("/audit?document_id=zzz&source=llm");
    expect(await within(explorer()).findByText(DOCUMENT_ERROR)).toBeInTheDocument();
    expect(within(explorer()).getByLabelText("Documento")).toHaveValue("zzz");
    await waitFor(() => expect(stat("Registros")).toBe("32"));
    await sleep(30);
    expect(explorerRequests()).toEqual([]);
  });

  it.each<SystemState>(["curation_started", "curation_finished"])(
    "A7: con estado %s el total del resumen sube solo; el explorador no se actualiza solo",
    async (state) => {
      mockBackend.setSystemState(state);
      renderWithProviders("/audit");
      await waitFor(() => expect(stat("Registros")).toBe("32"));
      await waitForRows(20);
      expect(within(summary()).getByText("Se actualiza solo mientras avanza la curación.")).toBeInTheDocument();

      mockBackend.addAuditRecords(
        makeAuditRecord({ occurred_at: "2026-12-06T07:00:00.000Z" }),
        makeAuditRecord({ source: "llm", action: "imputed", category: "missing_rating", justification: "x", occurred_at: "2026-12-06T07:00:01.000Z" }),
      );
      await waitFor(() => expect(stat("Registros")).toBe("34"));
      await waitFor(() => expect(stat("Resueltos por el LLM")).toBe("7"));
      expect(stat("Último registro")).toBe(formatDateTime("2026-12-06T07:00:01.000Z", LOCALES.es));
      expect(explorerRequests()).toHaveLength(1);
      expect(within(explorer()).getByText("32 registros")).toBeInTheDocument();
    },
  );

  it("A7: en indexed el resumen no se actualiza solo; 'Actualizar' lo vuelve a pedir, y el del explorador también", async () => {
    const { user } = renderWithProviders("/audit");
    await waitFor(() => expect(stat("Registros")).toBe("32"));
    await waitForRows(20);
    expect(within(summary()).queryByText("Se actualiza solo mientras avanza la curación.")).not.toBeInTheDocument();
    mockBackend.addAuditRecords(makeAuditRecord({ occurred_at: "2026-12-06T07:00:00.000Z" }));
    await sleep(100);
    expect(stat("Registros")).toBe("32");

    await user.click(within(summary()).getByRole("button", { name: "Actualizar" }));
    await waitFor(() => expect(stat("Registros")).toBe("33"));
    expect(within(explorer()).getByText("32 registros")).toBeInTheDocument();

    await user.click(within(explorer()).getByRole("button", { name: "Actualizar" }));
    expect(await within(explorer()).findByText("33 registros")).toBeInTheDocument();
    expect(explorerRequests()).toHaveLength(2);
  });

  it("A8: sin registros: 'Todavía no hay registros de auditoría.'", async () => {
    mockBackend.setAuditRecords([]);
    renderWithProviders("/audit");
    expect(await within(summary()).findByText("Todavía no hay registros de auditoría.")).toBeInTheDocument();
    expect(await within(explorer()).findByText("Todavía no hay registros de auditoría.")).toBeInTheDocument();
    expect(stat("Registros")).toBe("0");
    expect(stat("Último registro")).toBe("—");
    await waitFor(() => expect(stat("Resueltos por el LLM")).toBe("0"));
    expect(within(explorer()).queryByRole("table")).not.toBeInTheDocument();
  });

  it("A8: con filtros y sin resultados: 'No hay registros para estos filtros', con un botón para limpiarlos", async () => {
    const { user, router } = renderWithProviders("/audit?category=missing_title");
    expect(await within(explorer()).findByText("No hay registros para estos filtros")).toBeInTheDocument();
    await user.click(within(explorer()).getByRole("button", { name: "Limpiar filtros" }));
    expect(router.state.location.search).toBe("");
    await waitForRows(20);
  });

  it("A9: si el auditor no responde (503): 'El servicio de auditoría no responde', con 'Reintentar'", async () => {
    mockBackend.failNext("GET", "/api/audit/*", { status: 503, code: "dependency_unavailable" }, Infinity);
    const { user } = renderWithProviders("/audit");

    const summaryAlert = await within(summary()).findByRole("alert");
    expect(summaryAlert).toHaveTextContent("El servicio de auditoría no responde");
    const explorerAlert = await within(explorer()).findByRole("alert");
    expect(explorerAlert).toHaveTextContent("El servicio de auditoría no responde");

    mockBackend.clearFailures();
    await user.click(within(summaryAlert).getByRole("button", { name: "Reintentar" }));
    await waitFor(() => expect(stat("Registros")).toBe("32"));
    await waitFor(() => expect(stat("Resueltos por el LLM")).toBe("6"));
    await user.click(within(explorerAlert).getByRole("button", { name: "Reintentar" }));
    await waitForRows(20);
  });

  it("A9: con la red caída, el mismo mensaje", async () => {
    mockBackend.failNext("GET", "/api/audit/*", "network", Infinity);
    renderWithProviders("/audit");
    expect(await within(summary()).findByRole("alert")).toHaveTextContent("El servicio de auditoría no responde");
  });

  it("§11: los filtros inválidos de la URL no llegan al backend; si un parámetro se repite, vale el primero", async () => {
    renderWithProviders("/audit?category=inventada&source=llm&source=rule&collection=reviews&page=abc&action=Merged&extra=1");
    await waitForRows(6);
    expect(lastExplorerQuery()).toEqual({ collection: "reviews", source: "llm", page: "1", page_size: "20" });
    expect(within(explorer()).getByLabelText("Categoría")).toHaveValue("");
    expect(within(explorer()).getByLabelText("Acción")).toHaveValue("");
    expect(within(explorer()).getByLabelText("Colección")).toHaveValue("reviews");
    expect(within(explorer()).getByLabelText("Origen")).toHaveValue("llm");
  });

  it("§11: los filtros se combinan y van en la URL; cambiar uno vuelve a la página 1", async () => {
    const { user, router } = renderWithProviders("/audit?page=2");
    await waitForRows(12);

    await user.selectOptions(within(explorer()).getByLabelText("Colección"), "Reseñas");
    expect(router.state.location.search).toBe("?collection=reviews");
    await user.selectOptions(within(explorer()).getByLabelText("Acción"), "Eliminado");
    expect(router.state.location.search).toBe("?action=deleted&collection=reviews");
    await waitForRows(6);
    expect(lastExplorerQuery()).toEqual({ action: "deleted", collection: "reviews", page: "1", page_size: "20" });

    // Las 16 categorías, las 5 acciones, las 2 colecciones y los 2 orígenes, más "todas".
    expect(within(within(explorer()).getByLabelText("Categoría")).getAllByRole("option")).toHaveLength(17);
    expect(within(within(explorer()).getByLabelText("Acción")).getAllByRole("option")).toHaveLength(6);
    expect(within(within(explorer()).getByLabelText("Colección")).getAllByRole("option")).toHaveLength(3);
    expect(within(within(explorer()).getByLabelText("Origen")).getAllByRole("option").map((option) => option.textContent)).toEqual([
      "Todos los orígenes",
      "Regla",
      "LLM",
    ]);

    // "Atrás" vuelve al filtro anterior.
    await router.navigate(-1);
    await waitFor(() => expect(within(explorer()).getByLabelText("Acción")).toHaveValue(""));
  });

  it("§11: paginación del explorador, 20 por página, con la página en la URL", async () => {
    const { user, router } = renderWithProviders("/audit");
    await waitForRows(20);
    await user.click(within(explorer()).getByRole("button", { name: "Siguiente" }));
    expect(router.state.location.search).toBe("?page=2");
    await waitForRows(12);
    expect(lastExplorerQuery()).toEqual({ page: "2", page_size: "20" });
    expect(within(explorer()).getByText("Página 2 de 2")).toBeInTheDocument();
  });

  it("§11: una página que no existe dice 'Esta página no existe'", async () => {
    const { user } = renderWithProviders("/audit?page=9");
    expect(await within(explorer()).findByText("Esta página no existe")).toBeInTheDocument();
    await user.click(within(explorer()).getByRole("button", { name: "Ir a la página 1" }));
    await waitForRows(20);
  });

  it("§11: el documento de una película enlaza a su ficha; el de una reseña no", async () => {
    mockBackend.setAuditRecords([
      makeAuditRecord({ record_id: "m", collection: "movies", document_id: IDS.matrix, occurred_at: "2026-12-06T06:00:02Z" }),
      makeAuditRecord({ record_id: "r", collection: "reviews", category: "spam_comment", document_id: "6af3753f68313c9a2da18a2b", occurred_at: "2026-12-06T06:00:01Z" }),
    ]);
    renderWithProviders("/audit");
    await waitForRows(2);
    const [movie, review] = recordRows();
    expect(within(movie).getByRole("link", { name: IDS.matrix })).toHaveAttribute("href", `/movies/${IDS.matrix}`);
    expect(within(review).getByText("6af3753f68313c9a2da18a2b")).toBeInTheDocument();
    expect(within(review).queryByRole("link")).not.toBeInTheDocument();
  });

  it("§11: no enlaza a la ficha de una película que el registro eliminó (borrada o copia fusionada)", async () => {
    const copy = "573a13a4f29313caabd10527";
    const untitled = "573a13a4f29313caabd10528";
    mockBackend.setAuditRecords([
      // Copia fusionada: ya no existe; el detalle enlaza a la que se conservó.
      makeAuditRecord({ record_id: "copy", category: "duplicate_movie", action: "merged", document_id: copy, field: null, before: { id: copy }, after: IDS.matrix, occurred_at: "2026-12-06T06:00:04Z" }),
      // Campo completado en la que se conservó: existe, así que enlaza.
      makeAuditRecord({ record_id: "kept", category: "duplicate_movie", action: "merged", document_id: IDS.matrix, field: "fullplot", before: null, after: "Plot.", occurred_at: "2026-12-06T06:00:03Z" }),
      makeAuditRecord({ record_id: "untitled", category: "missing_title", action: "deleted", document_id: untitled, field: null, before: { id: untitled }, after: null, occurred_at: "2026-12-06T06:00:02Z" }),
    ]);
    const { user } = renderWithProviders("/audit");
    await waitForRows(3);
    const [merged, completed, deleted] = recordRows();

    for (const [row, id] of [[merged, copy], [deleted, untitled]] as const) {
      expect(within(row).queryByRole("link")).not.toBeInTheDocument();
      expect(within(row).getByText(id)).toHaveAttribute("title", "Esta película se eliminó: ya no tiene ficha.");
    }
    expect(within(completed).getByRole("link", { name: IDS.matrix })).toHaveAttribute("href", `/movies/${IDS.matrix}`);

    // El enlace útil de la copia es el de la película que se conservó, en el detalle.
    await user.click(within(merged).getByRole("button", { name: "Ver detalle del registro" }));
    const detail = merged.nextElementSibling as HTMLElement;
    expect(within(detail).getByRole("link", { name: IDS.matrix })).toHaveAttribute("href", `/movies/${IDS.matrix}`);
  });

  it("§11: un código desconocido se muestra tal cual y su fila del resumen no filtra", async () => {
    mockBackend.setAuditRecords([makeAuditRecord({ category: "future_category", action: "exploded" })]);
    renderWithProviders("/audit");
    await waitForRows(1);
    expect(within(recordRows()[0]).getByText("future_category")).toBeInTheDocument();
    expect(within(recordRows()[0]).getByText("exploded")).toBeInTheDocument();
    // En el resumen, la categoría y la acción son dos elementos (sin "·"), cada uno tal cual.
    expect(within(summary()).getByText("future_category")).toBeInTheDocument();
    expect(within(summary()).getByText("exploded")).toBeInTheDocument();
    expect(within(summary()).queryByRole("button", { name: /future_category/ })).not.toBeInTheDocument();
  });

  it("T19: la cabecera es un div (no un segundo banner) y no hay etiquetas en mayúsculas ni 'font-mono' en la tabla", async () => {
    renderWithProviders("/audit");
    const heading = await screen.findByRole("heading", { level: 1, name: "Auditoría de la curación" });
    expect(heading.closest("header")).toBeNull();
    await waitForRows(20);
    expect(document.querySelector(".uppercase")).toBeNull();
    expect(explorer().querySelector("table .font-mono")).toBeNull();
  });

  it("T19: las barras del resumen van en humo y la fila filtrada en marquesina; el origen LLM lleva la marca de IA", async () => {
    renderWithProviders("/audit?category=duplicate_movie&action=merged");
    const row = await within(summary()).findByRole("button", { name: /^Película duplicada, fusionado/ });
    await waitFor(() => expect(row).toHaveAttribute("aria-pressed", "true"));
    expect(row.querySelector(".bg-marquesina")).not.toBeNull();
    const other = within(summary()).getByRole("button", { name: /^Nota faltante, imputado/ });
    expect(other.querySelector(".bg-humo")).not.toBeNull();
    expect(other.querySelector(".bg-marquesina")).toBeNull();
    expect(within(other).getByText("LLM").className).toContain("text-proyector");
  });

  it("L6: los filtros, la fila del resumen y la paginación no llevan lang", async () => {
    const { user, router } = renderWithProviders("/audit");
    await waitForRows(20);
    await user.selectOptions(within(explorer()).getByLabelText("Origen"), "Regla");
    expect(router.state.location.search).toBe("?source=rule");
    await user.click(await within(summary()).findByRole("button", { name: /^Película duplicada, fusionado/ }));
    expect(router.state.location.search).toBe("?category=duplicate_movie&action=merged");
    await user.click(within(explorer()).getByRole("button", { name: "Limpiar filtros" }));
    await waitForRows(20);
    await user.click(within(explorer()).getByRole("button", { name: "Siguiente" }));
    expect(router.state.location.search).toBe("?page=2");
    expect(router.state.location.search).not.toContain("lang");
  });

  it("L12: en español, las etiquetas de categoría, acción y origen (el código desconocido se prueba en §11)", async () => {
    mockBackend.setAuditRecords([makeAuditRecord({ source: "llm", action: "imputed", category: "missing_rating", justification: "x" })]);
    renderWithProviders("/audit");
    await waitForRows(1);
    const row = recordRows()[0];
    expect(within(row).getByText("Nota faltante")).toBeInTheDocument();
    expect(within(row).getByText("Imputado")).toBeInTheDocument();
    expect(within(row).getByText("LLM")).toBeInTheDocument();
  });

  it("L12: en inglés, la pantalla, las etiquetas y la fecha con las mismas opciones de Intl", async () => {
    mockBackend.setAuditRecords([
      makeAuditRecord({ record_id: "a", category: "duplicate_movie", action: "merged", collection: "movies", source: "rule", document_id: IDS.matrix, occurred_at: LAST_RECORD_AT }),
      makeAuditRecord({ record_id: "b", category: "missing_rating", action: "imputed", collection: "reviews", source: "llm", justification: "Lukewarm.", llm_input: "Meh.", occurred_at: "2026-12-06T06:00:00Z" }),
    ]);
    const { user, router } = renderWithProviders("/audit", { lang: "en" });

    expect(await screen.findByRole("heading", { level: 1, name: "Curation audit" })).toBeInTheDocument();
    expect(document.title).toBe("Audit · DCIC-Flix26");
    const summaryRegion = screen.getByRole("region", { name: "Summary" });
    const explorerRegion = screen.getByRole("region", { name: "Record explorer" });
    await within(summaryRegion).findByText("Last record", { selector: "dt" });
    await waitFor(() => expect(within(summaryRegion).getByText("Records", { selector: "dt" }).nextElementSibling?.textContent).toBe("2"));
    expect(within(summaryRegion).getByText("Resolved by the LLM", { selector: "dt" })).toBeInTheDocument();
    expect(within(summaryRegion).getByRole("button", { name: "Duplicate movie, merged: 1 record" })).toBeInTheDocument();
    expect(within(summaryRegion).getByRole("button", { name: "Missing rating, imputed: 1 record" })).toBeInTheDocument();

    const rows = await within(explorerRegion).findAllByRole("button", { name: "View record details" });
    expect(rows).toHaveLength(2);
    const [first, second] = rows.map((button) => button.closest("tr")!);
    expect(within(first).getByText("Duplicate movie")).toBeInTheDocument();
    expect(within(first).getByText("Merged")).toBeInTheDocument();
    expect(within(first).getByText("Movies")).toBeInTheDocument();
    expect(within(first).getByText("Rule")).toBeInTheDocument();
    expect(within(first).getByText(formatDateTime(LAST_RECORD_AT, LOCALES.en)!)).toBeInTheDocument();
    expect(formatDateTime(LAST_RECORD_AT, LOCALES.en)?.replace(/\s/g, " ")).toBe("Dec 6, 2026, 3:18 AM");
    expect(within(first).getByRole("link", { name: IDS.matrix })).toHaveAttribute("href", `/movies/${IDS.matrix}`);
    expect(within(second).getByText("LLM")).toBeInTheDocument();
    expect(within(explorerRegion).getByText("2 records")).toBeInTheDocument();
    expect(within(explorerRegion).getByRole("columnheader", { name: "Date and time" })).toBeInTheDocument();
    for (const name of ["Category", "Action", "Collection", "Source"]) expect(within(explorerRegion).getByLabelText(name)).toBeInTheDocument();
    expect(within(within(explorerRegion).getByLabelText("Source")).getAllByRole("option").map((option) => option.textContent)).toEqual(["All sources", "Rule", "LLM"]);

    await user.click(within(second).getByRole("button", { name: "View record details" }));
    expect(within(explorerRegion).getByText("LLM justification")).toBeInTheDocument();
    expect(within(explorerRegion).getByText("Review the LLM rated")).toBeInTheDocument();
    expect(within(explorerRegion).getByText("Meh.")).toBeInTheDocument();
    expect(screen.getByRole("group", { name: "Before" })).toBeInTheDocument();
    expect(screen.getByRole("group", { name: "After" })).toBeInTheDocument();

    // En inglés los filtros no agregan `lang`.
    await user.selectOptions(within(explorerRegion).getByLabelText("Source"), "LLM");
    expect(router.state.location.search).toBe("?source=llm");
    expect(mockBackend.requestsSeen().every((request) => request.langs.length === 0)).toBe(true);
  });

  it("L12: en inglés, un error del auditor se ve en inglés", async () => {
    mockBackend.failNext("GET", "/api/audit/*", { status: 503, code: "dependency_unavailable" }, Infinity);
    renderWithProviders("/audit", { lang: "en" });
    const alert = await within(await screen.findByRole("region", { name: "Summary" })).findByRole("alert");
    expect(alert).toHaveTextContent("The audit service isn't responding");
  });
});
