import { Link } from "react-router";
import { isApiError } from "../../api/client";
import { useMovie } from "../../api/queries";
import type { PublicReview } from "../../api/types";
import { Poster } from "../../components/Poster";
import { ReviewItem } from "../../components/ReviewItem";
import { Skeleton } from "../../components/Skeleton";
import { useMessages } from "../../i18n/messages";
import { userPageMessages } from "./UserPage.messages";

const linkClasses = "font-semibold text-pantalla underline-offset-2 transition-colors hover:text-marquesina hover:underline";

/**
 * Una reseña en `/users/:userId` (spec §6.1, cambio 01 §5.5): la miniatura del poster, el título de
 * la película enlazado a su ficha y la reseña. `PublicReview` no trae el título ni el poster, así
 * que se pide la ficha (`GET /api/movies/{id}`), que queda en caché: una película repetida o una
 * página ya vista no se vuelven a pedir. Mientras carga, un marcador; si la película no existe
 * (`404`) o el `movie_id` es inválido o vacío (datos sucios de la curación), "Película no disponible".
 */
export function UserReviewEntry({ review }: { review: PublicReview }) {
  const t = useMessages(userPageMessages);
  const movieId = review.movie_id;
  const movie = useMovie(movieId || null);
  const href = `/movies/${encodeURIComponent(movieId)}`;

  let title;
  if (!movieId) {
    title = <Unavailable />;
  } else if (movie.data) {
    title = (
      <Link to={href} className={linkClasses}>
        {movie.data.title}
      </Link>
    );
  } else if (movie.isError) {
    const gone = isApiError(movie.error) && (movie.error.code === "not_found" || movie.error.code === "invalid_request");
    // Error transitorio (ya reintentado): la reseña sigue enlazando a su ficha.
    title = gone ? (
      <Unavailable />
    ) : (
      <Link to={href} className={linkClasses}>
        {t.viewMovie}
      </Link>
    );
  } else {
    title = (
      <span className="inline-flex items-center">
        <Skeleton className="h-4 w-40" />
        <span className="sr-only">{t.movieLoading}</span>
      </span>
    );
  }

  return (
    <li className="flex items-start gap-3 sm:gap-4">
      <div className="w-14 shrink-0 sm:w-16">
        {movie.data ? (
          // El enlace del título ya lleva a la ficha: el del poster es un duplicado para quien no usa lector.
          <Link to={href} aria-hidden="true" tabIndex={-1}>
            <Poster src={movie.data.poster} title={movie.data.title} />
          </Link>
        ) : (
          <div aria-hidden="true" className="aspect-[2/3] w-full rounded-poster bg-butaca-2" />
        )}
      </div>
      <div className="min-w-0 flex-1">
        <ReviewItem review={review} title={title} />
      </div>
    </li>
  );
}

function Unavailable() {
  const t = useMessages(userPageMessages);
  return <span className="font-semibold text-humo italic">{t.movieUnavailable}</span>;
}
