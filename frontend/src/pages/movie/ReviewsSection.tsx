import { useEffect, useRef, useState } from "react";
import { useMovieReviews } from "../../api/queries";
import { Button } from "../../components/Button";
import { ContentLanguageNotice } from "../../components/ContentLanguageNotice";
import { EmptyState } from "../../components/EmptyState";
import { ErrorState, InlineError } from "../../components/ErrorState";
import { focusAndScrollTo } from "../../components/focusSection";
import { Pagination } from "../../components/Pagination";
import { RefreshButton } from "../../components/RefreshButton";
import { ReviewList, ReviewListSkeleton } from "../../components/ReviewList";
import { Section } from "../../components/Section";
import { useConfig } from "../../config";
import { useFormat } from "../../i18n/format";
import { useMessages } from "../../i18n/messages";
import { useVocabulary } from "../../i18n/vocabulary";
import { totalPages } from "../../lib/format";
import { reviewsSectionMessages } from "./ReviewsSection.messages";

/**
 * Reseñas de la comunidad (spec §8): 10 por página, más recientes primero, con el total y la
 * paginación. "Actualizar" vuelve a pedir la página actual: después de un `202` el listado queda
 * desactualizado pero no se vuelve a pedir solo (F7). Arriba de la lista, el aviso del idioma del
 * contenido (cambio 01 §4.3). La página es estado local: cambiar de idioma no remonta la
 * pantalla, así se conserva (L4).
 */
export function ReviewsSection({ movieId }: { movieId: string }) {
  const t = useMessages(reviewsSectionMessages);
  const { pageSizes } = useConfig();
  const { formatCount } = useFormat();
  const { errorMessage } = useVocabulary();
  const [page, setPage] = useState(1);
  const reviews = useMovieReviews(movieId, page);
  const headingRef = useRef<HTMLHeadingElement>(null);

  const pageChangeRequested = useRef(false);
  useEffect(() => {
    if (!pageChangeRequested.current) return;
    pageChangeRequested.current = false;
    focusAndScrollTo(headingRef.current);
  }, [page]);
  const goToPage = (next: number) => {
    pageChangeRequested.current = true;
    setPage(next);
  };

  const data = reviews.data;
  const lastPage = data ? totalPages(data.total, pageSizes.reviews) : 1;
  const count = data && !reviews.isPlaceholderData ? t.total(formatCount(data.total) ?? String(data.total), data.total) : null;

  let body;
  if (!data && reviews.isError) {
    body = <ErrorState title={t.loadError} message={errorMessage(reviews.error)} onRetry={() => void reviews.refetch()} />;
  } else if (!data) {
    body = <ReviewListSkeleton />;
  } else if (data.items.length === 0 && data.total > 0 && !reviews.isPlaceholderData) {
    // La cantidad bajó (por ejemplo, durante la curación) y esta página ya no existe.
    body = (
      <EmptyState
        title={t.pageMissing}
        action={
          <Button variant="primary" onClick={() => goToPage(1)}>
            {t.goToFirst}
          </Button>
        }
      />
    );
  } else {
    body = (
      <div className="flex flex-col gap-4">
        {reviews.isError && <InlineError>{t.refreshError(errorMessage(reviews.error))}</InlineError>}
        {data.items.length > 0 && <ContentLanguageNotice contentLanguage={data.contentLanguage} pending={reviews.isPlaceholderData} />}
        <ReviewList reviews={data.items} emptyText={t.empty} dimmed={reviews.isPlaceholderData} label={t.list} />
        {lastPage > 1 && (
          <Pagination page={page} totalPages={lastPage} onPageChange={goToPage} disabled={reviews.isPlaceholderData} label={t.pagination} />
        )}
      </div>
    );
  }

  return (
    <Section
      title={t.title}
      // La cantidad reserva su línea mientras carga, para que el título no salte (Q9).
      description={<span className="inline-block min-h-5 tabular-nums">{count}</span>}
      action={<RefreshButton onRefresh={() => void reviews.refetch()} refreshing={reviews.isFetching} />}
      headingRef={headingRef}
      className="min-w-0"
    >
      {body}
    </Section>
  );
}
