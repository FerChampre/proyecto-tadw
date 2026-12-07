import { useMessages } from "../i18n/messages";
import { useVocabulary } from "../i18n/vocabulary";
import { useSystemStatus } from "../state/status";
import { statusBannerMessages } from "./StatusBanner.messages";

/** Punto de color que dice de qué se trata el aviso; decorativo (el texto dice lo mismo). */
function Dot({ className }: { className: string }) {
  return <span aria-hidden="true" className={`mt-[0.45rem] h-2 w-2 shrink-0 rounded-full ${className}`} />;
}

/**
 * Banda de estado debajo del encabezado (spec §5): el aviso del estado de la sesión (ninguno en
 * `indexed` ni antes de la primera respuesta) y, si `/api/status` falla, "No hay conexión…".
 * Es una región *live* cortés que está siempre en el DOM, para que los cambios se anuncien.
 *
 * Va fija con el encabezado (la posiciona `Layout`). El punto es `marquesina` mientras falta
 * algo, `bien` cuando ya se puede publicar (`curation_finished`) y `alerta` sin conexión.
 */
export function StatusBanner() {
  const t = useMessages(statusBannerMessages);
  const { state, connectionError } = useSystemStatus();
  const { statusBannerText, status } = useVocabulary();
  const text = state ? statusBannerText(state) : null;
  const curated = state === "curation_finished";

  return (
    <div role="status" aria-live="polite" aria-label={t.label}>
      {(connectionError || text) && (
        <div className="border-b border-linea bg-butaca/95 backdrop-blur-md">
          <div className="flex flex-col gap-1.5 px-gutter py-2.5">
            {connectionError && (
              <p className="flex max-w-[70ch] items-start gap-2.5 text-sm text-alerta">
                <Dot className="bg-alerta" />
                {status.connectionError}
              </p>
            )}
            {text && (
              <p className="flex max-w-[70ch] items-start gap-2.5 text-sm text-pantalla/90">
                <Dot className={curated ? "bg-bien" : "bg-marquesina"} />
                {text}
              </p>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
