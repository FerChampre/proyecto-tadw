import type { ReactNode } from "react";
import { useMessages } from "../i18n/messages";
import { Button } from "./Button";
import { errorStateMessages } from "./ErrorState.messages";

export interface ErrorStateProps {
  /** Texto principal (de `i18n/vocabulary.ts`, nunca el `message` del backend). */
  message: ReactNode;
  title?: ReactNode;
  /** Si viene, se muestra el botón "Reintentar" (o `retryLabel`). */
  onRetry?: () => void;
  retryLabel?: string;
  /** Otra acción (por ejemplo, un enlace al catálogo). */
  action?: ReactNode;
  className?: string;
}

/** Marca de error: un círculo en `alerta`, decorativo. */
function AlertDot() {
  return <span aria-hidden="true" className="mt-[0.45rem] h-2 w-2 shrink-0 rounded-full bg-alerta" />;
}

/**
 * Error de una sección o pantalla, anunciado como alerta. Dice qué pasó y ofrece la acción que
 * lo resuelve (spec §5.5, §12).
 */
export function ErrorState({ message, title, onRetry, retryLabel, action, className = "" }: ErrorStateProps) {
  const t = useMessages(errorStateMessages);
  return (
    <div role="alert" className={`flex flex-col items-start gap-3 rounded-xl bg-alerta-suave px-5 py-5 sm:px-6 ${className}`}>
      <div className="flex items-start gap-3">
        <AlertDot />
        <div className="flex min-w-0 flex-col gap-1">
          {title && <p className="text-base font-semibold text-pantalla">{title}</p>}
          <p className="max-w-prose text-sm text-pantalla/85">{message}</p>
        </div>
      </div>
      {(onRetry || action) && (
        <div className="flex flex-wrap items-center gap-2 pl-5">
          {onRetry && (
            <Button variant="secondary" onClick={onRetry}>
              {retryLabel ?? t.retry}
            </Button>
          )}
          {action}
        </div>
      )}
    </div>
  );
}

/**
 * Error en una línea, anunciado como alerta, cuando los datos que ya se ven siguen siendo útiles:
 * una actualización que falló o un envío rechazado.
 */
export function InlineError({ children }: { children: ReactNode }) {
  return (
    <p role="alert" className="flex items-start gap-2.5 rounded-lg bg-alerta-suave px-3.5 py-2.5 text-sm text-pantalla/90">
      <AlertDot />
      <span className="min-w-0">{children}</span>
    </p>
  );
}
