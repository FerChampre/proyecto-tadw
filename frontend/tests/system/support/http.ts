import { ApiError } from "../../../src/api/client";

/** El `ApiError` con el que falla `promise`; si se resuelve o falla con otra cosa, el test falla. */
export async function catchApiError(promise: Promise<unknown>): Promise<ApiError> {
  let value: unknown;
  try {
    value = await promise;
  } catch (error) {
    if (error instanceof ApiError) return error;
    throw error;
  }
  throw new Error(`se esperaba un ApiError y la respuesta fue exitosa: ${JSON.stringify(value)?.slice(0, 200)}`);
}

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

/**
 * Repite `fn` mientras falle con `503 dependency_unavailable` (por ejemplo, el recomendador
 * cargando su modelo en un warm start, 05 §1), respetando `Retry-After`, hasta `timeoutMs`.
 */
export async function retryWhileUnavailable<T>(fn: () => Promise<T>, timeoutMs = 30_000): Promise<T> {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    try {
      return await fn();
    } catch (error) {
      const retryable = error instanceof ApiError && error.status === 503 && error.code === "dependency_unavailable";
      if (!retryable || Date.now() >= deadline) throw error;
      await sleep(Math.min((error.retryAfterS ?? 2) * 1_000, Math.max(0, deadline - Date.now())));
    }
  }
}

/**
 * Llama a `fn` cada `intervalMs` hasta que devuelve algo distinto de `undefined`, o falla
 * con `description` al pasar `timeoutMs`.
 */
export async function eventually<T>(
  fn: () => Promise<T | undefined>,
  { timeoutMs, intervalMs = 1_000, description }: { timeoutMs: number; intervalMs?: number; description: string },
): Promise<T> {
  const deadline = Date.now() + timeoutMs;
  let lastError: unknown;
  for (;;) {
    try {
      const value = await fn();
      if (value !== undefined) return value;
    } catch (error) {
      lastError = error;
    }
    if (Date.now() >= deadline) {
      const cause = lastError instanceof Error ? ` (último error: ${lastError.message})` : "";
      throw new Error(`Pasaron ${timeoutMs / 1_000} s sin que ${description}${cause}`);
    }
    await sleep(intervalMs);
  }
}
