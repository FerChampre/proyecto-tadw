import { useFormat } from "../i18n/format";
import { useMessages } from "../i18n/messages";
import { Button } from "./Button";
import { ChevronLeftIcon, ChevronRightIcon } from "./icons";
import { paginationMessages } from "./Pagination.messages";

export interface PaginationProps {
  /** Página actual, desde 1. */
  page: number;
  /** Cantidad de páginas (⌈total / tamaño⌉, ver `totalPages` en `lib/format.ts`). */
  totalPages: number;
  onPageChange: (page: number) => void;
  /** Deshabilita los dos botones (por ejemplo, mientras carga). */
  disabled?: boolean;
  /** Nombre accesible de la navegación (por defecto, "Paginación"). */
  label?: string;
  className?: string;
}

/** "Anterior", "Página X de Y" y "Siguiente" (spec §7, §8). */
export function Pagination({ page, totalPages, onPageChange, disabled = false, label, className = "" }: PaginationProps) {
  const t = useMessages(paginationMessages);
  const { formatCount } = useFormat();
  const last = Math.max(1, totalPages);
  return (
    <nav aria-label={label ?? t.label} className={`flex items-center justify-between gap-3 sm:justify-center sm:gap-6 ${className}`}>
      <Button variant="ghost" onClick={() => onPageChange(page - 1)} disabled={disabled || page <= 1} className="pl-2.5">
        <ChevronLeftIcon />
        {t.previous}
      </Button>
      <p className="text-sm font-medium text-humo tabular-nums">{t.pageOf(formatCount(page) ?? String(page), formatCount(last) ?? String(last))}</p>
      <Button variant="ghost" onClick={() => onPageChange(page + 1)} disabled={disabled || page >= last} className="pr-2.5">
        {t.next}
        <ChevronRightIcon />
      </Button>
    </nav>
  );
}
