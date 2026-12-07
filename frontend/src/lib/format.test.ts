import { describe, expect, it } from "vitest";
import { createFormat } from "../i18n/format";
import { LOCALES } from "../i18n/lang";
import { formatCount, formatDateTime, formatQuantity, formatRating, formatReleased, formatReviewDate, formatRuntime, totalPages } from "./format";

const AR = "America/Argentina/Buenos_Aires";
const ES = LOCALES.es;
const EN = LOCALES.en;

describe("fechas (spec Q4, F15)", () => {
  it("D8: released se muestra en UTC, sin correrse al día anterior", () => {
    expect(formatReleased("2002-10-01T00:00:00Z", ES)).toBe("1 de octubre de 2002");
    expect(formatReleased("1942-01-23T00:00:00Z", ES)).toBe("23 de enero de 1942");
  });

  it("la fecha de una reseña va sin hora y en la hora local: las 22:00 de Argentina no pasan al día siguiente", () => {
    // 2026-12-06 22:00 en Argentina (UTC-3) = 2026-12-07 01:00Z.
    expect(formatReviewDate("2026-12-07T01:00:00Z", ES, AR)).toBe("6 dic 2026");
    expect(formatReviewDate("2026-12-07T01:00:00Z", ES, "UTC")).toBe("7 dic 2026");
  });

  it("los tests corren con la hora local de Argentina (vite.config.ts)", () => {
    expect(formatReviewDate("2026-12-07T01:00:00Z", ES)).toBe("6 dic 2026");
  });

  it("la fecha y hora de la auditoría van en la hora local", () => {
    expect(formatDateTime("2026-12-06T06:17:44.967Z", ES, AR)?.replace(/\s/g, " ")).toBe("6 dic 2026, 3:17 a. m.");
  });

  it("null, vacío o inválido → null (la pantalla muestra 'Sin fecha' u omite el dato)", () => {
    expect(formatReleased(null, ES)).toBeNull();
    expect(formatReviewDate("", ES)).toBeNull();
    expect(formatReviewDate("yesterday", ES)).toBeNull();
    expect(formatDateTime(undefined, ES)).toBeNull();
  });
});

describe("duración (plan §3.6)", () => {
  it("en horas y minutos", () => {
    expect(formatRuntime(90, "es")).toBe("1 h 30 min");
    expect(formatRuntime(45, "es")).toBe("45 min");
    expect(formatRuntime(120, "es")).toBe("2 h");
    expect(formatRuntime(705, "es")).toBe("11 h 45 min");
  });

  it("null, cero o negativo → null", () => {
    expect(formatRuntime(null, "es")).toBeNull();
    expect(formatRuntime(0, "es")).toBeNull();
    expect(formatRuntime(-5, "es")).toBeNull();
  });
});

describe("números (es-AR)", () => {
  it("rating de IMDb con un decimal", () => {
    expect(formatRating(8.7, ES)).toBe("8,7");
    expect(formatRating(8, ES)).toBe("8,0");
    expect(formatRating(null, ES)).toBeNull();
  });

  it("cantidades con separador de miles", () => {
    expect(formatCount(1234567, ES)).toBe("1.234.567");
    expect(formatCount(767, ES)).toBe("767");
    expect(formatCount(null, ES)).toBeNull();
  });

  it("cantidad con su sustantivo en singular o plural", () => {
    expect(formatQuantity(1, "reseña", "reseñas", ES)).toBe("1 reseña");
    expect(formatQuantity(0, "reseña", "reseñas", ES)).toBe("0 reseñas");
    expect(formatQuantity(19145, "título", "títulos", ES)).toBe("19.145 títulos");
  });

  it("totalPages = ⌈total / tamaño⌉, como mínimo 1", () => {
    expect(totalPages(25, 10)).toBe(3);
    expect(totalPages(24, 24)).toBe(1);
    expect(totalPages(19145, 24)).toBe(798);
    expect(totalPages(0, 24)).toBe(1);
  });
});

describe("L10: los mismos datos con el formato de cada idioma (spec §3.4)", () => {
  it("released", () => {
    expect(formatReleased("2002-10-01T00:00:00Z", EN)).toBe("October 1, 2002");
    expect(formatReleased("2002-10-01T00:00:00Z", ES)).toBe("1 de octubre de 2002");
  });

  it("fecha de reseña, en la hora local", () => {
    expect(formatReviewDate("2002-10-01T15:00:00Z", EN, AR)).toBe("Oct 1, 2002");
    expect(formatReviewDate("2002-10-01T15:00:00Z", ES, AR)).toBe("1 oct 2002");
  });

  it("fecha y hora de auditoría", () => {
    // El espacio antes de "AM" es un espacio fino no separable en las versiones recientes de ICU.
    expect(formatDateTime("2026-12-06T06:17:44.967Z", EN, AR)?.replace(/\s/g, " ")).toBe("Dec 6, 2026, 3:17 AM");
    expect(formatDateTime("2026-12-06T06:17:44.967Z", ES, AR)?.replace(/\s/g, " ")).toBe("6 dic 2026, 3:17 a. m.");
  });

  it("duración: es un mensaje con parámetros", () => {
    expect(formatRuntime(90, "en")).toBe("1h 30m");
    expect(formatRuntime(90, "es")).toBe("1 h 30 min");
    expect(formatRuntime(45, "en")).toBe("45m");
    expect(formatRuntime(120, "en")).toBe("2h");
    expect(formatRuntime(0, "en")).toBeNull();
  });

  it("rating y cantidades", () => {
    expect(formatRating(6.5, EN)).toBe("6.5");
    expect(formatRating(6.5, ES)).toBe("6,5");
    expect(formatRating(8, EN)).toBe("8.0");
    expect(formatCount(14245, EN)).toBe("14,245");
    expect(formatCount(14245, ES)).toBe("14.245");
    expect(formatQuantity(2, "review", "reviews", EN)).toBe("2 reviews");
  });

  it("useFormat/createFormat atan las funciones al idioma", () => {
    const en = createFormat("en");
    const es = createFormat("es");
    expect([en.locale, es.locale]).toEqual(["en-US", "es-AR"]);
    expect(en.formatRuntime(90)).toBe("1h 30m");
    expect(es.formatRuntime(90)).toBe("1 h 30 min");
    expect(en.formatRating(6.5)).toBe("6.5");
    expect(es.formatCount(14245)).toBe("14.245");
    expect(es.formatReleased(null)).toBeNull();
  });
});
