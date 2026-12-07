import { BASE_URL } from "./support/env";

/**
 * Antes de todo: el sistema tiene que estar levantado. Si `BASE_URL/health` no responde,
 * se corta la corrida con un mensaje claro en vez de fallar cada test por separado.
 */
export default async function checkSystemIsUp(): Promise<void> {
  try {
    const response = await fetch(new URL("/health", BASE_URL), { signal: AbortSignal.timeout(5_000) });
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
  } catch (error) {
    const reason = error instanceof Error ? error.message : String(error);
    throw new Error(
      `Los tests de nivel 4 necesitan el sistema levantado y ${BASE_URL}/health no respondió (${reason}). ` +
        "Levantá el compose (docker compose up -d --build) o apuntá BASE_URL al frontend publicado.",
    );
  }
}
