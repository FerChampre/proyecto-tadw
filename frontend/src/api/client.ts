import { LANG_COOKIE, type Lang } from "../i18n/lang";
import { isSystemState, type ErrorCode, type SystemState } from "./types";

/**
 * Cliente HTTP de la API pública (plan §3.1). Todos los pedidos van a `${API_BASE}/api/...`:
 * `""` en el navegador (mismo origen), `http://localhost:8080` en los tests de nivel 4.
 */
let apiBase = "";

/** Cambia el origen de la API (tests de nivel 4, entorno `node`). `""` vuelve al mismo origen. */
export function setApiBase(base: string): void {
  apiBase = base.replace(/\/+$/, "");
}

/**
 * URL absoluta de un pedido. En jsdom/Node, `fetch` no acepta rutas relativas, así que se
 * resuelve contra el origen de la página cuando `API_BASE` está vacío.
 */
export function apiUrl(path: string): URL {
  const base = apiBase || globalThis.location?.origin;
  if (!base) {
    throw new Error("API base desconocida: llamá a setApiBase() fuera del navegador.");
  }
  return new URL(path, base);
}

export interface ApiErrorInit {
  status: number;
  code: ErrorCode | (string & {});
  message: string;
  field?: string | null;
  state?: SystemState | null;
  retryAfterS?: number | null;
  details?: unknown;
}

/**
 * Error de la API con el cuerpo de 03 §4.1 ya interpretado. Los textos para el usuario salen
 * de `code`, `field` y `state` (ver `i18n/vocabulary.ts`), nunca de `message` (F9).
 *
 * - `status`: HTTP, o `0` si no hubo respuesta (red caída).
 * - `code`: el del cuerpo. Red caída o cuerpo que no es JSON → `dependency_unavailable`.
 * - `field`: `details.field` (qué dato es inválido en un `400`).
 * - `state`: `details.state` de un `503 not_ready`.
 * - `retryAfterS`: encabezado `Retry-After` en segundos, si vino.
 */
export class ApiError extends Error {
  readonly status: number;
  readonly code: ErrorCode | (string & {});
  readonly field: string | null;
  readonly state: SystemState | null;
  readonly retryAfterS: number | null;
  readonly details: unknown;

  constructor(init: ApiErrorInit) {
    super(init.message);
    this.name = "ApiError";
    this.status = init.status;
    this.code = init.code;
    this.field = init.field ?? null;
    this.state = init.state ?? null;
    this.retryAfterS = init.retryAfterS ?? null;
    this.details = init.details ?? null;
  }
}

export function isApiError(error: unknown): error is ApiError {
  return error instanceof ApiError;
}

/** Errores transitorios que se reintentan (plan §3.1): `503 dependency_unavailable` o red caída. */
export function isRetryable(error: unknown): boolean {
  return isApiError(error) && error.code === "dependency_unavailable";
}

/** `Retry-After` en segundos (solo la forma numérica, que es la que usan nginx y el backend). */
export function parseRetryAfter(value: string | null): number | null {
  if (value == null || !/^\s*\d+\s*$/.test(value)) return null;
  return Number.parseInt(value, 10);
}

function codeForStatus(status: number): ErrorCode {
  if (status === 400 || status === 405) return "invalid_request";
  if (status === 404) return "not_found";
  if (status === 503 || status === 502 || status === 504) return "dependency_unavailable";
  return "internal_error";
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value) ? (value as Record<string, unknown>) : null;
}

async function readJson(response: Response): Promise<{ ok: true; value: unknown } | { ok: false }> {
  try {
    const text = await response.text();
    return { ok: true, value: JSON.parse(text) as unknown };
  } catch {
    return { ok: false };
  }
}

function errorFromBody(response: Response, body: unknown): ApiError {
  const retryAfterS = parseRetryAfter(response.headers.get("Retry-After"));
  const error = asRecord(asRecord(body)?.error);
  if (!error || typeof error.code !== "string") {
    return new ApiError({
      status: response.status,
      code: codeForStatus(response.status),
      message: `HTTP ${response.status}`,
      retryAfterS,
    });
  }
  const details = asRecord(error.details);
  return new ApiError({
    status: response.status,
    code: error.code,
    message: typeof error.message === "string" ? error.message : `HTTP ${response.status}`,
    field: typeof details?.field === "string" ? details.field : null,
    state: isSystemState(details?.state) ? details.state : null,
    retryAfterS,
    details: error.details ?? null,
  });
}

export interface RequestOptions {
  signal?: AbortSignal;
  /** Idioma de la interfaz: con `"es"` el pedido lleva la cookie `lang=es`; en inglés no la lleva (spec §4.1, F25). */
  lang?: Lang;
}

/** `RequestInit` más el idioma de la interfaz. */
export type ApiRequestInit = RequestInit & Pick<RequestOptions, "lang">;

/** Cuerpo ya interpretado y encabezado `Content-Language` (`null` si no vino). */
export interface ApiResponse<T> {
  data: T;
  contentLanguage: string | null;
}

/**
 * El idioma del pedido va en la cookie `lang`, nunca en la query (spec del cambio §4.1, F25). El
 * cliente **no escribe la cookie**: la escribe solo el selector de idioma, así una pestaña vieja
 * no pisa la elección hecha en otra.
 *
 * - **Navegador:** `fetch` manda la cookie real al mismo origen; no hace falta nada.
 * - **Fuera del navegador** (los tests corren en Node, donde `fetch` no manda las cookies del
 *   documento): con `lang === "es"` el mismo valor va en el encabezado `Cookie`. El navegador
 *   descarta ese encabezado, que es de los prohibidos, y manda la cookie real.
 */
function applyLangCookie(headers: Headers, lang: Lang | undefined): void {
  if (lang === "es") headers.set("Cookie", `${LANG_COOKIE}=es`);
}

/**
 * Hace el pedido y devuelve el JSON. Si la respuesta no es `2xx`, lanza `ApiError`.
 * Una cancelación (`signal`) se relanza tal cual, para que TanStack Query la reconozca.
 */
export async function apiFetch<T>(path: string, init: ApiRequestInit = {}): Promise<T> {
  return (await apiFetchWithMeta<T>(path, init)).data;
}

/**
 * Igual que `apiFetch`, pero devuelve además `Content-Language` (spec §4.3): lo usan la ficha y
 * las reseñas, que traen texto libre traducible.
 */
export async function apiFetchWithMeta<T>(path: string, { lang, ...init }: ApiRequestInit = {}): Promise<ApiResponse<T>> {
  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  if (init.body != null && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  // Fuera del `try`: un error de configuración (origen de la API desconocido o inválido) se
  // relanza tal cual, en vez de confundirse con una red caída.
  const url = apiUrl(path);
  applyLangCookie(headers, lang);
  let response: Response;
  try {
    response = await fetch(url, { ...init, headers });
  } catch (cause) {
    if (init.signal?.aborted) throw cause;
    throw new ApiError({
      status: 0,
      code: "dependency_unavailable",
      message: cause instanceof Error ? cause.message : "network error",
    });
  }

  const body = await readJson(response);
  if (init.signal?.aborted) {
    throw init.signal.reason ?? new DOMException("Aborted", "AbortError");
  }
  if (!body.ok) {
    // Un cuerpo que no es JSON (por ejemplo, una página HTML de un proxy) se trata como
    // dependencia caída (spec §12). Se conserva el status HTTP para diagnóstico.
    throw new ApiError({
      status: response.status,
      code: "dependency_unavailable",
      message: `HTTP ${response.status}: el cuerpo no es JSON`,
      retryAfterS: parseRetryAfter(response.headers.get("Retry-After")),
    });
  }
  if (!response.ok) {
    throw errorFromBody(response, body.value);
  }
  return { data: body.value as T, contentLanguage: response.headers.get("Content-Language") };
}
