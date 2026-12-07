import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { CheckIcon, CloseIcon } from "../components/icons";
import { useConfig } from "../config";
import { useMessages } from "../i18n/messages";
import { toastsMessages } from "./toasts.messages";

/**
 * Avisos breves ("Ya podés publicar reseñas"…), anunciados a los lectores de pantalla con una
 * región *live* cortés (spec §5, Q2). Sin librería: es un componente chico (plan §1).
 */

interface Toast {
  id: number;
  message: string;
}

interface ToastsContextValue {
  toasts: Toast[];
  /** Muestra un aviso que se cierra solo a los `config.toastMs`. */
  showToast: (message: string) => void;
  dismissToast: (id: number) => void;
}

const ToastsContext = createContext<ToastsContextValue | null>(null);

export function ToastProvider({ children }: { children: ReactNode }) {
  const { toastMs } = useConfig();
  const [toasts, setToasts] = useState<Toast[]>([]);
  const nextId = useRef(1);
  const timers = useRef(new Map<number, ReturnType<typeof setTimeout>>());

  const dismissToast = useCallback((id: number) => {
    const timer = timers.current.get(id);
    if (timer) clearTimeout(timer);
    timers.current.delete(id);
    setToasts((current) => current.filter((toast) => toast.id !== id));
  }, []);

  const showToast = useCallback(
    (message: string) => {
      const id = nextId.current++;
      setToasts((current) => [...current, { id, message }]);
      timers.current.set(id, setTimeout(() => dismissToast(id), toastMs));
    },
    [dismissToast, toastMs],
  );

  useEffect(() => {
    const pending = timers.current;
    return () => {
      for (const timer of pending.values()) clearTimeout(timer);
      pending.clear();
    };
  }, []);

  const value = useMemo(() => ({ toasts, showToast, dismissToast }), [toasts, showToast, dismissToast]);
  return <ToastsContext.Provider value={value}>{children}</ToastsContext.Provider>;
}

// oxlint-disable-next-line react/only-export-components
export function useToasts(): ToastsContextValue {
  const value = useContext(ToastsContext);
  if (!value) throw new Error("useToasts necesita <ToastProvider>");
  return value;
}

/**
 * Región de los avisos. Está siempre en el DOM para que los lectores de pantalla la anuncien.
 * Cada aviso es un panel un escalón arriba del fondo, sin sombra (spec §5.3), con la marca de
 * confirmación en `bien`. Aparece con un movimiento corto: responde a algo que cambió.
 */
export function ToastViewport() {
  const t = useMessages(toastsMessages);
  const { toasts, dismissToast } = useToasts();
  return (
    <div
      role="status"
      aria-live="polite"
      aria-label={t.region}
      className="pointer-events-none fixed inset-x-0 bottom-0 z-50 flex flex-col items-center gap-2 p-4 sm:items-end sm:px-gutter sm:py-6"
    >
      {toasts.map((toast) => (
        <div
          key={toast.id}
          className="pointer-events-auto flex w-full max-w-sm animate-toast-in items-start gap-3 rounded-xl bg-butaca-2 px-4 py-3 text-pantalla ring-1 ring-linea motion-reduce:animate-none"
        >
          <CheckIcon className="mt-0.5 h-4 w-4 shrink-0 text-bien" />
          <p className="flex-1 text-sm font-medium">{toast.message}</p>
          <button
            type="button"
            onClick={() => dismissToast(toast.id)}
            className="-m-1 rounded p-1 text-humo transition-colors hover:text-pantalla"
            aria-label={t.dismiss}
          >
            <CloseIcon />
          </button>
        </div>
      ))}
    </div>
  );
}
