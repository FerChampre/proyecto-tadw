import { expect } from "vitest";

/**
 * Validación de la forma de un JSON en tiempo de ejecución, sin dependencias (nivel 4).
 *
 * Un `Check` revisa un valor y agrega a `errors` una línea por cada problema, con la ruta
 * del dato (`items[3].imdb.rating`), así un test muestra todo lo que no cumple de una vez.
 */
export type Check = (value: unknown, path: string, errors: string[]) => void;

function preview(value: unknown): string {
  if (value === undefined) return "undefined";
  const text = JSON.stringify(value);
  return text.length > 80 ? `${text.slice(0, 77)}...` : text;
}

function kind(value: unknown): string {
  if (value === null) return "null";
  if (Array.isArray(value)) return "array";
  return typeof value;
}

function expected(errors: string[], path: string, what: string, value: unknown): void {
  errors.push(`${path}: se esperaba ${what}, llegó ${preview(value)}`);
}

export const anyValue: Check = () => {};

export const string: Check = (value, path, errors) => {
  if (typeof value !== "string") expected(errors, path, "string", value);
};

export const nonEmptyString: Check = (value, path, errors) => {
  if (typeof value !== "string" || value.trim() === "") expected(errors, path, "string no vacío", value);
};

export const boolean: Check = (value, path, errors) => {
  if (typeof value !== "boolean") expected(errors, path, "boolean", value);
};

export const number: Check = (value, path, errors) => {
  if (typeof value !== "number" || !Number.isFinite(value)) expected(errors, path, "number", value);
};

export function intRange(min = -Infinity, max = Infinity): Check {
  const what = `entero${min > -Infinity ? ` ≥ ${min}` : ""}${max < Infinity ? ` y ≤ ${max}` : ""}`;
  return (value, path, errors) => {
    if (!Number.isInteger(value) || (value as number) < min || (value as number) > max) expected(errors, path, what, value);
  };
}

export const integer: Check = intRange();

export function matches(pattern: RegExp, what: string): Check {
  return (value, path, errors) => {
    if (typeof value !== "string" || !pattern.test(value)) expected(errors, path, what, value);
  };
}

export function oneOf(...values: readonly unknown[]): Check {
  return (value, path, errors) => {
    if (!values.includes(value)) expected(errors, path, `uno de ${values.map(preview).join(", ")}`, value);
  };
}

/** Fecha y hora ISO-8601 en UTC con `Z` (03 §3), opcionalmente con fracción de segundo. */
export const isoDateTime: Check = (value, path, errors) => {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z$/.test(value) || Number.isNaN(Date.parse(value))) {
    expected(errors, path, "fecha ISO-8601 UTC con Z", value);
  }
};

export function nullable(check: Check): Check {
  return (value, path, errors) => {
    if (value !== null) check(value, path, errors);
  };
}

export function arrayOf(item: Check): Check {
  return (value, path, errors) => {
    if (!Array.isArray(value)) {
      expected(errors, path, "array", value);
      return;
    }
    value.forEach((element, index) => item(element, `${path}[${index}]`, errors));
  };
}

/**
 * Objeto con exactamente estas claves (03 §3: un campo sin valor viaja como `null`, no se
 * omite). Con `extra: "allow"` acepta claves de más; por defecto las rechaza, para que un
 * campo nuevo (o uno prohibido, como `user_email`) no pase sin que nadie lo vea.
 */
export function object(fields: Record<string, Check>, options: { extra?: "allow" | "forbid" } = {}): Check {
  return (value, path, errors) => {
    if (kind(value) !== "object") {
      expected(errors, path, "objeto", value);
      return;
    }
    const record = value as Record<string, unknown>;
    for (const [key, check] of Object.entries(fields)) {
      if (!Object.hasOwn(record, key)) {
        errors.push(`${path}.${key}: falta el campo (03 §3: los nulos se envían, no se omiten)`);
        continue;
      }
      check(record[key], `${path}.${key}`, errors);
    }
    if (options.extra !== "allow") {
      for (const key of Object.keys(record)) {
        if (!Object.hasOwn(fields, key)) errors.push(`${path}.${key}: campo que no está en el contrato`);
      }
    }
  };
}

const MAX_LINES = 25;

/** Problemas de forma de `value` (vacío si cumple). */
function shapeErrors(value: unknown, check: Check, label: string): string[] {
  const errors: string[] = [];
  check(value, label, errors);
  return errors;
}

/** Falla el test con la lista de problemas (las primeras 25 líneas) si `value` no cumple. */
export function expectShape(value: unknown, check: Check, label: string): void {
  const errors = shapeErrors(value, check, label);
  const shown = errors.length > MAX_LINES ? [...errors.slice(0, MAX_LINES), `… y ${errors.length - MAX_LINES} más`] : errors;
  expect(shown, `la respuesta real de ${label} no tiene la forma que espera la aplicación`).toEqual([]);
}
