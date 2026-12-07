import { useMessages } from "../i18n/messages";
import { Button } from "./Button";
import { RefreshIcon } from "./icons";
import { refreshButtonMessages } from "./RefreshButton.messages";

export interface RefreshButtonProps {
  onRefresh: () => void;
  /** Mientras se vuelve a pedir: el ícono gira (responde a la acción del usuario). */
  refreshing: boolean;
  disabled?: boolean;
}

/**
 * "Actualizar" de las secciones que no se vuelven a pedir solas: las reseñas después de un `202`
 * (F7) y el resumen y el explorador de `/audit` (spec §11).
 */
export function RefreshButton({ onRefresh, refreshing, disabled = false }: RefreshButtonProps) {
  const t = useMessages(refreshButtonMessages);
  return (
    <Button size="sm" variant="ghost" onClick={onRefresh} disabled={disabled} aria-busy={refreshing || undefined}>
      <RefreshIcon spinning={refreshing} />
      {t.refresh}
    </Button>
  );
}
