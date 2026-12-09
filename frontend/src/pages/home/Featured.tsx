import { useMovie, useGenreLabel } from "../../api/queries";
import type { ScoredMovie } from "../../api/types";
import { Billboard } from "../../components/Billboard";
import { buttonClasses } from "../../components/buttonClasses";
import { Skeleton } from "../../components/Skeleton";
import { StarIcon } from "../../components/Stars";
import { useFormat } from "../../i18n/format";
import { Link } from "react-router";
import { useMessages } from "../../i18n/messages";
import { homeMessages } from "./messages";

/** Cuántos géneros se muestran en la destacada (spec §5.5). */
const MAX_GENRES = 3;

/**
 * Destacada del inicio (spec §5.5, F31, V1): la primera película de "Recomendadas para vos",
 * personalizadas o populares, en un `Billboard`. Muestra poster, título (voz de cartelera), año,
 * duración, rating, hasta tres géneros con su etiqueta (F26), el motivo, las tres primeras líneas
 * de la sinopsis y las acciones "Ver ficha" y "Calificar". Sin "Reproducir": no hay video.
 *
 * - **Datos:** el título, el año, el rating y los géneros salen de la recomendación (ya están);
 *   la duración y la sinopsis, de la ficha (`GET /api/movies/{id}`), que queda en caché para
 *   cuando se abra. Mientras llega, la sinopsis reserva sus tres líneas (Q9); si falla, se omite:
 *   la destacada sigue siendo útil.
 * - **"Calificar"** abre la ficha con `state.focusReview`, que la ficha usa para llevar el foco al
 *   formulario de reseña (V5, contrato con la pantalla de la ficha).
 */
export function Featured({ movie, reason }: { movie: ScoredMovie; reason: string }) {
  const t = useMessages(homeMessages);
  const { formatRuntime, formatRating } = useFormat();
  const genreLabel = useGenreLabel();
  const detail = useMovie(movie.id);

  const synopsis = detail.data?.plot?.trim() || detail.data?.fullplot?.trim() || null;
  const year = typeof movie.year === "number" ? String(movie.year) : null;
  const runtime = formatRuntime(detail.data?.runtime);
  const rating = formatRating(movie.imdb?.rating);
  const genres = (movie.genres ?? []).slice(0, MAX_GENRES);
  const href = `/movies/${encodeURIComponent(movie.id)}`;

  return (
    <Billboard poster={movie.poster} title={movie.title}>
      <h2 className="cartelera text-4xl text-pantalla [overflow-wrap:anywhere] sm:text-5xl xl:text-7xl">{movie.title}</h2>
      {(year || runtime || rating || genres.length > 0) && (
        <p className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-base font-medium text-pantalla tabular-nums">
          {year && <span>{year}</span>}
          {runtime && <span>{runtime}</span>}
          {rating && (
            <span className="inline-flex items-center gap-1.5">
              <StarIcon filled className="h-4 w-4" />
              <span className="sr-only">{t.imdbRating}</span>
              {rating}
            </span>
          )}
          {genres.map((genre) => (
            <span key={genre} className="text-humo">
              {genreLabel(genre)}
            </span>
          ))}
        </p>
      )}
      <p className="text-base font-semibold text-pantalla">{reason}</p>
      {synopsis ? (
        <p className="line-clamp-3 max-w-[65ch] text-lg leading-[1.6] text-pantalla/90">{synopsis}</p>
      ) : (
        detail.isPending && (
          <div aria-hidden="true" className="flex max-w-[65ch] flex-col gap-2.5 py-1.5">
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-2/3" />
          </div>
        )
      )}
      <div className="mt-2 flex flex-wrap gap-3">
        <Link to={href} className={buttonClasses({ variant: "primary", size: "lg" })}>
          {t.viewDetails}
        </Link>
        <Link to={href} state={{ focusReview: true }} className={buttonClasses({ variant: "secondary", size: "lg" })}>
          <StarIcon filled={false} className="h-5 w-5" />
          {t.rateIt}
        </Link>
      </div>
    </Billboard>
  );
}
