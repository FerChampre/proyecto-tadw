import { useState } from "react";

export interface PosterProps {
  /** URL del poster; `null` o vacía → poster genérico (C8). */
  src: string | null | undefined;
  /** Título de la película: texto alternativo y texto del poster genérico. */
  title: string;
  className?: string;
  /** Carga inmediata (la destacada, la ficha, la primera fila de la grilla); por defecto, diferida (Q3). */
  priority?: boolean;
  /** La imagen terminó de cargar (el `Billboard` enciende su resplandor). */
  onLoad?: () => void;
  /** No hay imagen: sin URL, o la URL no cargó. */
  onFail?: () => void;
}

/**
 * Poster en proporción 2:3 que reserva su espacio antes de cargar (Q3), con el radio de 4 px de
 * un afiche impreso (spec §5.3). Si no hay URL o la imagen no carga, muestra un poster genérico
 * con el título en voz de cartelera, sin imagen rota (C8, V8).
 */
export function Poster({ src, title, className = "", priority = false, onLoad, onFail }: PosterProps) {
  const [failedSrc, setFailedSrc] = useState<string | null>(null);
  const url = typeof src === "string" && src.trim() !== "" ? src : null;
  const showImage = url != null && failedSrc !== url;

  return (
    <div className={`@container relative aspect-[2/3] w-full overflow-hidden rounded-poster bg-butaca-2 ${className}`}>
      {showImage ? (
        <img
          src={url}
          alt={title}
          loading={priority ? "eager" : "lazy"}
          decoding="async"
          referrerPolicy="no-referrer"
          onLoad={onLoad}
          onError={() => {
            setFailedSrc(url);
            onFail?.();
          }}
          className="absolute inset-0 h-full w-full object-cover"
        />
      ) : (
        <div
          role="img"
          aria-label={title}
          data-testid="poster-fallback"
          className="absolute inset-0 flex items-end bg-butaca-2 p-[8%] ring-1 ring-linea ring-inset"
        >
          <span aria-hidden="true" className="line-clamp-4 cartelera text-[clamp(0.875rem,12cqw,1.5rem)] break-words text-humo [overflow-wrap:anywhere]">
            {title}
          </span>
        </div>
      )}
    </div>
  );
}
