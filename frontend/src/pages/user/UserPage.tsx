import { useRef } from "react";
import { useParams, useSearchParams } from "react-router";
import { isApiError } from "../../api/client";
import { useUserReviews } from "../../api/queries";
import { Badge } from "../../components/Badge";
import { ContentLanguageNotice } from "../../components/ContentLanguageNotice";
import { Button } from "../../components/Button";
import { buttonClasses } from "../../components/buttonClasses";
import { EmptyState } from "../../components/EmptyState";
import { ErrorState, InlineError } from "../../components/ErrorState";
import { Pagination } from "../../components/Pagination";
import { RefreshButton } from "../../components/RefreshButton";
import { ReviewListSkeleton } from "../../components/ReviewList";
import { Section } from "../../components/Section";
import { Skeleton } from "../../components/Skeleton";
import { useDocumentTitle } from "../../components/useDocumentTitle";
import { UserInitials } from "../../components/UserSelector";
import { useConfig } from "../../config";
import { useFormat } from "../../i18n/format";
import { Link, useNavigate } from "react-router";
import { useMessages } from "../../i18n/messages";
import { useVocabulary } from "../../i18n/vocabulary";
import { totalPages } from "../../lib/format";
import { parsePage } from "../../lib/pageParam";
import { useActiveUser } from "../../state/activeUser";
import { userPageMessages } from "./UserPage.messages";
import { UserReviewEntry } from "./UserReviewEntry";

/**
 * Reseñas de un usuario (spec §6.1, F6): su nombre (de la lista de usuarios) y sus reseñas, 10 por
 * página y más recientes primero, cada una con la miniatura y el título de su película (enlazado a la
 * ficha), y el aviso del idioma del contenido arriba de la lista (cambio 01 §4.3). La
 * página va en la URL (`?page=2`), como en el catálogo. Un `user_id` con formato inválido
 * (`400`) o que no está en la lista (`404`) muestra "Usuario no encontrado".
 */
export function UserPage() {
  const { userId = "" } = useParams();
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const page = parsePage(searchParams.get("page"));
  const { pageSizes } = useConfig();
  const t = useMessages(userPageMessages);
  const { formatCount } = useFormat();
  const { errorMessage } = useVocabulary();
  const { getUser, userId: activeUserId, usersStatus } = useActiveUser();
  const reviews = useUserReviews(userId, page);
  const sectionRef = useRef<HTMLDivElement>(null);

  const user = getUser(userId);
  const name = user?.user_name ?? null;
  const notFound = isApiError(reviews.error) && (reviews.error.code === "not_found" || reviews.error.code === "invalid_request");

  useDocumentTitle(notFound ? t.notFoundTitle : t.documentTitle(name ?? userId));

  if (notFound) return <UserNotFound userId={userId} />;

  const data = reviews.data;
  const pages = data ? totalPages(data.total, pageSizes.reviews) : 1;
  const goToPage = (next: number) => {
    navigate({ search: next > 1 ? `?page=${next}` : "" }, { preventScrollReset: true });
    sectionRef.current?.scrollIntoView({ block: "start" });
  };
  const listLabel = t.listLabel(name ?? userId);
  const isActive = activeUserId != null && activeUserId === userId;

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-8">
      <div className="flex items-center gap-4 sm:gap-5">
        <UserInitials name={name ?? ""} className="h-14 w-14 text-lg sm:h-16 sm:w-16 sm:text-xl" />
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h1 className="cartelera min-w-0 text-3xl break-words [overflow-wrap:anywhere] sm:text-4xl">
              {name ?? (usersStatus === "pending" ? <Skeleton className="h-8 w-56" /> : userId)}
            </h1>
            {isActive && <Badge tone="activo">{t.activeUser}</Badge>}
          </div>
          <p className="flex flex-wrap items-center gap-x-4 gap-y-0.5 text-sm text-humo">
            <span className="tabular-nums">{userId}</span>
            {data && <span>{t.reviewCount(data.total, formatCount(data.total) ?? String(data.total))}</span>}
          </p>
        </div>
      </div>

      <div ref={sectionRef} className="scroll-mt-24">
        <Section
          title={t.sectionTitle}
          description={t.sectionDescription}
          action={
            data && <RefreshButton onRefresh={() => void reviews.refetch()} refreshing={reviews.isFetching} />
          }
        >
          {reviews.isPending ? (
            <ReviewListSkeleton count={4} />
          ) : !data ? (
            <ErrorState message={errorMessage(reviews.error)} onRetry={() => void reviews.refetch()} />
          ) : data.total === 0 ? (
            <EmptyState title={t.empty} />
          ) : data.items.length === 0 ? (
            <EmptyState
              title={t.pageMissing}
              message={t.pageMissingMessage(pages, formatCount(pages) ?? String(pages))}
              action={
                <Button variant="primary" onClick={() => goToPage(1)}>
                  {t.goToFirstPage}
                </Button>
              }
            />
          ) : (
            <>
              {reviews.isError && (
                <InlineError>
                  {t.refreshFailed} {errorMessage(reviews.error)}
                </InlineError>
              )}
              <ContentLanguageNotice contentLanguage={data.contentLanguage} pending={reviews.isPlaceholderData} />
              <ul
                aria-label={listLabel}
                aria-busy={reviews.isPlaceholderData || undefined}
                className={`flex flex-col gap-3 transition-opacity duration-200 ${reviews.isPlaceholderData ? "opacity-50" : ""}`}
              >
                {data.items.map((review) => (
                  <UserReviewEntry key={review.id} review={review} />
                ))}
              </ul>
              {pages > 1 && (
                <Pagination
                  page={page}
                  totalPages={pages}
                  onPageChange={goToPage}
                  disabled={reviews.isPlaceholderData}
                  label={t.paginationLabel}
                  className="mt-2"
                />
              )}
            </>
          )}
        </Section>
      </div>
    </div>
  );
}

function UserNotFound({ userId }: { userId: string }) {
  const t = useMessages(userPageMessages);
  return (
    <div className="mx-auto flex max-w-lg flex-col items-center gap-4 py-16 text-center sm:py-24">
      <h1 className="cartelera text-3xl sm:text-4xl">{t.notFoundTitle}</h1>
      <p className="text-humo break-words [overflow-wrap:anywhere]">
        {t.notFoundBefore}
        <span className="text-pantalla tabular-nums">{userId}</span>
        {t.notFoundAfter}
      </p>
      <Link to="/" className={buttonClasses({ variant: "primary", className: "mt-2" })}>
        {t.backToCatalog}
      </Link>
    </div>
  );
}
