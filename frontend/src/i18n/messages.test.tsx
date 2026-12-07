import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { renderWithProviders } from "../test/render";
import { defineMessages, resolveMessages, useMessages } from "./messages";

const messages = defineMessages({
  readMore: { en: "Read full synopsis", es: "Leer sinopsis completa" },
  pageOf: {
    en: (page: number, total: number) => `Page ${page} of ${total}`,
    es: (page: number, total: number) => `Página ${page} de ${total}`,
  },
});

describe("defineMessages / resolveMessages (spec §3.3, plan §3)", () => {
  it("es la identidad en tiempo de ejecución", () => {
    expect(messages.readMore).toEqual({ en: "Read full synopsis", es: "Leer sinopsis completa" });
  });

  it("resuelve cada clave en el idioma pedido, con las funciones de su firma", () => {
    const en = resolveMessages(messages, "en");
    const es = resolveMessages(messages, "es");
    expect(en.readMore).toBe("Read full synopsis");
    expect(es.readMore).toBe("Leer sinopsis completa");
    expect(en.pageOf(2, 798)).toBe("Page 2 of 798");
    expect(es.pageOf(2, 798)).toBe("Página 2 de 798");
  });

  it("L13: un texto agregado en un solo idioma no compila (npm run typecheck)", () => {
    // Si estas llamadas dejaran de dar error de tipos, `tsc -b` fallaría por cada
    // `@ts-expect-error` sin uso: eso es lo que verifica este test. En ejecución no hacen nada.
    const falta = () =>
      defineMessages({
        // @ts-expect-error falta `es`
        soloIngles: { en: "Only English" },
      });
    const faltaEn = () =>
      defineMessages({
        // @ts-expect-error falta `en`
        soloEspanol: { es: "Solo español" },
      });
    // @ts-expect-error `es` tiene otra firma que `en` (un parámetro de otro tipo)
    const otroTipo = () => defineMessages({ page: { en: (page: number) => `Page ${page}`, es: (page: string) => `Página ${page}` } });
    // @ts-expect-error `es` tiene otra firma que `en` (le falta un parámetro)
    const menosParametros = () => defineMessages({ pageOf: { en: (page: number, total: number) => `${page}/${total}`, es: (page: number) => `${page}` } });
    // @ts-expect-error `es` tiene otra firma que `en` (un parámetro de más)
    const masParametros = () => defineMessages({ pageOf: { en: (page: number) => `${page}`, es: (page: number, total: number) => `${page}/${total}` } });
    // @ts-expect-error `en` es un texto y `es` una función
    const textoYFuncion = () => defineMessages({ page: { en: "Page", es: (page: number) => `Página ${page}` } });
    expect([falta, faltaEn, otroTipo, menosParametros, masParametros, textoYFuncion]).toHaveLength(6);
  });

  it("las claves con texto y con parámetros tienen los tipos de `en`", () => {
    const t = resolveMessages(messages, "es");
    const text: string = t.readMore;
    const text2: string = t.pageOf(1, 2);
    expect([text, text2]).toHaveLength(2);
  });
});

function Probe() {
  const t = useMessages(messages);
  return (
    <p>
      {t.readMore} · {t.pageOf(1, 3)}
    </p>
  );
}

describe("useMessages", () => {
  it("L1/L2: devuelve los textos del idioma actual de la URL", () => {
    renderWithProviders(<Probe />, { lang: "en" });
    expect(screen.getByText("Read full synopsis · Page 1 of 3")).toBeInTheDocument();
  });

  it("en español, los mismos textos en español", () => {
    renderWithProviders(<Probe />);
    expect(screen.getByText("Leer sinopsis completa · Página 1 de 3")).toBeInTheDocument();
  });
});
