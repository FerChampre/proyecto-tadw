import { describe, expect, it } from "vitest";
import { cleanList, cleanText, codePointLength, initials, matchesSearch, normalizeForSearch } from "./text";

describe("codePointLength (spec §9, R5)", () => {
  it("cuenta code points como el backend, no unidades UTF-16", () => {
    expect(codePointLength("")).toBe(0);
    expect(codePointLength("Muy buena")).toBe(9);
    expect(codePointLength("😀")).toBe(1);
    expect("😀".length).toBe(2);
    expect(codePointLength("😀".repeat(2000))).toBe(2000);
    expect(codePointLength("ñandú")).toBe(5);
  });
});

describe("búsqueda sin mayúsculas ni acentos (spec §6, U2)", () => {
  it("normaliza quitando diacríticos y pasando a minúsculas", () => {
    expect(normalizeForSearch("Lucía PÉREZ")).toBe("lucia perez");
    expect(normalizeForSearch("Martín Núñez")).toBe("martin nunez");
  });

  it("busca por subcadena en cualquiera de los campos", () => {
    expect(matchesSearch("perez", "Lucía Pérez", "usr_0100")).toBe(true);
    expect(matchesSearch("PÉREZ", "Nathan Perez", "usr_0001")).toBe(true);
    expect(matchesSearch("0042", "Isabella Sanchez", "usr_0042")).toBe(true);
    expect(matchesSearch("nunez", "Martín Núñez", "usr_0101")).toBe(true);
    expect(matchesSearch("garcia", "Nathan Perez", "usr_0001")).toBe(false);
    expect(matchesSearch("   ", "cualquiera")).toBe(true);
  });
});

describe("cleanList / cleanText (datos sucios, spec §12)", () => {
  it("omite null, vacíos y espacios", () => {
    expect(cleanList(["Drama", "", "  ", null, " Crime "])).toEqual(["Drama", "Crime"]);
    expect(cleanList(null)).toEqual([]);
    expect(cleanText("  ")).toBeNull();
    expect(cleanText(null)).toBeNull();
    expect(cleanText("Hola")).toBe("Hola");
  });
});

describe("initials", () => {
  it("las iniciales de las dos primeras palabras, en mayúsculas", () => {
    expect(initials("Juan Pérez")).toBe("JP");
    expect(initials("  ana   maría  López ")).toBe("AM");
    expect(initials("Zoe")).toBe("Z");
    expect(initials("   ")).toBe("");
  });
});
