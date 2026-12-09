import {
  AUDIT_ACTIONS,
  AUDIT_CATEGORIES,
  AUDIT_COLLECTIONS,
  AUDIT_SOURCES,
  type AuditAction,
  type AuditCategory,
  type AuditCollection,
  type AuditSource,
} from "../api/types";
import { parsePage } from "./pageParam";

/**
 * Filtros del explorador de `/audit` en la URL (spec §11, plan §3.4). Se leen con `get()` (si un
 * parámetro se repite, vale el primero) y solo se aceptan valores de las listas cerradas: el
 * backend no valida esta query (spec §12.1), así que la del pedido se arma siempre con lo ya
 * leído, nunca copiando la de la URL.
 */

interface AuditFilters {
  category: AuditCategory | null;
  action: AuditAction | null;
  collection: AuditCollection | null;
  source: AuditSource | null;
  /** `document_id` válido (24 hexadecimales en minúscula), el único que se manda al backend. */
  documentId: string | null;
}

export interface AuditParams extends AuditFilters {
  /**
   * Lo que va en el campo "Documento": el `document_id` de la URL sin espacios y en minúsculas,
   * sea válido o no. Si no es válido (`documentId` queda `null`), se muestra el error en el
   * campo y no se pide nada (A6).
   */
  documentIdInput: string | null;
  /** Página, entero ≥ 1 (si no, 1). */
  page: number;
}

/** Lo que se escribe en la URL. `documentIdInput` puede ser inválido: así el error sobrevive a una recarga. */
export type AuditUrlState = Omit<AuditParams, "documentId">;

const DOCUMENT_ID = /^[0-9a-f]{24}$/;

function oneOf<T extends string>(allowed: readonly T[], value: string | null): T | null {
  return value != null && (allowed as readonly string[]).includes(value) ? (value as T) : null;
}

/** Sin espacios al inicio ni al final y en minúsculas (el auditor solo acepta minúsculas); vacío → `null`. */
export function normalizeDocumentId(raw: string | null | undefined): string | null {
  const value = (raw ?? "").trim().toLowerCase();
  return value === "" ? null : value;
}

/** `^[0-9a-f]{24}$`, sobre un valor ya normalizado. */
export function isValidDocumentId(value: string): boolean {
  return DOCUMENT_ID.test(value);
}

export function parseAuditParams(search: URLSearchParams): AuditParams {
  const documentIdInput = normalizeDocumentId(search.get("document_id"));
  return {
    category: oneOf(AUDIT_CATEGORIES, search.get("category")),
    action: oneOf(AUDIT_ACTIONS, search.get("action")),
    collection: oneOf(AUDIT_COLLECTIONS, search.get("collection")),
    source: oneOf(AUDIT_SOURCES, search.get("source")),
    documentId: documentIdInput != null && isValidDocumentId(documentIdInput) ? documentIdInput : null,
    documentIdInput,
    page: parsePage(search.get("page")),
  };
}

/** Query de la URL de `/audit` con los valores ya leídos, en un orden fijo. `page` solo si es > 1. */
export function auditSearchParams(state: AuditUrlState): URLSearchParams {
  const search = new URLSearchParams();
  if (state.category) search.set("category", state.category);
  if (state.action) search.set("action", state.action);
  if (state.collection) search.set("collection", state.collection);
  if (state.source) search.set("source", state.source);
  if (state.documentIdInput) search.set("document_id", state.documentIdInput);
  if (state.page > 1) search.set("page", String(state.page));
  return search;
}

/** Si hay algún filtro (no cuenta la página). Un `document_id` inválido también cuenta. */
export function hasActiveFilters(params: Pick<AuditParams, "category" | "action" | "collection" | "source" | "documentIdInput">): boolean {
  return params.category != null || params.action != null || params.collection != null || params.source != null || params.documentIdInput != null;
}
