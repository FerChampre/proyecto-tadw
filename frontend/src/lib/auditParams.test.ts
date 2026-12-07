import { describe, expect, it } from "vitest";
import { auditSearchParams, hasActiveFilters, isValidDocumentId, normalizeDocumentId, parseAuditParams } from "./auditParams";

const parse = (query: string) => parseAuditParams(new URLSearchParams(query));

describe("parseAuditParams: filtros de /audit en la URL (spec §11, plan §3.4)", () => {
  it("sin parámetros: sin filtros y página 1", () => {
    expect(parse("")).toEqual({
      category: null,
      action: null,
      collection: null,
      source: null,
      documentId: null,
      documentIdInput: null,
      page: 1,
    });
  });

  it("toma solo valores de las listas cerradas", () => {
    expect(parse("category=duplicate_movie&action=merged&collection=movies&source=llm")).toMatchObject({
      category: "duplicate_movie",
      action: "merged",
      collection: "movies",
      source: "llm",
    });
    expect(parse("category=inventada&action=borrado&collection=users&source=humano")).toMatchObject({
      category: null,
      action: null,
      collection: null,
      source: null,
    });
  });

  it("no corrige mayúsculas ni espacios en los códigos cerrados: no son valores conocidos", () => {
    expect(parse("category=Duplicate_Movie&source=%20llm")).toMatchObject({ category: null, source: null });
  });

  it("si un parámetro se repite, vale el primero", () => {
    expect(parse("source=llm&source=rule&category=missing_rating&category=invalid_year")).toMatchObject({
      source: "llm",
      category: "missing_rating",
    });
    expect(parse("source=inventado&source=llm").source).toBeNull();
  });

  it("page: entero ≥ 1, si no 1", () => {
    expect(parse("page=3").page).toBe(3);
    for (const bad of ["0", "-2", "abc", "1.5", "", "2abc", "1e3"]) {
      expect(parse(`page=${bad}`).page, bad).toBe(1);
    }
    expect(parse("page=2&page=5").page).toBe(2);
  });

  it("A6: document_id se pasa a minúsculas y solo vale si tiene 24 caracteres hexadecimales", () => {
    expect(parse("document_id=573A139BF29313CAABCF3D23")).toMatchObject({
      documentId: "573a139bf29313caabcf3d23",
      documentIdInput: "573a139bf29313caabcf3d23",
    });
    expect(parse("document_id=%20573a139bf29313caabcf3d23%20").documentId).toBe("573a139bf29313caabcf3d23");
  });

  it("A6: un document_id inválido queda como texto del campo (para mostrar el error) pero no como filtro", () => {
    expect(parse("document_id=abc")).toMatchObject({ documentId: null, documentIdInput: "abc" });
    expect(parse("document_id=573a139bf29313caabcf3d2z")).toMatchObject({ documentId: null, documentIdInput: "573a139bf29313caabcf3d2z" });
    expect(parse("document_id=")).toMatchObject({ documentId: null, documentIdInput: null });
  });
});

describe("normalizeDocumentId / isValidDocumentId", () => {
  it("recorta y pasa a minúsculas; vacío → null", () => {
    expect(normalizeDocumentId("  ABCDEF  ")).toBe("abcdef");
    expect(normalizeDocumentId("   ")).toBeNull();
    expect(normalizeDocumentId(null)).toBeNull();
  });

  it("valida ^[0-9a-f]{24}$ (después de normalizar)", () => {
    expect(isValidDocumentId("573a139bf29313caabcf3d23")).toBe(true);
    expect(isValidDocumentId("573A139BF29313CAABCF3D23")).toBe(false);
    expect(isValidDocumentId("573a139bf29313caabcf3d2")).toBe(false);
    expect(isValidDocumentId("573a139bf29313caabcf3d234")).toBe(false);
    expect(isValidDocumentId("abc")).toBe(false);
  });
});

describe("auditSearchParams: la URL se arma con los valores ya leídos", () => {
  it("solo con los filtros presentes y en un orden fijo; page solo si es > 1", () => {
    expect(
      auditSearchParams({ category: "duplicate_movie", action: "merged", collection: null, source: null, documentIdInput: null, page: 1 }).toString(),
    ).toBe("category=duplicate_movie&action=merged");
    expect(
      auditSearchParams({ category: null, action: null, collection: "reviews", source: "llm", documentIdInput: "abc", page: 3 }).toString(),
    ).toBe("collection=reviews&source=llm&document_id=abc&page=3");
    expect(auditSearchParams({ category: null, action: null, collection: null, source: null, documentIdInput: null, page: 1 }).toString()).toBe("");
  });

  it("ida y vuelta: parsear lo que arma da lo mismo", () => {
    const params = parse("source=llm&category=missing_rating&page=2&document_id=573A139BF29313CAABCF3D23&extra=1");
    expect(parse(auditSearchParams(params).toString())).toEqual(params);
  });
});

describe("hasActiveFilters", () => {
  it("cuenta cualquier filtro, también un document_id inválido, pero no la página", () => {
    expect(hasActiveFilters(parse(""))).toBe(false);
    expect(hasActiveFilters(parse("page=3"))).toBe(false);
    expect(hasActiveFilters(parse("source=llm"))).toBe(true);
    expect(hasActiveFilters(parse("document_id=abc"))).toBe(true);
    expect(hasActiveFilters(parse("category=inventada"))).toBe(false);
  });
});
