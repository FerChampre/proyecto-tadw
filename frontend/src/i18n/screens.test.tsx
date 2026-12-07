import { waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { IDS } from "../test/fixtures";
import { mockBackend } from "../test/mockBackend";
import { renderWithProviders } from "../test/render";
import type { Lang } from "./lang";

/**
 * Chequeos transversales de T20 sobre todas las pantallas, en los dos idiomas:
 *  - B1: todos los pedidos registrados llevan la cookie `lang=es` (español) o ninguna (inglés).
 *  - L14: en inglés no aparece ningún texto en español de los módulos de mensajes.
 * (`dataLang.test.tsx` cubre B1 por pantalla con pocos pedidos; acá se revisa todo lo que pasó.)
 */

const SCREENS: { name: string; route: string; paths: string[] }[] = [
  {
    name: "inicio sin filtros (usuario elegido, indexed)",
    route: "/",
    paths: ["/api/status", "/api/users", "/api/genres", "/api/movies", "/api/users/:userId/recommendations"],
  },
  { name: "inicio con búsqueda", route: "/?q=matrix", paths: ["/api/status", "/api/users", "/api/genres", "/api/movies"] },
  {
    name: "ficha",
    route: `/movies/${IDS.matrix}`,
    paths: ["/api/movies/:movieId", "/api/movies/:movieId/reviews", "/api/movies/:movieId/similar"],
  },
  { name: "/users/:id", route: `/users/${IDS.userWithReviews}`, paths: ["/api/users/:userId/reviews", "/api/movies/:movieId"] },
  { name: "/audit", route: "/audit", paths: ["/api/audit/summary", "/api/audit/records"] },
];

/** Monta la pantalla, espera a que pidieron sus datos y a que no quede nada en vuelo. */
async function mount(route: string, paths: string[], lang: Lang) {
  const result = renderWithProviders(route, { userId: "usr_0042", lang });
  for (const path of paths) await waitFor(() => expect(mockBackend.requests("GET", path).length).toBeGreaterThan(0));
  await waitFor(() => expect(result.queryClient.isFetching()).toBe(0));
  // Un respiro para que React termine de pintar lo último que llegó.
  await new Promise((resolve) => setTimeout(resolve, 30));
  return result;
}

describe("B1 global: cada pantalla manda la cookie lang=es en español y ninguna en inglés", () => {
  for (const screen of SCREENS) {
    it(`B1 ${screen.name} en español: todos los pedidos con la cookie lang=es`, async () => {
      await mount(screen.route, screen.paths, "es");
      const seen = mockBackend.requestsSeen();
      expect(seen.length).toBeGreaterThan(3);
      for (const request of seen) {
        expect(request.langs, `${request.method} ${request.path}${request.url.search}`).toEqual(["es"]);
      }
    });

    it(`B1 ${screen.name} en inglés: ningún pedido con lang`, async () => {
      await mount(screen.route, screen.paths, "en");
      const seen = mockBackend.requestsSeen();
      expect(seen.length).toBeGreaterThan(3);
      for (const request of seen) {
        expect(request.langs, `${request.method} ${request.path}${request.url.search}`).toEqual([]);
        expect(request.url.search, `${request.method} ${request.path}`).not.toContain("lang");
      }
    });
  }
});

// ---------------------------------------------------------------------------------------------
// L14 en tiempo de ejecución

type Entry = { en: unknown; es: unknown };
const isMessages = (value: unknown): value is Record<string, Entry> =>
  typeof value === "object" &&
  value !== null &&
  Object.values(value).length > 0 &&
  Object.values(value).every((entry) => typeof entry === "object" && entry !== null && "en" in entry && "es" in entry);

/** Textos fijos (no funciones) de todos los módulos de mensajes que son distintos entre idiomas. */
async function spanishOnlyTexts(): Promise<string[]> {
  const modules = import.meta.glob<Record<string, unknown>>(["../**/*.messages.ts", "../pages/home/messages.ts", "../lib/format.ts", "./vocabulary.ts"], {
    eager: true,
  });
  const texts = new Set<string>();
  for (const module of Object.values(modules)) {
    for (const exported of Object.values(module)) {
      if (!isMessages(exported)) continue;
      for (const { en, es } of Object.values(exported)) {
        // Se ignoran las funciones, los textos iguales en los dos idiomas y los muy cortos o genéricos.
        if (typeof en !== "string" || typeof es !== "string") continue;
        if (es === en || es.trim().length < 5) continue;
        texts.add(es.trim());
      }
    }
  }
  return [...texts];
}

/** Textos visibles y atributos accesibles de la pantalla, uno por nodo. */
function visibleTexts(root: HTMLElement): string[] {
  const found: string[] = [];
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const text = node.textContent?.trim();
    if (text) found.push(text);
  }
  for (const element of root.querySelectorAll("[aria-label],[placeholder],[title],[alt]")) {
    for (const name of ["aria-label", "placeholder", "title", "alt"]) {
      const value = element.getAttribute(name)?.trim();
      if (value) found.push(value);
    }
  }
  return found;
}

describe("L14 en ejecución: las pantallas en inglés no muestran textos en español de los mensajes", () => {
  it("hay textos en español para comparar", async () => {
    expect((await spanishOnlyTexts()).length).toBeGreaterThan(100);
  });

  for (const screen of SCREENS) {
    it(`L14 ${screen.name}: en inglés, ningún texto de los módulos de mensajes en español`, async () => {
      const { container } = await mount(screen.route, screen.paths, "en");
      const spanish = new Set(await spanishOnlyTexts());
      const shown = visibleTexts(container);
      expect(shown.length).toBeGreaterThan(5);
      expect(shown.filter((text) => spanish.has(text))).toEqual([]);
    });

    it(`L14 ${screen.name}: en español sí aparecen textos en español (control del chequeo)`, async () => {
      const { container } = await mount(screen.route, screen.paths, "es");
      const spanish = new Set(await spanishOnlyTexts());
      expect(visibleTexts(container).some((text) => spanish.has(text))).toBe(true);
    });
  }
});
