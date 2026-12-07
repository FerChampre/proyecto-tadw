import type { ReactNode } from "react";
import { Link } from "react-router";
import type { PublicReview } from "../api/types";
import { useFormat } from "../i18n/format";
import { useMessages } from "../i18n/messages";
import { useVocabulary } from "../i18n/vocabulary";
import { cleanText } from "../lib/text";
import { useActiveUser } from "../state/activeUser";
import { Badge } from "./Badge";
import { reviewItemMessages } from "./ReviewItem.messages";
import { Stars } from "./Stars";
import { UserInitials } from "./UserSelector";

export interface ReviewItemProps {
  review: PublicReview;
  /**
   * Encabezado en lugar del autor. En `/users/:userId` va el título de la película con su
   * enlace a la ficha (spec §6.1); en ese caso no se muestran las iniciales del autor.
   */
  title?: ReactNode;
}

/** Nombre del autor: enlaza a `/users/:id` solo si el `user_id` está en la lista (spec §8). */
function ReviewAuthor({ review, name }: { review: PublicReview; name: string }) {
  const { isKnownUser } = useActiveUser();
  if (review.user_id && isKnownUser(review.user_id)) {
    return (
      <Link to={`/users/${encodeURIComponent(review.user_id)}`} className="font-semibold text-pantalla hover:text-marquesina hover:underline">
        {name}
      </Link>
    );
  }
  return <span className="font-semibold text-pantalla">{name}</span>;
}

/**
 * Una reseña (spec §8, cambio 01 §5.5): las iniciales del autor, su nombre (o `title`), la nota
 * en estrellas o "Sin nota", "Nota inferida por IA" (`Badge` de IA) si `rating_source` es `llm`,
 * la fecha (local, sin hora) o "Sin fecha", y el comentario o "Sin comentario". Los datos van
 * separados por espacio, sin puntos medios (spec §5.4). Sin caja de borde: un escalón de tono.
 */
export function ReviewItem({ review, title }: ReviewItemProps) {
  const t = useMessages(reviewItemMessages);
  const { ratingSourceLabel } = useVocabulary();
  const { formatReviewDate } = useFormat();
  const authorName = cleanText(review.user_name) ?? cleanText(review.user_id);
  const comment = cleanText(review.comment);
  const date = formatReviewDate(review.date);
  return (
    <article className="flex gap-3 rounded-xl bg-butaca p-4 sm:gap-4 sm:p-5">
      {title == null && <UserInitials name={authorName ?? ""} className="h-9 w-9 text-sm" />}
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <header className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <div className="min-w-0 break-words [overflow-wrap:anywhere]">{title ?? <ReviewAuthor review={review} name={authorName ?? t.anonymous} />}</div>
          <Stars value={review.rating} />
          {review.rating_source === "llm" && <Badge tone="ia">{ratingSourceLabel("llm")}</Badge>}
          <span className="ml-auto text-sm text-humo tabular-nums">
            {date && review.date ? <time dateTime={review.date}>{date}</time> : t.noDate}
          </span>
        </header>
        {comment ? (
          <p className="max-w-[70ch] text-base leading-[1.55] whitespace-pre-line break-words text-pantalla/90 [overflow-wrap:anywhere]">{comment}</p>
        ) : (
          <p className="text-base text-humo italic">{t.noComment}</p>
        )}
      </div>
    </article>
  );
}
