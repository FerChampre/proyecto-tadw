/**
 * Registro de todas las respuestas HTTP que ve un archivo de tests (lo instala `setup.ts`).
 *
 * Sirve para dos cosas que `apiFetch` no expone: el status exacto de una respuesta `2xx`
 * (el `202` del `POST` de reseñas) y el encabezado `Retry-After` de cada `503` que aparezca
 * en cualquier test (spec §12.1: "todo `503` trae `Retry-After: 5`").
 */
export interface ObservedResponse {
  method: string;
  url: string;
  status: number;
  retryAfter: string | null;
}

interface Store {
  installed: boolean;
  responses: ObservedResponse[];
}

const KEY = Symbol.for("dcic-flix26.system-tests.responses");

function store(): Store {
  const holder = globalThis as typeof globalThis & { [KEY]?: Store };
  holder[KEY] ??= { installed: false, responses: [] };
  return holder[KEY];
}

function describeRequest(input: RequestInfo | URL, init?: RequestInit): { method: string; url: string } {
  if (input instanceof Request) {
    return { method: (init?.method ?? input.method).toUpperCase(), url: input.url };
  }
  return { method: (init?.method ?? "GET").toUpperCase(), url: String(input) };
}

/** Envuelve `globalThis.fetch` (una sola vez) para registrar cada respuesta. */
export function installFetchObserver(): void {
  const current = store();
  if (current.installed) return;
  current.installed = true;
  const original = globalThis.fetch.bind(globalThis);
  globalThis.fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const request = describeRequest(input, init);
    const response = await original(input, init);
    current.responses.push({ ...request, status: response.status, retryAfter: response.headers.get("Retry-After") });
    return response;
  };
}

export function observedResponses(): readonly ObservedResponse[] {
  return store().responses;
}

/** La última respuesta registrada que cumple la condición. */
export function lastObserved(predicate: (response: ObservedResponse) => boolean): ObservedResponse | undefined {
  return observedResponses().findLast(predicate);
}

/** Los `503` vistos hasta ahora que no traen `Retry-After` numérico (spec §12.1). */
export function unavailableWithoutRetryAfter(): ObservedResponse[] {
  return observedResponses().filter((r) => r.status === 503 && !/^\s*\d+\s*$/.test(r.retryAfter ?? ""));
}
