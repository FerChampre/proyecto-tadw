/**
 * Configuración de los tests de nivel 4 (spec §14, plan §7): contra qué sistema corren.
 *
 * - `BASE_URL`: el frontend publicado en el host. Por defecto, `http://localhost:8080`.
 * - `COMPOSE_PROJECT_NAME`: el proyecto de Compose donde está el contenedor `frontend` (N8).
 *   Por defecto, `dcic-flix26` (el `name:` de `docker-compose.yml`).
 */
export const BASE_URL = resolveBaseUrl();

/**
 * En los workers, Vitest pisa `process.env.BASE_URL` con el `base` de Vite (`"/"`):
 * `vitest.system.config.ts` lee el `BASE_URL` real y lo pasa como `SYSTEM_BASE_URL`.
 * En `globalSetup` (proceso principal) todavía vale el `BASE_URL` original.
 */
function resolveBaseUrl(): string {
  const candidates = [process.env.SYSTEM_BASE_URL, process.env.BASE_URL];
  const absolute = candidates.find((value) => value && /^https?:\/\//.test(value));
  return (absolute ?? "http://localhost:8080").replace(/\/+$/, "");
}

export const COMPOSE_PROJECT = process.env.COMPOSE_PROJECT_NAME || "dcic-flix26";

/** URL absoluta de una ruta del frontend (`/`, `/health`, `/movies/…`). */
export function frontendUrl(path: string): URL {
  return new URL(path, BASE_URL);
}

/** Usuario fijo de los tests que escriben (plan §8): siempre el mismo, para no ensuciar la base. */
export const TEST_USER_ID = "usr_2000";

/** Búsqueda de la que sale la película fija de los tests: el primer resultado (orden estable del backend). */
export const TEST_MOVIE_QUERY = "matrix";
