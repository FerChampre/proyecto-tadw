import { isSystemState, type Features, type StatusResponse, type SystemState } from "../api/types";
import type { AppConfig } from "../config";

/** Lógica pura del estado de la sesión (spec §5, F19), separada del proveedor para testearla (nivel 1). */

const STATE_RANK: Record<SystemState, number> = {
  initializing: 0,
  curation_started: 1,
  curation_finished: 2,
  indexed: 3,
};

/** Valida y normaliza la respuesta cruda; `null` si `state` no es uno de los cuatro conocidos. */
export function parseStatus(raw: unknown): StatusResponse | null {
  if (typeof raw !== "object" || raw === null) return null;
  const { state, features } = raw as { state?: unknown; features?: Partial<Features> | null };
  if (!isSystemState(state)) return null;
  return {
    state,
    features: {
      vote: features?.vote === true,
      recommendations: features?.recommendations === true,
      chat: features?.chat === true,
    },
  };
}

/** El más alto entre el estado de la sesión y la respuesta nueva, con sus `features` (F19). */
export function mergeSessionStatus(session: StatusResponse | null | undefined, next: StatusResponse): StatusResponse {
  if (!session) return next;
  return STATE_RANK[next.state] >= STATE_RANK[session.state] ? next : session;
}

/** Intervalo de la consulta, según el estado de la sesión (no la última respuesta) y si la última falló. */
export function statusPollInterval(
  sessionState: SystemState | null,
  lastFetchFailed: boolean,
  config: Pick<AppConfig, "statusFastMs" | "statusSlowMs">,
): number {
  return sessionState === "indexed" && !lastFetchFailed ? config.statusSlowMs : config.statusFastMs;
}
