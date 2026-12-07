import type { ReactNode } from "react";
import type { PublicReview } from "../api/types";
import { useMessages } from "../i18n/messages";
import { EmptyState } from "./EmptyState";
import { ReviewItem } from "./ReviewItem";
import { reviewListMessages } from "./ReviewList.messages";
import { Skeleton } from "./Skeleton";

export interface ReviewListProps {
  reviews: PublicReview[];
  /** Texto si no hay reseñas (por ejemplo, "Todavía no hay reseñas de esta película."). */
  emptyText?: ReactNode;
  /** Encabezado de cada reseña en lugar del autor (en `/users/:userId`, el título de la película). */
  renderTitle?: (review: PublicReview) => ReactNode;
  /** Mientras carga la página siguiente: la lista actual se ve atenuada. */
  dimmed?: boolean;
  /** Nombre accesible de la lista. */
  label?: string;
}

/** Lista de reseñas, o un estado vacío. */
export function ReviewList({ reviews, emptyText, renderTitle, dimmed = false, label }: ReviewListProps) {
  const t = useMessages(reviewListMessages);
  if (reviews.length === 0) {
    return <EmptyState title={emptyText ?? t.empty} />;
  }
  return (
    <ul aria-label={label} aria-busy={dimmed || undefined} className={`flex flex-col gap-3 transition-opacity duration-200 ${dimmed ? "opacity-50" : ""}`}>
      {reviews.map((review) => (
        <li key={review.id}>
          <ReviewItem review={review} title={renderTitle?.(review)} />
        </li>
      ))}
    </ul>
  );
}

/** Esqueleto de la primera carga de un listado de reseñas. */
export function ReviewListSkeleton({ count = 3 }: { count?: number }) {
  return (
    <div aria-hidden="true" className="flex flex-col gap-3">
      {Array.from({ length: count }, (_, index) => (
        <div key={index} className="flex gap-4 rounded-xl bg-butaca p-5">
          <Skeleton className="h-9 w-9 shrink-0 rounded-full bg-butaca-2" />
          <div className="flex min-w-0 flex-1 flex-col gap-3">
            <div className="flex items-center gap-3">
              <Skeleton className="h-4 w-32 bg-butaca-2" />
              <Skeleton className="h-4 w-20 bg-butaca-2" />
            </div>
            <Skeleton className="h-3 w-full bg-butaca-2" />
            <Skeleton className="h-3 w-2/3 bg-butaca-2" />
          </div>
        </div>
      ))}
    </div>
  );
}
