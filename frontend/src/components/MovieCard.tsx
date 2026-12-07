import { useId } from "react";
import type { MovieSummary } from "../api/types";
import { useFormat } from "../i18n/format";
import { Link } from "react-router";
import { useMessages } from "../i18n/messages";
import { movieCardMessages } from "./MovieCard.messages";
import { Poster } from "./Poster";
import { StarIcon } from "./Stars";

export interface MovieCardProps {
  movie: MovieSummary;
  /** Carga el poster enseguida (las primeras tarjetas visibles). */
  priority?: boolean;
}

/**
 * Tarjeta del catálogo y de las filas (spec §7, §10, F33): poster 2:3, título, año y rating de
 * IMDb; sin géneros. Los campos `null` o vacíos se omiten. No tiene caja: el poster es la
 * tarjeta (principio 4). Al pasar el mouse, el poster toma el mismo anillo del foco, sin
 * desplazamientos ni sombras (spec §5.3). Toda la tarjeta enlaza a la ficha; el nombre del
 * enlace es el título y la descripción, el año y el rating.
 */
export function MovieCard({ movie, priority = false }: MovieCardProps) {
  const t = useMessages(movieCardMessages);
  const { formatRating } = useFormat();
  const titleId = useId();
  const metaId = useId();
  const rating = formatRating(movie.imdb?.rating);
  const year = typeof movie.year === "number" ? String(movie.year) : null;

  return (
    <Link
      to={`/movies/${encodeURIComponent(movie.id)}`}
      aria-labelledby={titleId}
      aria-describedby={metaId}
      className="group flex flex-col gap-2.5 rounded-poster focus-visible:outline-none"
    >
      <Poster
        src={movie.poster}
        title={movie.title}
        priority={priority}
        className="outline-offset-2 outline-marquesina group-hover:outline-2 group-focus-visible:outline-2"
      />
      <div className="min-w-0 px-px">
        <h3 id={titleId} className="line-clamp-2 text-sm leading-snug font-semibold break-words text-pantalla [overflow-wrap:anywhere] sm:text-base sm:leading-snug">
          {movie.title}
        </h3>
        {(year || rating) && (
          <p aria-hidden="true" className="mt-1 flex items-center gap-3 text-sm font-medium text-humo tabular-nums">
            {year && <span>{year}</span>}
            {rating && (
              <span className="inline-flex items-center gap-1">
                <StarIcon filled className="h-3.5 w-3.5" />
                {rating}
              </span>
            )}
          </p>
        )}
        <span id={metaId} className="sr-only">
          {t.description(year, rating)}
        </span>
      </div>
    </Link>
  );
}
