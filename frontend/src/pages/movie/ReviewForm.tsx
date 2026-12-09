import { useCallback, useEffect, useId, useImperativeHandle, useRef, useState, type FormEvent, type ReactNode, type Ref } from "react";
import type { ApiError } from "../../api/client";
import { useSubmitReview } from "../../api/queries";
import { Button } from "../../components/Button";
import { InlineError } from "../../components/ErrorState";
import { prefersReducedMotion } from "../../components/focusSection";
import { CheckIcon, SpinnerIcon } from "../../components/icons";
import { Section } from "../../components/Section";
import { StarsInput } from "../../components/Stars";
import { useMessages } from "../../i18n/messages";
import { useVocabulary } from "../../i18n/vocabulary";
import { codePointLength, COMMENT_MAX_CODE_POINTS } from "../../lib/text";
import { useActiveUser } from "../../state/activeUser";
import { useSystemStatus } from "../../state/status";
import { reviewFormMessages } from "./ReviewForm.messages";

const REVIEW_FIELDS = new Set(["rating", "comment", "user_id"]);

/** Lo que la ficha le pide al formulario: llevar el foco al grupo de estrellas ("Calificar", V5). */
export interface ReviewFormHandle {
  focus: () => void;
}

export interface ReviewFormProps {
  movieId: string;
  ref?: Ref<ReviewFormHandle>;
  /**
   * La ficha se abrió con `location.state.focusReview` (V5): al montar, el foco va al grupo de
   * estrellas y el formulario se desplaza a la vista. Si todavía no se sabe el estado del
   * sistema, espera a saberlo.
   */
  focusOnMount?: boolean;
}

/**
 * Voto y reseña (spec §9). Qué muestra, en orden de prioridad:
 * 0. estado del sistema desconocido → "Consultando el estado del sistema…", deshabilitado;
 * 1. `features.vote` en `false` → deshabilitado, con el motivo según el estado;
 * 2. sin usuario elegido → "Elegí un usuario…", con un botón que abre el selector;
 * 3. habilitado, diciendo con qué usuario se publica.
 *
 * El comentario se valida sin los espacios de los extremos y contando *code points* (1 a 2.000).
 * Tras el `202` solo se muestra la confirmación y el formulario se vacía (F7). Ante un `503
 * not_ready`, `useSubmitReview` vuelve a consultar el estado (E7): si el voto sigue habilitado
 * en la sesión, es el backend reiniciándose y se ve el mensaje de reintento; si no, el paso 1.
 * El panel va en `butaca`, sin sombra ni borde (spec del cambio §5.3).
 */
export function ReviewForm({ movieId, ref, focusOnMount = false }: ReviewFormProps) {
  const t = useMessages(reviewFormMessages);
  const { known, state, features } = useSystemStatus();
  const { status, fieldErrorMessage, voteDisabledReason } = useVocabulary();
  const { userId, user, openUserSelector } = useActiveUser();
  const mutation = useSubmitReview(movieId);
  const [rating, setRating] = useState<number | null>(null);
  const [comment, setComment] = useState("");
  const inFlight = useRef(false);
  const confirmationRef = useRef<HTMLDivElement>(null);
  const rootRef = useRef<HTMLDivElement>(null);
  const ratingRef = useRef<HTMLDivElement>(null);
  const headingRef = useRef<HTMLHeadingElement>(null);
  const blockedActionRef = useRef<HTMLDivElement>(null);

  const baseId = useId();
  const commentId = `${baseId}-comment`;
  const counterId = `${baseId}-counter`;
  const commentErrorId = `${baseId}-comment-error`;
  const ratingErrorId = `${baseId}-rating-error`;
  const hintId = `${baseId}-hint`;

  const trimmed = comment.trim();
  const length = codePointLength(trimmed);
  const tooLong = length > COMMENT_MAX_CODE_POINTS;
  const error = mutation.error;
  const localCommentError =
    comment !== "" && length === 0 ? t.commentEmpty : tooLong ? t.commentTooLong(COMMENT_MAX_CODE_POINTS) : null;
  const commentError = localCommentError ?? fieldErrorMessage(error, "comment");
  const ratingError = fieldErrorMessage(error, "rating");
  const userError = fieldErrorMessage(error, "user_id");

  /** Mensaje general de un envío fallido (los `400` de un campo se muestran en ese campo). */
  const submitError = (failure: ApiError): string | null => {
    if (failure.code === "invalid_request") return failure.field && REVIEW_FIELDS.has(failure.field) ? null : t.invalid;
    if (failure.code === "not_found") return t.movieGone;
    // `503 dependency_unavailable`, red caída, `500` y también `503 not_ready` con el voto ya
    // habilitado en la sesión (el backend reiniciándose, E7). No se reintenta solo.
    return t.retry;
  };
  const formError = error ? submitError(error) : null;

  let blocked: { message: string; action?: ReactNode } | null = null;
  if (!known) {
    blocked = { message: status.statusUnknown };
  } else if (!features.vote) {
    blocked = { message: voteDisabledReason(state ?? error?.state ?? null) };
  } else if (!userId) {
    blocked = {
      message: t.noUser,
      action: (
        <Button variant="primary" size="sm" onClick={openUserSelector}>
          {t.chooseUser}
        </Button>
      ),
    };
  }

  const canSubmit = blocked == null && rating != null && length >= 1 && !tooLong && !mutation.isPending;

  /**
   * "Calificar": el foco va al grupo de estrellas (la opción elegida, o la primera) y el
   * formulario se desplaza a la vista. Si está deshabilitado, el foco va a lo que lo explica: el
   * botón para elegir usuario o el título de la sección.
   */
  const focusForm = useCallback(() => {
    const radios = Array.from(ratingRef.current?.querySelectorAll<HTMLInputElement>('input[type="radio"]') ?? []);
    const radio = radios.find((candidate) => candidate.checked) ?? radios[0];
    // `:disabled` también cuenta el `fieldset` deshabilitado, que `radio.disabled` no mira.
    const target = radio && !radio.matches(":disabled") ? radio : (blockedActionRef.current?.querySelector("button") ?? headingRef.current);
    target?.focus({ preventScroll: true });
    rootRef.current?.scrollIntoView({ block: "start", behavior: prefersReducedMotion() ? "auto" : "smooth" });
  }, []);
  useImperativeHandle(ref, () => ({ focus: focusForm }), [focusForm]);

  // V5: al abrir la ficha con `focusReview`, el foco va al formulario apenas se sabe si está habilitado.
  const focusPending = useRef(focusOnMount);
  useEffect(() => {
    if (!focusPending.current || !known) return;
    focusPending.current = false;
    focusForm();
  }, [known, focusForm]);

  /** Al empezar a editar de nuevo, se van la confirmación o el error del envío anterior. */
  const clearFeedback = () => {
    if (mutation.isSuccess || mutation.isError) mutation.reset();
  };

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    // `inFlight`: un doble clic llega antes de que `isPending` deshabilite el botón (R6).
    if (!canSubmit || inFlight.current || !userId || rating == null) return;
    inFlight.current = true;
    mutation.mutate(
      { user_id: userId, rating, comment: trimmed },
      {
        onSuccess: () => {
          setRating(null);
          setComment("");
          // El botón queda deshabilitado (formulario vacío): el foco pasa a la confirmación.
          confirmationRef.current?.focus();
        },
        onSettled: () => {
          inFlight.current = false;
        },
      },
    );
  };

  const displayName = user?.user_name ?? userId;

  return (
    <div ref={rootRef}>
      <Section title={t.title} headingRef={headingRef}>
        <div className="flex flex-col gap-5 rounded-xl bg-butaca p-5 sm:p-6">
          {blocked ? (
            <div className="flex min-w-0 flex-col items-start gap-3 rounded-lg bg-butaca-2 p-4">
              <p className="text-sm text-pantalla/90">{blocked.message}</p>
              {blocked.action && <div ref={blockedActionRef}>{blocked.action}</div>}
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="flex min-w-0 flex-wrap items-baseline gap-x-2 text-sm text-humo">
                  <span>{t.publishingAs}</span>{" "}
                  <span className="font-semibold break-words text-pantalla">{displayName}</span>{" "}
                  <span className="text-xs tabular-nums">{userId}</span>
                </p>
                <Button variant="ghost" size="sm" onClick={openUserSelector} aria-label={t.changeUser}>
                  {t.change}
                </Button>
              </div>
              {userError && (
                <p role="alert" className="text-sm text-alerta">
                  {userError}
                </p>
              )}
            </div>
          )}

          <form onSubmit={onSubmit} noValidate aria-label={t.title} aria-busy={mutation.isPending || undefined}>
            <fieldset disabled={blocked != null} className="flex min-w-0 flex-col gap-5 disabled:opacity-60">
              <div ref={ratingRef}>
                <StarsInput
                  value={rating}
                  onChange={(value) => {
                    setRating(value);
                    clearFeedback();
                  }}
                  name={`${baseId}-rating`}
                  legend={t.rating}
                  disabled={blocked != null}
                  error={ratingError}
                  errorId={ratingErrorId}
                />
                {ratingError && (
                  <p id={ratingErrorId} className="mt-1.5 text-sm text-alerta">
                    {ratingError}
                  </p>
                )}
              </div>

              <div className="flex flex-col gap-1.5">
                <div className="flex items-baseline justify-between gap-3">
                  <label htmlFor={commentId} className="text-sm font-medium text-pantalla">
                    {t.comment}
                  </label>
                  <span id={counterId} className={`text-sm tabular-nums ${tooLong ? "font-semibold text-alerta" : "text-humo"}`}>
                    {`${length}/${COMMENT_MAX_CODE_POINTS}`}
                  </span>
                </div>
                <textarea
                  id={commentId}
                  value={comment}
                  onChange={(event) => {
                    setComment(event.target.value);
                    clearFeedback();
                  }}
                  rows={5}
                  placeholder={t.commentPlaceholder}
                  aria-invalid={commentError != null}
                  aria-describedby={[commentError ? commentErrorId : null, counterId].filter(Boolean).join(" ")}
                  className={`min-h-32 w-full resize-y rounded-lg border bg-sala px-3.5 py-3 text-base leading-[1.55] text-pantalla transition-colors placeholder:text-humo focus:outline-none disabled:cursor-not-allowed ${
                    commentError ? "border-alerta/70 focus:border-alerta" : "border-linea hover:border-humo focus:border-marquesina"
                  }`}
                />
                {commentError && (
                  <p id={commentErrorId} className="text-sm text-alerta">
                    {commentError}
                  </p>
                )}
              </div>

              {formError && !blocked && <InlineError>{formError}</InlineError>}

              <div className="flex flex-col gap-2">
                <Button type="submit" variant="primary" size="lg" disabled={!canSubmit} aria-describedby={hintId} className="w-full sm:w-auto sm:self-start">
                  {mutation.isPending && <SpinnerIcon />}
                  {t.publish}
                </Button>
                <p id={hintId} className="text-sm text-humo">
                  {t.replaces}
                </p>
              </div>
            </fieldset>
          </form>

          {/* Región *live* siempre presente (sin `display: none`), para que la confirmación se anuncie. */}
          <div ref={confirmationRef} tabIndex={-1} role="status" className={`focus:outline-none ${mutation.isSuccess ? "" : "-mt-5"}`}>
            {mutation.isSuccess && (
              <p className="flex items-start gap-2.5 rounded-lg bg-bien-suave px-3.5 py-2.5 text-sm text-pantalla">
                <CheckIcon className="mt-0.5 h-4 w-4 shrink-0 text-bien" />
                {t.sent}
              </p>
            )}
          </div>
        </div>
      </Section>
    </div>
  );
}
