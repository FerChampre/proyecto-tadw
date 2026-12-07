import type { ReactNode } from "react";

export interface EmptyStateProps {
  /** La oración que dice qué pasa ("No encontramos películas"). */
  title: ReactNode;
  message?: ReactNode;
  /** La acción que lo resuelve (por ejemplo, "Limpiar filtros" o "Ir a la página 1"). */
  action?: ReactNode;
  className?: string;
}

/**
 * Estado vacío o informativo: "No encontramos películas", "Todavía no hay reseñas…", "en espera".
 * Sin ilustraciones: una oración y la acción que lo resuelve (spec §5.5). Alineado a la izquierda,
 * como el resto del contenido.
 */
export function EmptyState({ title, message, action, className = "" }: EmptyStateProps) {
  return (
    <div className={`flex flex-col items-start gap-2 rounded-xl bg-butaca px-5 py-6 sm:px-6 ${className}`}>
      <p className="max-w-prose text-base font-semibold text-pantalla">{title}</p>
      {message && <div className="max-w-prose text-sm text-humo">{message}</div>}
      {action && <div className="mt-2 flex flex-wrap items-center gap-2">{action}</div>}
    </div>
  );
}
