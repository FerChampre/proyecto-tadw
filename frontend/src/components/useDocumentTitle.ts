import { useEffect } from "react";

const APP_NAME = "DCIC-Flix26";

/**
 * Título de la pestaña: `"<título> · DCIC-Flix26"`, o `"DCIC-Flix26"` sin título (spec §8).
 * Pasá `undefined` mientras el dato carga.
 */
export function useDocumentTitle(title?: string | null): void {
  useEffect(() => {
    document.title = title ? `${title} · ${APP_NAME}` : APP_NAME;
  }, [title]);
}
