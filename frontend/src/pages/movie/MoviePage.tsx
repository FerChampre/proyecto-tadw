import { useRef, useState } from "react";
import { useLocation, useParams } from "react-router";
import { useMovie } from "../../api/queries";
import { buttonClasses } from "../../components/buttonClasses";
import { ErrorState } from "../../components/ErrorState";
import { useDocumentTitle } from "../../components/useDocumentTitle";
import { Link } from "react-router";
import { useMessages } from "../../i18n/messages";
import { useVocabulary } from "../../i18n/vocabulary";
import { MovieDetails, MovieInfo, MovieInfoSkeleton } from "./MovieInfo";
import { moviePageMessages } from "./MoviePage.messages";
import { ReviewForm, type ReviewFormHandle } from "./ReviewForm";
import { ReviewsSection } from "./ReviewsSection";
import { SimilarSection } from "./SimilarSection";

/**
 * Ficha de película (spec §8): cabecera con el poster, reseñas de la comunidad, formulario de
 * voto (§9), "Más como esta" (§10) y "Detalles" al final. Un ID con formato inválido (`400`) o
 * inexistente (`404`) muestra "Película no encontrada".
 */
export function MoviePage() {
  const { movieId = "" } = useParams();
  // `key`: al ir de una ficha a otra (por ejemplo, desde una similar) se empieza de cero:
  // página 1 de reseñas, formulario vacío y sinopsis corta.
  return <MovieView key={movieId} movieId={movieId} />;
}

/**
 * `location.state` de la navegación a la ficha: "Calificar" en la destacada del inicio manda
 * `{ focusReview: true }` y la ficha abre con el foco en el formulario (V5).
 */
function wantsReviewFocus(state: unknown): boolean {
  return typeof state === "object" && state !== null && "focusReview" in state && state.focusReview === true;
}

function MovieView({ movieId }: { movieId: string }) {
  const t = useMessages(moviePageMessages);
  const { errorMessage } = useVocabulary();
  const movie = useMovie(movieId);
  const formRef = useRef<ReviewFormHandle>(null);
  const location = useLocation();
  // Se lee una sola vez, al montar: cambiar de idioma (que pierde el `state`) no vuelve a mover el foco.
  const [focusReviewOnMount] = useState(() => wantsReviewFocus(location.state));
  const notFound = !movie.data && movie.isError && (movie.error.code === "not_found" || movie.error.code === "invalid_request");
  useDocumentTitle(movie.data?.title ?? (notFound ? t.notFoundTitle : undefined));

  if (movie.data) {
    return (
      <div className="flex flex-col gap-12 sm:gap-16">
        <MovieInfo movie={movie.data} pending={movie.isPlaceholderData} onRate={() => formRef.current?.focus()} />
        <div className="grid items-start gap-12 lg:grid-cols-[minmax(0,1fr)_24rem] xl:grid-cols-[minmax(0,1fr)_27rem]">
          <ReviewsSection movieId={movieId} />
          <div className="lg:sticky lg:top-[calc(var(--chrome-h,4rem)+1rem)]">
            <ReviewForm ref={formRef} movieId={movieId} focusOnMount={focusReviewOnMount} />
          </div>
        </div>
        <SimilarSection movieId={movieId} />
        <MovieDetails movie={movie.data} />
      </div>
    );
  }

  if (notFound) return <MovieNotFound />;

  if (movie.isError) {
    return (
      <div className="mx-auto max-w-xl py-10">
        <h1 className="sr-only">{t.screenTitle}</h1>
        <ErrorState
          title={t.loadError}
          message={errorMessage(movie.error)}
          onRetry={() => void movie.refetch()}
          action={
            <Link to="/" className={buttonClasses({ variant: "ghost" })}>
              {t.backToCatalog}
            </Link>
          }
        />
      </div>
    );
  }

  return (
    <>
      <p role="status" className="sr-only">
        {t.loading}
      </p>
      <MovieInfoSkeleton />
    </>
  );
}

function MovieNotFound() {
  const t = useMessages(moviePageMessages);
  return (
    <div className="flex max-w-xl flex-col items-start gap-4 py-12 sm:py-20">
      <h1 className="cartelera text-4xl sm:text-5xl">{t.notFoundTitle}</h1>
      <p className="max-w-prose text-lg text-humo">{t.notFoundMessage}</p>
      <Link to="/" className={buttonClasses({ variant: "primary", className: "mt-2" })}>
        {t.backToCatalog}
      </Link>
    </div>
  );
}
