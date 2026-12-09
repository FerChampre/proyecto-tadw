import type { ReactNode } from "react";

/**
 * - `ia`: lo que hace la IA ("Nota inferida por IA", "Traducido con IA", el origen LLM en
 *   `/audit`), en `proyector` y con su marca (spec §5.2, principio 3). Es el único uso de ese color.
 * - `activo`: un estado del usuario ("Usuario activo"), en `marquesina`.
 * - `neutral`: un dato de vocabulario cerrado ("Serie").
 */
export type BadgeTone = "ia" | "activo" | "neutral";

const tones: Record<BadgeTone, string> = {
  ia: "bg-proyector-suave text-proyector",
  activo: "bg-marquesina-suave text-marquesina",
  neutral: "bg-butaca-2 text-humo",
};

/** Marca de la IA: un destello de cuatro puntas, decorativo. */
function IaMark() {
  return (
    <svg viewBox="0 0 12 12" aria-hidden="true" className="h-3 w-3 shrink-0 fill-current">
      <path d="M6 0c.4 3.2 2.8 5.6 6 6-3.2.4-5.6 2.8-6 6-.4-3.2-2.8-5.6-6-6 3.2-.4 5.6-2.8 6-6z" />
    </svg>
  );
}

/** Etiqueta chica (12 px, la única medida que la spec permite en ese tamaño). */
export function Badge({ tone, children, className = "" }: { tone: BadgeTone; children: ReactNode; className?: string }) {
  return (
    <span className={`inline-flex w-fit items-center gap-1.5 rounded px-2 py-0.5 text-xs font-medium whitespace-nowrap ${tones[tone]} ${className}`}>
      {tone === "ia" && <IaMark />}
      {children}
    </span>
  );
}
