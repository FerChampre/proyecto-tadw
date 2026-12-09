import { Link } from "react-router";
import type { UserReview } from "../../api/types";
import { Poster } from "../../components/Poster";
import { ReviewItem } from "../../components/ReviewItem";
import { useMessages } from "../../i18n/messages";
import { userPageMessages } from "./UserPage.messages";

const linkClasses = "font-semibold text-pantalla underline-offset-2 transition-colors hover:text-marquesina hover:underline";

/**
 * Una reseña en `/users/:userId` (spec §6.1, cambio 01 §5.5): la miniatura del poster, el título de
 * la película enlazado a su ficha y la reseña. Usa `review.movie` hidratado por el backend sin pedir
 * `GET /api/movies/{id}`; si la película es `null` (reseña huérfana o `movie_id` inválido en datos
 * sucios), muestra "Película no disponible".
 */
export function UserReviewEntry({ review }: { review: UserReview }) {
  const movie = review.movie;
  const targetId = movie?.id || review.movie_id;
  const hasMovie = Boolean(movie && targetId);
  const href = hasMovie ? `/movies/${encodeURIComponent(targetId)}` : "";

  const title =
    movie && hasMovie ? (
      <Link to={href} className={linkClasses}>
        {movie.title}
      </Link>
    ) : (
      <Unavailable />
    );

  return (
    <li className="flex items-start gap-3 sm:gap-4">
      <div className="w-14 shrink-0 sm:w-16">
        {movie && hasMovie ? (
          // El enlace del título ya lleva a la ficha: el del poster es un duplicado para quien no usa lector.
          <Link to={href} aria-hidden="true" tabIndex={-1}>
            <Poster src={movie.poster} title={movie.title} />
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
