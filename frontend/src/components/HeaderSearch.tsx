import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type FormEvent } from "react";
import { useLocation } from "react-router";
import { useConfig } from "../config";
import { useNavigate } from "react-router";
import { useMessages } from "../i18n/messages";
import { catalogSearch } from "../lib/catalogParams";
import { headerSearchMessages } from "./HeaderSearch.messages";
import { useRegisterPendingSearch } from "./headerContext";
import { CloseIcon, SearchIcon } from "./icons";

/**
 * Búsqueda del encabezado, en todas las pantallas (spec §5.5, F32, plan §5). Reemplaza al campo
 * del catálogo de la base.
 *
 * - En el inicio, el campo refleja `q` de la URL. Si la URL cambia por otro motivo (atrás,
 *   adelante, "Limpiar filtros"), el campo pasa a mostrar la de la URL.
 * - Escribir aplica la búsqueda `searchDebounceMs` (300 ms) después de la última tecla; Enter la
 *   aplica enseguida.
 *   - En el inicio cambia `q`, conserva `genre` y vuelve a la página 1, reemplazando la entrada
 *     del historial (escribir no lo llena), como la base (C2).
 *   - En otra pantalla va a `/?q=…` con una entrada nueva, así
 *     "atrás" vuelve a donde estaba.
 * - El encabezado no se remonta al navegar, así que el foco sigue en el campo (V7).
 * - En pantallas chicas, la lupa abre el campo a todo el ancho del encabezado.
 */
export function HeaderSearch() {
  const t = useMessages(headerSearchMessages);
  const { searchDebounceMs } = useConfig();
  const navigate = useNavigate();
  const location = useLocation();
  const inputId = useId();
  const inputRef = useRef<HTMLInputElement>(null);
  const toggleRef = useRef<HTMLButtonElement>(null);

  const onHome = location.pathname === "/";
  const params = new URLSearchParams(location.search);
  // Fuera del inicio no hay búsqueda vigente: el campo arranca vacío.
  const urlQ = onHome ? (params.get("q") ?? "").trim() : "";
  const urlGenre = onHome ? params.get("genre") : null;

  const [draft, setDraft] = useState(urlQ);
  const [expanded, setExpanded] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  // Última búsqueda en la que el campo y la URL coinciden.
  const syncedQ = useRef(urlQ);
  const latest = useRef({ onHome, urlQ, urlGenre });
  useLayoutEffect(() => {
    latest.current = { onHome, urlQ, urlGenre };
  });

  const cancelPending = () => {
    clearTimeout(timer.current);
    timer.current = undefined;
  };

  useEffect(() => {
    if (urlQ === syncedQ.current) return;
    syncedQ.current = urlQ;
    cancelPending();
    setDraft(urlQ);
  }, [urlQ]);

  // Una búsqueda pendiente no sigue al usuario a otra pantalla (por ejemplo, si abre una ficha).
  useEffect(() => cancelPending, [location.pathname]);

  const applySearch = useCallback(
    (value: string) => {
      cancelPending();
      const q = value.trim();
      const current = latest.current;
      if (q === current.urlQ) return;
      syncedQ.current = q;
      if (current.onHome) {
        void navigate({ pathname: "/", search: catalogSearch({ q, genre: current.urlGenre, page: 1 }) }, { replace: true, preventScrollReset: true });
      } else {
        void navigate({ pathname: "/", search: catalogSearch({ q, genre: null, page: 1 }) });
      }
    },
    [navigate],
  );

  // El filtro de género del catálogo pide la búsqueda pendiente junto con el género (C3).
  useRegisterPendingSearch(() => {
    if (timer.current === undefined) return null;
    cancelPending();
    const q = draft.trim();
    syncedQ.current = q;
    return q;
  });

  const onChange = (value: string) => {
    setDraft(value);
    cancelPending();
    timer.current = setTimeout(() => applySearch(value), searchDebounceMs);
  };

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    applySearch(draft);
  };

  const clear = () => {
    setDraft("");
    applySearch("");
    inputRef.current?.focus();
  };

  const open = () => {
    setExpanded(true);
    // El campo se muestra en este mismo render: se enfoca después de pintarlo.
    requestAnimationFrame(() => inputRef.current?.focus());
  };
  const close = () => {
    setExpanded(false);
    toggleRef.current?.focus();
  };

  return (
    <>
      {/* Pantallas chicas: la lupa abre el campo. */}
      <button
        ref={toggleRef}
        type="button"
        onClick={open}
        aria-label={t.label}
        aria-expanded={expanded}
        aria-controls={inputId}
        className={`flex h-10 w-10 items-center justify-center rounded-lg text-pantalla transition-colors hover:bg-butaca-2 sm:hidden ${expanded ? "invisible" : ""}`}
      >
        <SearchIcon className="h-5 w-5" />
      </button>
      <form
        role="search"
        onSubmit={onSubmit}
        className={`items-center max-sm:absolute max-sm:inset-0 max-sm:z-10 max-sm:gap-2 max-sm:bg-sala max-sm:px-gutter sm:relative sm:flex ${expanded ? "flex" : "max-sm:hidden"}`}
      >
        <label htmlFor={inputId} className="sr-only">
          {t.label}
        </label>
        <div className="relative min-w-0 flex-1">
          <span className="pointer-events-none absolute top-1/2 left-3 z-10 -translate-y-1/2 text-humo">
            <SearchIcon />
          </span>
          <input
            ref={inputRef}
            id={inputId}
            type="search"
            value={draft}
            onChange={(event) => onChange(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Escape" && expanded) close();
            }}
            placeholder={t.placeholder}
            autoComplete="off"
            enterKeyHint="search"
            spellCheck={false}
            className="h-10 w-full rounded-lg bg-butaca/85 pr-9 pl-9 text-sm text-pantalla backdrop-blur-sm transition-colors placeholder:text-humo hover:bg-butaca-2 focus:bg-butaca-2 sm:w-52 md:w-56 lg:w-64 xl:w-72 [&::-webkit-search-cancel-button]:hidden"
          />
          {draft !== "" && (
            <button
              type="button"
              onClick={clear}
              aria-label={t.clear}
              className="absolute top-1/2 right-1 flex h-8 w-8 -translate-y-1/2 items-center justify-center rounded-md text-humo transition-colors hover:bg-linea hover:text-pantalla"
            >
              <CloseIcon />
            </button>
          )}
        </div>
        {expanded && (
          <button type="button" onClick={close} aria-label={t.close} className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-pantalla hover:bg-butaca-2 sm:hidden">
            <CloseIcon className="h-5 w-5" />
          </button>
        )}
      </form>
    </>
  );
}
