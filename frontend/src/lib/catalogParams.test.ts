import { describe, expect, it } from "vitest";
import { GENRES } from "../test/fixtures";
import { catalogSearch, hasCatalogFilters, parseCatalogParams } from "./catalogParams";

const parse = (query: string, genres: readonly string[] | undefined = GENRES) => parseCatalogParams(new URLSearchParams(query), genres);

describe("parseCatalogParams (spec §7, plan §3.4)", () => {
  it("sin parámetros: página 1, sin búsqueda ni género", () => {
    expect(parse("")).toEqual({ q: "", genre: null, page: 1 });
  });

  it("lee q, genre y page válidos", () => {
    expect(parse("q=matrix&genre=Drama&page=2")).toEqual({ q: "matrix", genre: "Drama", page: 2 });
  });

  it("q sin espacios al inicio ni al final; solo espacios es vacía", () => {
    expect(parse("q=%20%20the%20matrix%20").q).toBe("the matrix");
    expect(parse("q=%20%20%20").q).toBe("");
  });

  it("C5: una página que no es un entero ≥ 1 pasa a 1", () => {
    for (const page of ["abc", "0", "-2", "1.5", "2e3", "", "+3", "0x10", "99999999999999999999"]) {
      expect(parse(`page=${encodeURIComponent(page)}`).page, page).toBe(1);
    }
    expect(parse("page=7").page).toBe(7);
    expect(parse("page=007").page).toBe(7);
  });

  it("C5: un género que no está en la lista se ignora (sin distinguir otra forma de escribirlo)", () => {
    expect(parse("genre=Inventado").genre).toBeNull();
    expect(parse("genre=drama").genre).toBeNull();
    expect(parse("genre=").genre).toBeNull();
    expect(parse("genre=Sci-Fi").genre).toBe("Sci-Fi");
  });

  it("mientras no llegó la lista de géneros, el género no se usa", () => {
    expect(parseCatalogParams(new URLSearchParams("genre=Drama"), undefined).genre).toBeNull();
  });

  it("un parámetro repetido: vale el primero", () => {
    expect(parse("q=a&q=b&genre=Drama&genre=Comedy&page=2&page=3")).toEqual({ q: "a", genre: "Drama", page: 2 });
    expect(parse("genre=Inventado&genre=Drama").genre).toBeNull();
  });
});

describe("catalogSearch", () => {
  it("arma la query de la URL con los valores ya leídos, sin los que están por defecto", () => {
    expect(catalogSearch({ q: "", genre: null, page: 1 })).toBe("");
    expect(catalogSearch({ q: "matrix", genre: null, page: 1 })).toBe("?q=matrix");
    expect(catalogSearch({ q: "love", genre: "Drama", page: 2 })).toBe("?q=love&genre=Drama&page=2");
    expect(catalogSearch({ q: "", genre: "Sci-Fi", page: 3 })).toBe("?genre=Sci-Fi&page=3");
  });

  it("codifica la búsqueda y le quita los espacios de los extremos", () => {
    expect(catalogSearch({ q: "  señor & co ", genre: null, page: 1 })).toBe("?q=se%C3%B1or+%26+co");
  });

  it("ida y vuelta: leer lo que se armó da los mismos valores", () => {
    const params = { q: "a&b=c", genre: "Film-Noir", page: 4 };
    expect(parse(catalogSearch(params).slice(1))).toEqual(params);
  });
});

describe("hasCatalogFilters", () => {
  it("hay filtros si hay búsqueda o género", () => {
    expect(hasCatalogFilters({ q: "", genre: null })).toBe(false);
    expect(hasCatalogFilters({ q: "x", genre: null })).toBe(true);
    expect(hasCatalogFilters({ q: "", genre: "Drama" })).toBe(true);
  });
});
