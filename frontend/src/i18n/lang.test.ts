import { afterEach, describe, expect, it, vi } from "vitest";
import { LANG_CHANGE_EVENT, LOCALES, parseLangCookie, readLangCookie, writeLangCookie } from "./lang";

describe("parseLangCookie (spec §3.1)", () => {
  it("solo lang=es activa el español; todo lo demás es inglés", () => {
    expect(parseLangCookie("")).toBe("en");
    expect(parseLangCookie("theme=dark")).toBe("en");
    expect(parseLangCookie("lang=es")).toBe("es");
    expect(parseLangCookie("a=1; lang=es; b=2")).toBe("es");
    expect(parseLangCookie("lang=en")).toBe("en");
    expect(parseLangCookie("lang=fr")).toBe("en");
    expect(parseLangCookie("lang=")).toBe("en");
    expect(parseLangCookie("lang=ES")).toBe("en");
    expect(parseLangCookie(null)).toBe("en");
    expect(parseLangCookie(undefined)).toBe("en");
  });

  it("no confunde otras cookies con lang", () => {
    expect(parseLangCookie("language=es")).toBe("en");
    expect(parseLangCookie("xlang=es")).toBe("en");
    expect(parseLangCookie("a=lang=es")).toBe("en");
  });

  it("L15: si lang se repite, vale el primero", () => {
    expect(parseLangCookie("lang=es; lang=en")).toBe("es");
    expect(parseLangCookie("lang=en; lang=es")).toBe("en");
    expect(parseLangCookie("lang=fr; lang=es")).toBe("en");
  });
});

describe("readLangCookie y writeLangCookie (spec §3.1, plan §4.1)", () => {
  afterEach(() => {
    document.cookie = "lang=; Path=/; Max-Age=0";
    vi.restoreAllMocks();
  });

  it("L1: sin cookie, inglés", () => {
    expect(readLangCookie()).toBe("en");
  });

  it("L2: escribir es la guarda y leer devuelve español; escribir en la borra", () => {
    writeLangCookie("es");
    expect(document.cookie).toBe("lang=es");
    expect(readLangCookie()).toBe("es");
    writeLangCookie("en");
    expect(document.cookie).toBe("");
    expect(readLangCookie()).toBe("en");
  });

  it("escribe la cookie con Path, un año y SameSite=Strict; en inglés, Max-Age=0", () => {
    const writes: string[] = [];
    const descriptor = Object.getOwnPropertyDescriptor(Document.prototype, "cookie")!;
    vi.spyOn(document, "cookie", "set").mockImplementation((value: string) => {
      writes.push(value);
      descriptor.set!.call(document, value);
    });
    writeLangCookie("es");
    writeLangCookie("en");
    expect(writes).toEqual([
      "lang=es; Path=/; Max-Age=31536000; SameSite=Strict",
      "lang=; Path=/; Max-Age=0; SameSite=Strict",
    ]);
  });

  it("avisa con un evento propio en window, en los dos idiomas", () => {
    const listener = vi.fn();
    window.addEventListener(LANG_CHANGE_EVENT, listener);
    writeLangCookie("es");
    writeLangCookie("en");
    window.removeEventListener(LANG_CHANGE_EVENT, listener);
    expect(listener).toHaveBeenCalledTimes(2);
  });

  it("L15: una cookie con otro valor se lee como inglés", () => {
    document.cookie = "lang=fr; Path=/";
    expect(readLangCookie()).toBe("en");
  });
});

describe("LOCALES", () => {
  it("en-US y es-AR", () => {
    expect(LOCALES).toEqual({ en: "en-US", es: "es-AR" });
  });
});
