import { describe, expect, it } from "vitest";

/**
 * Chequeos estáticos de T20 (cambio 01, plan §6): leen los archivos de `src/`.
 *  - L14: ningún texto visible queda escrito en un componente; todo sale de un módulo de mensajes.
 *  - L6: ninguna URL lleva el idioma: nada fuera de los tests arma URLs con `lang=` (el idioma va en la cookie).
 *
 * La API de TypeScript 7 no se puede cargar desde Node (no hay `createSourceFile`), así que se
 * usan expresiones regulares sobre el código sin comentarios. Los archivos se leen con
 * `import.meta.glob(..., { query: "?raw" })` (el tsconfig de la app no incluye los tipos de Node).
 */

/** Código fuente de cada `.ts` y `.tsx` de `src/`, por ruta relativa a `src/`. */
const files: Record<string, string> = Object.fromEntries(
  Object.entries(import.meta.glob<string>("../**/*.{ts,tsx}", { query: "?raw", import: "default", eager: true })).map(([path, code]) => [
    path.startsWith("./") ? `i18n/${path.slice(2)}` : path.replace(/^\.\.\//, ""),
    code,
  ]),
);

const isTest = (path: string) => /\.test\.tsx?$/.test(path);
const isMessages = (path: string) => /(^|\/)(messages|[^/]+\.messages)\.ts$/.test(path);

/** Saca los comentarios conservando los saltos de línea (y los `//` que están dentro de strings, como `http://`). */
function stripComments(code: string): string {
  return code.replace(/\/\*[\s\S]*?\*\/|(^|[^:"'`\\])\/\/[^\n]*/g, (match, prefix?: string) =>
    (prefix ?? "") + match.slice((prefix ?? "").length).replace(/[^\n]/g, " "),
  );
}

const LETTERS = /\p{L}/u;

/**
 * Excepciones del chequeo de textos sueltos: `archivo` (relativo a `src/`) → textos permitidos.
 * Cada una con su motivo; lo que no tiene letras (`/10`, `·`, `—`) no hace falta listarlo.
 */
const ALLOWED: Record<string, { text: string; reason: string }[]> = {};

/** Archivos exentos por completo (ninguno por ahora). */
const EXEMPT_FILES: Record<string, string> = {};

interface Finding {
  file: string;
  line: number;
  text: string;
}

function lineOf(code: string, index: number): number {
  return code.slice(0, index).split("\n").length;
}

function findLiterals(file: string, code: string): Finding[] {
  const findings: Finding[] = [];
  const add = (index: number, text: string) => {
    const clean = text.trim();
    if (!LETTERS.test(clean)) return;
    if (ALLOWED[file]?.some((allowed) => allowed.text === clean)) return;
    findings.push({ file, line: lineOf(code, index), text: clean });
  };

  // Texto JSX: entre `>` y `<` (sin `=>`, ni llaves, ni más etiquetas).
  // Un `,` justo después de `/>` es JS (`<A />, b: <B />`), no texto.
  for (const match of code.matchAll(/(?<![=-])>([^<>{}=;()]*)</g)) if (!/^\s*,/.test(match[1]!)) add(match.index, match[1]!);
  // Texto entre llaves: `{"Texto"}`, `{'Texto'}` o `{`Texto`}` sin interpolar.
  for (const match of code.matchAll(/\{\s*(?:"([^"\n]*)"|'([^'\n]*)'|`([^`$\n]*)`)\s*\}/g)) {
    const text = match[1] ?? match[2] ?? match[3] ?? "";
    // `{"x"}` solo cuenta como texto si lo rodea JSX (no `{ "a" }` de un objeto o de un tipo).
    const before = code.slice(Math.max(0, match.index - 1), match.index);
    const after = code.slice(match.index + match[0].length, match.index + match[0].length + 1);
    if (/[>}\s]/.test(before) && /[<{\s]/.test(after) && !/[=:(,]\s*$/.test(code.slice(0, match.index))) add(match.index, text);
  }
  // Atributos con nombre accesible o visible.
  for (const match of code.matchAll(/\b(aria-label|placeholder|title|alt)\s*=\s*(?:"([^"]*)"|'([^']*)')/g)) {
    add(match.index, match[2] ?? match[3] ?? "");
  }
  return findings;
}

const sources = Object.keys(files).filter((path) => path.endsWith(".tsx") && !isTest(path) && !isMessages(path));

describe("L14: sin textos sueltos en los componentes", () => {
  it("recorre los .tsx de src/ (no tests ni módulos de mensajes)", () => {
    expect(sources.length).toBeGreaterThan(40);
    expect(files["router.tsx"]).toBeDefined();
    expect(files["i18n/LangProvider.tsx"]).toBeDefined();
  });

  it("ningún componente tiene texto JSX ni atributos accesibles con letras escritos a mano", () => {
    const findings = sources.flatMap((file) => (EXEMPT_FILES[file] ? [] : findLiterals(file, stripComments(files[file]!))));
    expect(findings.map((f) => `${f.file}:${f.line} "${f.text}"`)).toEqual([]);
  });

  it("el detector encuentra los casos que debe y respeta lo que no es texto", () => {
    const find = (code: string) => findLiterals("x.tsx", code).map((f) => f.text);
    expect(find("<p>Hola mundo</p>")).toEqual(["Hola mundo"]);
    expect(find('<p>{"Hola"}</p>')).toEqual(["Hola"]);
    expect(find('<input placeholder="Buscar" aria-label="Campo" title="T" />')).toEqual(["Buscar", "Campo", "T"]);
    expect(find('<img alt="Poster" />')).toEqual(["Poster"]);
    expect(find("<span>/10</span>")).toEqual([]);
    expect(find("<span>{t.hola}</span>")).toEqual([]);
    expect(find("const f = (a: number) => <b>{a}</b>;")).toEqual([]);
    expect(find('<a aria-label={t.x} title={"dinámico"} />')).toEqual([]);
  });

  it("el nombre de la marca solo aparece como constante APP_NAME", () => {
    for (const file of sources) {
      const lines = stripComments(files[file]!).split("\n").filter((line) => line.includes("DCIC-Flix26"));
      for (const line of lines) expect(line, file).toMatch(/const APP_NAME = "DCIC-Flix26";/);
    }
  });
});

describe("L6: ninguna URL lleva el idioma", () => {
  /** `?lang=`, `&lang=` o un parámetro `lang` agregado a una query con `set`/`append`. */
  const LANG_IN_URL = /[?&]lang=|\.(?:set|append)\(\s*["']lang["']/;
  const isProduction = (file: string) => !/\.test\.tsx?$/.test(file) && !file.startsWith("test/");

  it("nada en src/ (fuera de tests) arma URLs con lang=", () => {
    const offenders = Object.entries(files)
      .filter(([file]) => isProduction(file))
      .filter(([, source]) => LANG_IN_URL.test(stripComments(source)))
      .map(([file]) => file);
    expect(offenders).toEqual([]);
  });

  it("el chequeo detecta una URL con lang", () => {
    expect(LANG_IN_URL.test('`/?q=${q}&lang=es`')).toBe(true);
    expect(LANG_IN_URL.test('"/audit?lang=es"')).toBe(true);
    expect(LANG_IN_URL.test('params.set("lang", "es")')).toBe(true);
    expect(LANG_IN_URL.test('<html lang="es">')).toBe(false);
    expect(LANG_IN_URL.test("`${LANG_COOKIE}=es`")).toBe(false);
  });
});
