import { afterAll } from "vitest";
import { setApiBase } from "../../src/api/client";
import { BASE_URL } from "./support/env";
import { installFetchObserver, unavailableWithoutRetryAfter } from "./support/observe";

// Cada archivo de tests usa el cliente real de la aplicación contra el frontend publicado
// (plan §3.1): `apiFetch` pide a `${BASE_URL}/api/...`, que nginx reenvía al backend.
setApiBase(BASE_URL);
installFetchObserver();

// Spec §12.1: todo `503` trae `Retry-After`. Se revisa en cada `503` que haya aparecido en
// el archivo, aunque el test que lo recibió no lo mirara.
afterAll(() => {
  const missing = unavailableWithoutRetryAfter();
  if (missing.length > 0) {
    const list = missing.map((r) => `${r.method} ${r.url} (Retry-After: ${r.retryAfter ?? "ausente"})`).join("; ");
    throw new Error(`§12.1: ${missing.length} respuesta(s) 503 sin Retry-After numérico: ${list}`);
  }
});
