import { useQuery, useQueryClient } from "@tanstack/react-query";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, type ReactNode } from "react";
import { ApiError, isRetryable } from "../api/client";
import { getStatus } from "../api/endpoints";
import { queryKeys } from "../api/queryKeys";
import type { Features, StatusResponse, SystemState } from "../api/types";
import { useConfig } from "../config";
import { useGetLang } from "../i18n/LangProvider";
import { statusMessages } from "../i18n/vocabulary";
import { resolveMessages } from "../i18n/messages";
import { mergeSessionStatus, parseStatus, statusPollInterval } from "./statusLogic";
import { useToasts } from "./toasts";

/**
 * Estado del sistema (spec §5, plan §3.2, F19).
 *
 * `GET /api/status` se consulta cada `statusFastMs` hasta que el estado de la sesión es
 * `indexed`, y después cada `statusSlowMs`; si la última consulta falló, vuelve a `statusFastMs`.
 * Se pausa con la pestaña en segundo plano y se repite apenas vuelve a estar visible.
 *
 * **En una sesión el estado nunca baja**: la consulta guarda como dato el estado más alto visto
 * (con sus `features`), así un `initializing` del backend reiniciado no bloquea nada (E8).
 *
 * **No depende del idioma** (cambio 01, spec §4.2, L9): la clave no lleva `lang`, así que cambiar de
 * idioma no reinicia el estado de la sesión ni repite los avisos de desbloqueo. Cada pedido sale con
 * el idioma vigente (`useGetLang()`).
 */

export interface SystemStatus {
  /** Si ya llegó alguna respuesta de `/api/status` en la sesión. */
  known: boolean;
  /** Estado más alto visto en la sesión; `null` mientras `known` es `false`. */
  state: SystemState | null;
  /** `features` del estado de la sesión; todas en `false` mientras `known` es `false`. */
  features: Features;
  /** Si la última consulta falló (red caída o `503`): "No hay conexión con el servidor…". */
  connectionError: boolean;
  /** Vuelve a consultar el estado enseguida (por ejemplo, después de un `503 not_ready`). */
  recheck: () => void;
}

const DISABLED: Features = { vote: false, recommendations: false, chat: false };

const StatusContext = createContext<SystemStatus | null>(null);

export function StatusProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const config = useConfig();
  const { showToast } = useToasts();
  const getLang = useGetLang();

  const query = useQuery({
    queryKey: queryKeys.status,
    queryFn: async ({ signal }) => {
      const next = parseStatus(await getStatus({ signal, lang: getLang() }));
      const session = queryClient.getQueryData<StatusResponse>(queryKeys.status);
      if (next) return mergeSessionStatus(session, next);
      if (session) return session;
      throw new ApiError({ status: 200, code: "internal_error", message: "respuesta de /api/status inválida" });
    },
    refetchInterval: (q) => statusPollInterval(q.state.data?.state ?? null, q.state.status === "error", config),
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: true,
    retry: false,
    staleTime: 0,
    gcTime: Infinity,
  });

  const session = query.data ?? null;
  const vote = session?.features.vote ?? null;
  const recommendations = session?.features.recommendations ?? null;

  // Aviso breve solo si había un valor anterior conocido en `false` que pasó a `true`:
  // en un warm start (`indexed` desde la primera respuesta) no se muestra nada (E4).
  const previous = useRef<{ vote: boolean | null; recommendations: boolean | null }>({ vote: null, recommendations: null });
  useEffect(() => {
    const before = previous.current;
    // El aviso sale en el idioma vigente cuando se desbloquea.
    const t = resolveMessages(statusMessages, getLang());
    if (before.vote === false && vote === true) showToast(t.unlockVote);
    if (before.recommendations === false && recommendations === true) showToast(t.unlockRecommendations);
    previous.current = { vote, recommendations };
  }, [vote, recommendations, showToast, getLang]);

  // E6: cuando vuelve la conexión, las lecturas que fallaron mientras el backend estaba caído se
  // vuelven a pedir solas, sin "Reintentar" (las escrituras no se reintentan, spec §12).
  const connectionError = query.isError;
  const wasDown = useRef(false);
  useEffect(() => {
    if (connectionError) {
      wasDown.current = true;
      return;
    }
    if (!wasDown.current) return;
    wasDown.current = false;
    void queryClient.refetchQueries({ type: "active", predicate: (q) => q.state.status === "error" && isRetryable(q.state.error) });
  }, [connectionError, queryClient]);

  const recheck = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: queryKeys.status });
  }, [queryClient]);

  const value = useMemo<SystemStatus>(
    () => ({
      known: session != null,
      state: session?.state ?? null,
      features: session?.features ?? DISABLED,
      connectionError,
      recheck,
    }),
    [session, connectionError, recheck],
  );

  return <StatusContext.Provider value={value}>{children}</StatusContext.Provider>;
}

// oxlint-disable-next-line react/only-export-components
export function useSystemStatus(): SystemStatus {
  const value = useContext(StatusContext);
  if (!value) throw new Error("useSystemStatus necesita <StatusProvider>");
  return value;
}

/** `{vote, recommendations, chat}` del estado de la sesión; todas en `false` hasta la primera respuesta. */
// oxlint-disable-next-line react/only-export-components
export function useFeatures(): Features {
  return useSystemStatus().features;
}
