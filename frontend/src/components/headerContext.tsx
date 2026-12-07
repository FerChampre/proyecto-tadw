import { createContext, useCallback, useContext, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";

/**
 * Lo que las pantallas le piden al encabezado (cambio 01, plan §5), sin conocerlo:
 *
 * - **Encabezado transparente** (`useHeaderOverlay`): la destacada y la ficha lo activan
 *   mientras están montadas, porque su `Billboard` empieza debajo del encabezado. Mientras haya
 *   alguna activa y la página esté arriba de todo, el encabezado es transparente con un
 *   degradado; si no, es `sala` sólido (spec §5.5).
 * - **Búsqueda pendiente** (`useTakePendingSearch`): lo escrito en el buscador del encabezado que
 *   todavía no se aplicó (la espera de 300 ms). El filtro de género del catálogo lo usa para
 *   pedir la búsqueda y el género juntos (C3).
 *
 * Lo provee `Layout`. Sin proveedor (tests de un componente suelto), los hooks no hacen nada.
 */

interface HeaderContextValue {
  /** Cuántos componentes montados piden el encabezado transparente. */
  overlayCount: number;
  setOverlay: (delta: 1 | -1) => void;
  registerPendingSearch: (take: (() => string | null) | null) => void;
  takePendingSearch: () => string | null;
  chatOpen: boolean;
  openChat: () => void;
  closeChat: () => void;
  toggleChat: () => void;
}

const HeaderContext = createContext<HeaderContextValue | null>(null);

export function HeaderProvider({ children }: { children: ReactNode }) {
  const [overlayCount, setOverlayCount] = useState(0);
  const [chatOpen, setChatOpen] = useState(false);
  const setOverlay = useCallback((delta: 1 | -1) => setOverlayCount((count) => Math.max(0, count + delta)), []);
  const pendingSearch = useRef<(() => string | null) | null>(null);
  const registerPendingSearch = useCallback((take: (() => string | null) | null) => {
    pendingSearch.current = take;
  }, []);
  const takePendingSearch = useCallback(() => pendingSearch.current?.() ?? null, []);
  const openChat = useCallback(() => setChatOpen(true), []);
  const closeChat = useCallback(() => setChatOpen(false), []);
  const toggleChat = useCallback(() => setChatOpen((open) => !open), []);
  const value = useMemo(
    () => ({ overlayCount, setOverlay, registerPendingSearch, takePendingSearch, chatOpen, openChat, closeChat, toggleChat }),
    [overlayCount, setOverlay, registerPendingSearch, takePendingSearch, chatOpen, openChat, closeChat, toggleChat],
  );
  return <HeaderContext.Provider value={value}>{children}</HeaderContext.Provider>;
}

const noop = () => {};

/** Estado del panel lateral del asistente cinéfilo, provisto por `HeaderProvider`. */
// oxlint-disable-next-line react/only-export-components
export function useChatDrawer() {
  const ctx = useContext(HeaderContext);
  return {
    chatOpen: ctx?.chatOpen ?? false,
    openChat: ctx?.openChat ?? noop,
    closeChat: ctx?.closeChat ?? noop,
    toggleChat: ctx?.toggleChat ?? noop,
  };
}

/**
 * Pide el encabezado transparente mientras el componente está montado y `enabled` es `true`.
 * Se aplica antes de pintar (`useLayoutEffect`), así el contenido no salta (Q9).
 */
// oxlint-disable-next-line react/only-export-components
export function useHeaderOverlay(enabled = true): void {
  const setOverlay = useContext(HeaderContext)?.setOverlay;
  useLayoutEffect(() => {
    if (!enabled || !setOverlay) return;
    setOverlay(1);
    return () => setOverlay(-1);
  }, [enabled, setOverlay]);
}

/** Si alguna pantalla pidió el encabezado transparente (lo leen `Layout` y `Header`). */
// oxlint-disable-next-line react/only-export-components
export function useHeaderOverlayRequested(): boolean {
  return (useContext(HeaderContext)?.overlayCount ?? 0) > 0;
}

/**
 * Para `HeaderSearch`: registra la función que entrega (y cancela) la búsqueda escrita que
 * todavía no se aplicó.
 */
// oxlint-disable-next-line react/only-export-components
export function useRegisterPendingSearch(take: () => string | null): void {
  const register = useContext(HeaderContext)?.registerPendingSearch;
  const latest = useRef(take);
  useLayoutEffect(() => {
    latest.current = take;
  });
  useLayoutEffect(() => {
    if (!register) return;
    register(() => latest.current());
    return () => register(null);
  }, [register]);
}

/**
 * Devuelve una función que entrega la búsqueda escrita en el encabezado que todavía no se aplicó
 * (ya sin espacios al inicio ni al final) y cancela su espera; `null` si no hay ninguna pendiente.
 */
// oxlint-disable-next-line react/only-export-components
export function useTakePendingSearch(): () => string | null {
  return useContext(HeaderContext)?.takePendingSearch ?? noPendingSearch;
}

const noPendingSearch = () => null;
