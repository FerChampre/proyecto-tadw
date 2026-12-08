import { useCallback, useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import { Link } from "react-router";
import { isApiError } from "../api/client";
import { postChat } from "../api/endpoints";
import type { ChatHistoryItem, MovieSummary } from "../api/types";
import { useFormat } from "../i18n/format";
import { useGetLang } from "../i18n/LangProvider";
import { useMessages } from "../i18n/messages";
import { useActiveUser } from "../state/activeUser";
import { useSystemStatus } from "../state/status";
import { chatDrawerMessages } from "./ChatDrawer.messages";
import { useChatDrawer } from "./headerContext";
import { ChatSparkIcon, CloseIcon, SendIcon, SpinnerIcon, TrashIcon } from "./icons";
import { Poster } from "./Poster";
import { StarIcon } from "./Stars";

interface ChatTurn {
  id: number;
  role: "user" | "assistant";
  content: string;
  movies: MovieSummary[];
}

interface FailedTurn {
  turnId: number;
  message: string;
  history: ChatHistoryItem[];
  errorCode: string;
}

const MAX_INPUT_CHARS = 1000;
const MAX_HISTORY_TO_SEND = 12;
const FOCUSABLE_SELECTOR =
  'button:not([disabled]), [href], input:not([disabled]), textarea:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])';

/**
 * Panel lateral derecho del asistente cinéfilo.
 *
 * Se monta de forma persistente dentro de `Layout` para conservar el hilo mientras el usuario
 * navega a la ficha de una película recomendada, y usa los tokens `proyector` reservados a IA.
 */
export function ChatDrawer() {
  const t = useMessages(chatDrawerMessages);
  const getLang = useGetLang();
  const { userId, user } = useActiveUser();
  const { features, recheck } = useSystemStatus();
  const { chatOpen, closeChat } = useChatDrawer();
  const canChat = features.recommendations;

  const titleId = useId();
  const drawerRef = useRef<HTMLElement>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const logEndRef = useRef<HTMLDivElement>(null);
  const abortRef = useRef<AbortController | null>(null);
  const nextTurnId = useRef(1);
  const previousFocusRef = useRef<HTMLElement | null>(null);
  const wasOpenRef = useRef(false);

  const [turns, setTurns] = useState<ChatTurn[]>([]);
  const [draft, setDraft] = useState("");
  const [sending, setSending] = useState(false);
  const [failed, setFailed] = useState<FailedTurn | null>(null);

  useEffect(() => {
    if (!chatOpen) return;
    const onKeyDown = (event: globalThis.KeyboardEvent) => {
      if (event.key === "Escape") {
        closeChat();
        return;
      }
      if (event.key !== "Tab") return;

      const drawer = drawerRef.current;
      if (!drawer) return;
      const focusables = Array.from(drawer.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(
        (el) => el.getAttribute("aria-hidden") !== "true",
      );
      const first = focusables[0];
      const last = focusables[focusables.length - 1];
      if (!first || !last) return;

      const active = document.activeElement;
      if (!drawer.contains(active)) {
        event.preventDefault();
        (event.shiftKey ? last : first).focus();
        return;
      }

      if (event.shiftKey && active === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && active === last) {
        event.preventDefault();
        first.focus();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [chatOpen, closeChat]);

  useEffect(() => {
    if (chatOpen) {
      if (!wasOpenRef.current) {
        previousFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
        wasOpenRef.current = true;
      }
      const raf = requestAnimationFrame(() => {
        if (inputRef.current && !inputRef.current.disabled) {
          inputRef.current.focus();
          return;
        }
        drawerRef.current?.querySelector<HTMLElement>(FOCUSABLE_SELECTOR)?.focus();
      });
      return () => cancelAnimationFrame(raf);
    }

    if (wasOpenRef.current) {
      wasOpenRef.current = false;
      const prev = previousFocusRef.current;
      previousFocusRef.current = null;
      if (prev?.isConnected) prev.focus();
    }
  }, [chatOpen]);

  useEffect(() => {
    if (!chatOpen) return;
    logEndRef.current?.scrollIntoView?.({ behavior: "smooth" });
  }, [chatOpen, turns.length, sending, failed]);

  useEffect(() => () => abortRef.current?.abort(), []);

  const sendTurn = useCallback(
    async (rawText: string, explicitHistory?: ChatHistoryItem[], appendUser = true) => {
      const clean = rawText.trim();
      if (!clean || !canChat || sending) return;

      const failedTurnId = appendUser ? (failed?.turnId ?? null) : null;
      const historyToSend: ChatHistoryItem[] =
        explicitHistory ??
        turns
          .filter((item) => item.id !== failedTurnId)
          .slice(-MAX_HISTORY_TO_SEND)
          .map((item) => ({ role: item.role, content: item.content }));

      let userTurnId: number;
      if (appendUser) {
        userTurnId = nextTurnId.current++;
        setTurns((prev) => [
          ...prev.filter((item) => item.id !== failedTurnId),
          { id: userTurnId, role: "user", content: clean, movies: [] },
        ]);
        setDraft("");
      } else {
        userTurnId = failed?.turnId ?? -1;
      }
      setFailed(null);
      setSending(true);

      abortRef.current?.abort();
      const controller = new AbortController();
      abortRef.current = controller;

      try {
        const res = await postChat(
          {
            message: clean,
            ...(historyToSend.length > 0 ? { history: historyToSend } : {}),
            ...(userId ? { user_id: userId } : {}),
          },
          { lang: getLang(), signal: controller.signal },
        );
        if (controller.signal.aborted) return;
        const replyId = nextTurnId.current++;
        setTurns((prev) => [
          ...prev,
          { id: replyId, role: "assistant", content: res.reply, movies: res.movies ?? [] },
        ]);
      } catch (err) {
        if (controller.signal.aborted) return;
        const code = isApiError(err) ? err.code : "dependency_unavailable";
        if (code === "not_ready") recheck();
        setFailed({ turnId: userTurnId, message: clean, history: historyToSend, errorCode: code });
      } finally {
        if (abortRef.current === controller) {
          abortRef.current = null;
          setSending(false);
        }
      }
    },
    [canChat, failed, getLang, recheck, sending, turns, userId],
  );

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    void sendTurn(draft);
  };

  const handleTextareaKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      void sendTurn(draft);
    }
  };

  const handleClear = () => {
    abortRef.current?.abort();
    abortRef.current = null;
    setSending(false);
    setFailed(null);
    setTurns([]);
  };

  if (!chatOpen) return null;

  const suggestions = [t.suggestion1, t.suggestion2, userId ? t.suggestion3Personal : t.suggestion3Generic];
  const errorText =
    failed?.errorCode === "not_ready"
      ? t.errorNotReady
      : failed?.errorCode === "invalid_request"
        ? t.errorInvalid
        : failed?.errorCode === "dependency_unavailable"
          ? t.errorUnavailable
          : t.errorGeneric;

  return (
    <>
      <div
        aria-hidden="true"
        onClick={closeChat}
        className="fixed inset-0 z-40 bg-sala/60 sm:bg-sala/30"
      />
      <aside
        id="chat-drawer"
        ref={drawerRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        className="fixed inset-y-0 right-0 z-50 flex w-full flex-col border-l border-linea bg-butaca sm:w-[26rem]"
      >
        <div className="flex items-center gap-2.5 border-b border-linea px-4 py-3.5">
          <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-proyector-suave text-proyector">
            <ChatSparkIcon className="h-4 w-4" />
          </span>
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <h2 id={titleId} className="cartelera-seccion truncate text-lg text-pantalla">
                {t.title}
              </h2>
              <span className="rounded bg-proyector-suave px-1.5 py-0.5 text-[11px] font-bold tracking-wide text-proyector">
                {t.aiBadge}
              </span>
            </div>
            {user && (
              <p className="truncate text-xs text-humo">{t.personalizedFor(user.user_name)}</p>
            )}
          </div>
          {turns.length > 0 && (
            <button
              type="button"
              onClick={handleClear}
              aria-label={t.clear}
              title={t.clear}
              className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-humo transition-colors hover:bg-butaca-2 hover:text-pantalla"
            >
              <TrashIcon className="h-4 w-4" />
            </button>
          )}
          <button
            type="button"
            onClick={closeChat}
            aria-label={t.close}
            title={t.close}
            className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-humo transition-colors hover:bg-butaca-2 hover:text-pantalla"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </div>

        <div
          role="log"
          aria-live="polite"
          aria-label={t.transcriptLabel}
          className="flex flex-1 flex-col gap-3 overflow-y-auto px-4 py-4"
        >
          {!canChat && (
            <div className="rounded-lg border border-linea bg-sala px-3.5 py-3 text-sm text-humo">
              {t.notReady}
            </div>
          )}

          {turns.length === 0 && (
            <div className="flex flex-col gap-3">
              <p className="rounded-xl border border-linea bg-sala px-3.5 py-3 text-sm leading-relaxed text-pantalla">
                {t.welcome}
              </p>
              {canChat && (
                <div role="group" aria-label={t.suggestionsLabel} className="flex flex-col gap-2">
                  {suggestions.map((prompt) => (
                    <button
                      key={prompt}
                      type="button"
                      disabled={sending}
                      onClick={() => void sendTurn(prompt)}
                      className="rounded-lg border border-linea bg-butaca-2/70 px-3 py-2 text-left text-xs font-medium text-pantalla transition-colors hover:border-proyector/40 hover:bg-butaca-2 disabled:opacity-50"
                    >
                      {prompt}
                    </button>
                  ))}
                </div>
              )}
            </div>
          )}

          {turns.map((turn) => (
            <div
              key={turn.id}
              className={`flex flex-col gap-2 ${turn.role === "user" ? "items-end" : "items-start"}`}
            >
              <div
                className={`max-w-[90%] rounded-xl px-3.5 py-2.5 text-sm leading-relaxed break-words whitespace-pre-wrap ${
                  turn.role === "user"
                    ? "border border-marquesina/30 bg-marquesina-suave text-pantalla"
                    : "border border-linea bg-sala text-pantalla"
                }`}
              >
                {turn.content}
              </div>
              {turn.movies.length > 0 && (
                <ul className="flex w-full max-w-[92%] flex-col gap-2">
                  {turn.movies.map((movie) => (
                    <li key={movie.id}>
                      <CompactMovieResult
                        movie={movie}
                        onNavigate={() => {
                          if (typeof window !== "undefined" && window.innerWidth < 640) {
                            closeChat();
                          }
                        }}
                      />
                    </li>
                  ))}
                </ul>
              )}
            </div>
          ))}

          {sending && (
            <div className="flex items-center gap-2 self-start rounded-xl border border-proyector/30 bg-proyector-suave px-3.5 py-2.5 text-xs font-medium text-proyector">
              <SpinnerIcon className="h-4 w-4" />
              <span>{t.thinking}</span>
            </div>
          )}

          {failed && !sending && (
            <div
              role="alert"
              className="flex flex-col gap-2 rounded-xl border border-alerta/40 bg-alerta-suave px-3.5 py-2.5 text-xs text-alerta"
            >
              <p>{errorText}</p>
              <button
                type="button"
                onClick={() => void sendTurn(failed.message, failed.history, false)}
                className="self-start rounded-md bg-alerta/20 px-2.5 py-1 font-semibold text-pantalla transition-colors hover:bg-alerta/30"
              >
                {t.retry}
              </button>
            </div>
          )}

          <div ref={logEndRef} />
        </div>

        <form onSubmit={handleSubmit} className="border-t border-linea bg-sala/60 p-3">
          <label htmlFor={`${titleId}-input`} className="sr-only">
            {t.inputLabel}
          </label>
          <div className="flex items-end gap-2">
            <textarea
              id={`${titleId}-input`}
              ref={inputRef}
              rows={2}
              maxLength={MAX_INPUT_CHARS}
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={handleTextareaKeyDown}
              disabled={!canChat || sending}
              placeholder={canChat ? t.placeholderReady : t.placeholderDisabled}
              className="max-h-28 min-h-[2.75rem] flex-1 resize-none rounded-lg border border-linea bg-butaca px-3 py-2 text-sm text-pantalla placeholder:text-humo/70 focus:border-marquesina focus:outline-none disabled:cursor-not-allowed disabled:opacity-50"
            />
            <button
              type="submit"
              disabled={!canChat || sending || draft.trim() === ""}
              aria-label={t.send}
              title={t.send}
              className="flex h-11 w-11 shrink-0 items-center justify-center rounded-lg bg-marquesina text-sala transition-colors hover:bg-marquesina/90 disabled:cursor-not-allowed disabled:opacity-40"
            >
              <SendIcon className="h-4 w-4" />
            </button>
          </div>
        </form>
      </aside>
    </>
  );
}

function CompactMovieResult({ movie, onNavigate }: { movie: MovieSummary; onNavigate: () => void }) {
  const { formatRating } = useFormat();
  const rating = formatRating(movie.imdb?.rating);
  const year = typeof movie.year === "number" ? String(movie.year) : null;

  return (
    <Link
      to={`/movies/${encodeURIComponent(movie.id)}`}
      onClick={onNavigate}
      className="group flex items-center gap-3 rounded-lg border border-linea bg-butaca-2/60 p-2 transition-colors hover:border-marquesina/60 hover:bg-butaca-2"
    >
      <div className="w-10 shrink-0">
        <Poster src={movie.poster} title={movie.title} />
      </div>
      <div className="min-w-0 flex-1">
        <p className="line-clamp-2 text-sm font-semibold text-pantalla group-hover:text-marquesina">
          {movie.title}
        </p>
        {(year || rating) && (
          <p className="mt-0.5 flex items-center gap-2.5 text-xs font-medium text-humo tabular-nums">
            {year && <span>{year}</span>}
            {rating && (
              <span className="inline-flex items-center gap-1">
                <StarIcon filled className="h-3 w-3" />
                {rating}
              </span>
            )}
          </p>
        )}
      </div>
    </Link>
  );
}
