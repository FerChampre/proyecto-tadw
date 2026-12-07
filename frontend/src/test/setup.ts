import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterAll, afterEach, beforeAll } from "vitest";
import { setApiBase } from "../api/client";
import { mockBackend, server } from "./mockBackend";

// jsdom no implementa el scroll; React Router (`ScrollRestoration`) y el selector lo usan.
window.scrollTo = () => {};
Element.prototype.scrollIntoView = function scrollIntoView() {};

beforeAll(() => {
  setApiBase("");
  // MSW 3 reemplazó `onUnhandledRequest` por `onUnhandledFrame`.
  server.listen({ onUnhandledFrame: "error" });
});

afterEach(() => {
  cleanup();
  server.resetHandlers();
  const unhandled = mockBackend.takeUnhandled();
  mockBackend.reset();
  // La cookie `lang` es global del documento: cada test parte sin ella (spec §3.1).
  document.cookie = "lang=; Path=/; Max-Age=0";
  try {
    localStorage.clear();
  } catch {
    // sin almacenamiento
  }
  if (unhandled.length > 0) {
    throw new Error(`Pedidos fuera del contrato (05 §1) sin handler en mockBackend:\n${unhandled.join("\n")}`);
  }
});

afterAll(() => {
  server.close();
});
