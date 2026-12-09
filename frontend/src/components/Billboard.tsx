import { useState, type ReactNode } from "react";
import { useHeaderOverlay } from "./headerContext";
import { Poster } from "./Poster";

export interface BillboardProps {
  /** URL del poster; sin poster (o si no carga), el fondo es `butaca` liso con el poster genérico (V8). */
  poster: string | null | undefined;
  /** Título de la película: texto alternativo del poster. */
  title: string;
  /** Lo que va al lado del poster: título (voz de cartelera), datos, motivo, sinopsis y acciones. */
  children: ReactNode;
  /** Pide el encabezado transparente mientras está montado (por defecto, sí). */
  overlayHeader?: boolean;
  /**
   * Alineación vertical del poster y el texto en pantallas anchas: `end` (por defecto) apoya el
   * texto corto de la destacada en la base del poster; `start` alinea el poster con el título,
   * para el texto largo de la ficha.
   */
  align?: "end" | "start";
  className?: string;
}

/** Estado del resplandor: apagado hasta que el poster nítido termina de cargar. */
type Glow = "off" | "on" | "none";

/**
 * Cabecera con poster y resplandor que comparten la destacada del inicio y la ficha (spec §5.2,
 * principio 1; plan §5). Es el único gesto memorable de la interfaz: el poster nítido y, detrás,
 * el mismo poster ampliado y muy desenfocado, que se funde con la sala.
 *
 * - **El resplandor aparece cuando el poster termina de cargar**, con una transición de opacidad,
 *   como una pantalla que se enciende. Es el único movimiento orquestado; con
 *   `prefers-reduced-motion` aparece sin transición (V9).
 * - **La luz sale del poster:** el resplandor se centra en el poster nítido (tres veces su ancho)
 *   y se apaga con la distancia, así el texto queda sobre la sala.
 * - **Contraste (Q8):** un velo de `sala` al 50 % sobre todo el resplandor, más degradados abajo y
 *   arriba (donde está el encabezado), garantizan que el texto se lea con cualquier poster.
 * - **Sin poster o si no carga:** `butaca` liso, sin imagen rota (V8).
 * - **Sin saltos (Q9):** reserva su alto mínimo antes de que llegue el contenido.
 * - Sale hasta los bordes de la pantalla (`-mx-gutter`) y empieza debajo del encabezado fijo
 *   (`--chrome-h`), que se vuelve transparente mientras está montado (`useHeaderOverlay`).
 *
 * El fondo es CSS sobre la misma URL de la imagen, que la CSP ya permite (`img-src https:`).
 */
export function Billboard({ poster, title, children, overlayHeader = true, align = "end", className = "" }: BillboardProps) {
  useHeaderOverlay(overlayHeader);
  const url = typeof poster === "string" && poster.trim() !== "" ? poster : null;
  const [glow, setGlow] = useState<{ url: string | null; state: Glow }>({ url, state: url ? "off" : "none" });
  // Si cambia el poster (otra película en la misma cabecera), el resplandor vuelve a apagarse.
  const state: Glow = glow.url === url ? glow.state : url ? "off" : "none";

  return (
    <div data-testid="billboard" data-glow={state} className={`relative isolate -mx-gutter overflow-hidden ${state === "none" ? "bg-butaca" : "bg-sala"} ${className}`}>
      {/*
        Velo y degradados (por encima del resplandor, por debajo del contenido): funden el
        resplandor con la sala y garantizan el contraste del texto (Q8). Arriba, el encabezado.
      */}
      <div aria-hidden="true" className="pointer-events-none absolute inset-0 -z-10 bg-sala/50" />
      <div aria-hidden="true" className="pointer-events-none absolute inset-x-0 bottom-0 -z-10 h-1/3 bg-gradient-to-t from-sala to-transparent" />
      <div aria-hidden="true" className="pointer-events-none absolute inset-x-0 top-0 -z-10 h-40 bg-gradient-to-b from-sala/80 to-transparent" />

      <div className={`flex min-h-[34rem] flex-col items-center gap-6 px-gutter pt-[calc(var(--chrome-h,4rem)+1.5rem)] pb-10 sm:min-h-[30rem] sm:flex-row ${align === "start" ? "sm:items-start" : "sm:items-end"} sm:gap-10 sm:pt-[calc(var(--chrome-h,4rem)+3rem)] sm:pb-14 lg:min-h-[36rem]`}>
        <div className="relative w-40 shrink-0 sm:w-48 lg:w-60 xl:w-64">
          {url && state !== "none" && (
            // La luz sale del poster: el mismo poster, ampliado alrededor del nítido y muy desenfocado.
            <div
              aria-hidden="true"
              data-testid="billboard-glow"
              className="pointer-events-none absolute top-1/2 left-1/2 -z-20 h-[150%] w-[300%] -translate-x-1/2 -translate-y-1/2"
            >
              <div
                className={`absolute inset-0 bg-cover bg-center blur-3xl saturate-150 transition-opacity duration-[1200ms] ease-out motion-reduce:transition-none ${
                  state === "on" ? "opacity-80" : "opacity-0"
                }`}
                style={{ backgroundImage: `url(${JSON.stringify(url)})` }}
              />
            </div>
          )}
          <Poster
            src={url}
            title={title}
            priority
            onLoad={() => setGlow({ url, state: "on" })}
            onFail={() => setGlow({ url, state: "none" })}
            className="shadow-2xl shadow-black/70"
          />
        </div>
        <div className={`flex w-full min-w-0 flex-1 flex-col gap-4 ${align === "start" ? "" : "sm:pb-1"}`}>{children}</div>
      </div>
    </div>
  );
}
