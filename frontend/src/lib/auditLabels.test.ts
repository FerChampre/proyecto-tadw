import { describe, expect, it } from "vitest";
import { summaryRowLabel } from "../i18n/vocabulary";
import { formatAuditValue, sortSummaryRows } from "./auditLabels";

describe("orden del resumen (spec §11)", () => {
  it("ordena por cantidad descendente y, a igual cantidad, por etiqueta", () => {
    const rows = [
      { category: "invalid_year", action: "normalized", count: 2 },
      { category: "missing_rating", action: "imputed", count: 3 },
      { category: "duplicate_movie", action: "merged", count: 10 },
      { category: "anonymous_review", action: "deleted", count: 2 },
      { category: "rating_out_of_range", action: "imputed", count: 3 },
    ];
    expect(sortSummaryRows(rows, "es").map((row) => summaryRowLabel(row.category, row.action, "es"))).toEqual([
      "Película duplicada, fusionado",
      "Nota faltante, imputado",
      "Nota fuera de rango, imputado",
      "Año inválido, normalizado",
      "Reseña anónima, eliminado",
    ]);
    // No modifica el arreglo original.
    expect(rows[0].category).toBe("invalid_year");
  });
});

describe("formatAuditValue: 'Antes' y 'Después' (spec §11, F16)", () => {
  it("A5: los números se muestran tal cual", () => {
    expect(formatAuditValue(999)).toBe("999");
    expect(formatAuditValue(3)).toBe("3");
    expect(formatAuditValue(7.5)).toBe("7.5");
    expect(formatAuditValue(-2015)).toBe("-2015");
  });

  it("los textos van entre comillas, sin tocar los espacios", () => {
    expect(formatAuditValue("2015è")).toBe('"2015è"');
    expect(formatAuditValue("   Listen to Me Marlon")).toBe('"   Listen to Me Marlon"');
    expect(formatAuditValue("")).toBe('""');
  });

  it("null (o un valor ausente) se muestra como '—'", () => {
    expect(formatAuditValue(null)).toBe("—");
    expect(formatAuditValue(undefined)).toBe("—");
  });

  it("las listas y los objetos van como JSON con sangría", () => {
    expect(formatAuditValue([])).toBe("[]");
    expect(formatAuditValue(["Drama", "Comedy"])).toBe('[\n  "Drama",\n  "Comedy"\n]');
    expect(formatAuditValue({ id: "x", imdb: { rating: 8 } })).toBe('{\n  "id": "x",\n  "imdb": {\n    "rating": 8\n  }\n}');
  });

  it("los booleanos se muestran tal cual", () => {
    expect(formatAuditValue(true)).toBe("true");
    expect(formatAuditValue(false)).toBe("false");
  });
});
