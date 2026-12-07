import { useEffect, useId, useMemo, useRef, useState, type FocusEvent, type KeyboardEvent, type ReactNode } from "react";
import type { User } from "../api/types";
import { useConfig } from "../config";
import { useFormat } from "../i18n/format";
import { useMessages } from "../i18n/messages";
import { initials, matchesSearch } from "../lib/text";
import { useActiveUser } from "../state/activeUser";
import { CheckIcon, SearchIcon, UserIcon } from "./icons";
import { userSelectorMessages } from "./UserSelector.messages";

/** Círculo con las iniciales del usuario (en `marquesina`, el elemento activo). */
export function UserInitials({ name, className = "h-8 w-8 text-xs" }: { name: string; className?: string }) {
  return (
    <span aria-hidden="true" className={`flex shrink-0 items-center justify-center rounded-full bg-marquesina font-bold text-sala ${className}`}>
      {initials(name) || "?"}
    </span>
  );
}

export interface UserSelectorProps {
  className?: string;
  /** Algo más al pie del panel (por ejemplo, "Mis reseñas" en pantallas chicas). */
  footer?: ReactNode;
}

/**
 * Selector del usuario activo (spec §6, §5.5; plan §3.5). En el encabezado es un botón con las
 * iniciales y el nombre (en pantallas chicas, solo las iniciales); sin usuario, dice "Elegir
 * usuario". Abre un panel con un *combobox* ARIA con lista (*listbox*), que filtra por nombre o
 * `user_id` (subcadena, sin mayúsculas ni acentos) y muestra hasta `config.userSearchLimit` (50)
 * coincidencias. Teclado: flechas, Inicio, Fin, Enter, Escape y Tab. El campo se llama "Usuario
 * activo"; cada opción, por el nombre y el ID.
 *
 * `openUserSelector()` (de `useActiveUser`) abre el panel con el foco en el campo (R2).
 */
export function UserSelector({ className = "", footer }: UserSelectorProps) {
  const t = useMessages(userSelectorMessages);
  const { userId, user, users, usersStatus, setUserId, registerUserSelector } = useActiveUser();
  const { userSearchLimit } = useConfig();
  const { formatCount } = useFormat();
  const rootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const baseId = useId();
  const panelId = `${baseId}-panel`;
  const inputId = `${baseId}-input`;
  const listboxId = `${baseId}-listbox`;
  const optionId = (id: string) => `${baseId}-option-${id}`;

  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);

  const allMatches = useMemo(
    () => (open ? (users ?? []).filter((candidate) => matchesSearch(query, candidate.user_name, candidate.user_id)) : []),
    [open, users, query],
  );
  const matches = allMatches.slice(0, userSearchLimit);
  const active = open ? matches[Math.min(activeIndex, matches.length - 1)] : undefined;

  const openPanel = () => {
    setQuery("");
    const selectedIndex = userId ? (users ?? []).slice(0, userSearchLimit).findIndex((candidate) => candidate.user_id === userId) : -1;
    setActiveIndex(Math.max(0, selectedIndex));
    setOpen(true);
  };
  const close = ({ returnFocus = false } = {}) => {
    setOpen(false);
    setQuery("");
    if (returnFocus) triggerRef.current?.focus();
  };
  const choose = (chosen: User) => {
    setUserId(chosen.user_id);
    close({ returnFocus: true });
  };

  // Al abrir, el foco va al campo (el panel ya está visible en este render).
  useEffect(() => {
    if (open) inputRef.current?.focus();
  }, [open]);

  useEffect(() => {
    registerUserSelector(() => {
      openPanel();
      inputRef.current?.focus();
    });
    return () => registerUserSelector(null);
  });

  const activeOptionId = active ? optionId(active.user_id) : undefined;
  useEffect(() => {
    if (activeOptionId) document.getElementById(activeOptionId)?.scrollIntoView({ block: "nearest" });
  }, [activeOptionId]);

  // El panel se cierra cuando el foco sale del selector (Tab afuera o clic en otro lado).
  const onBlur = (event: FocusEvent<HTMLDivElement>) => {
    const next = event.relatedTarget;
    if (open && !(next instanceof Node && rootRef.current?.contains(next))) close();
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    switch (event.key) {
      case "ArrowDown":
        event.preventDefault();
        setActiveIndex((index) => Math.min(index + 1, Math.max(0, matches.length - 1)));
        break;
      case "ArrowUp":
        event.preventDefault();
        setActiveIndex((index) => Math.max(index - 1, 0));
        break;
      case "Home":
        event.preventDefault();
        setActiveIndex(0);
        break;
      case "End":
        event.preventDefault();
        setActiveIndex(Math.max(0, matches.length - 1));
        break;
      case "Enter":
        if (active) {
          event.preventDefault();
          choose(active);
        }
        break;
      case "Escape":
        event.preventDefault();
        close({ returnFocus: true });
        break;
    }
  };

  const displayName = user?.user_name ?? userId ?? "";
  let statusText: string;
  if (usersStatus === "pending") statusText = t.loading;
  else if (usersStatus === "error") statusText = t.loadError;
  else if (matches.length === 0) statusText = t.noMatches;
  else if (allMatches.length > matches.length) statusText = t.showing(formatCount(matches.length) ?? "", formatCount(allMatches.length) ?? "");
  else statusText = t.count(matches.length, formatCount(matches.length) ?? "");

  return (
    <div ref={rootRef} onBlur={onBlur} className={`relative ${className}`}>
      <button
        ref={triggerRef}
        type="button"
        onClick={() => (open ? close() : openPanel())}
        aria-expanded={open}
        aria-controls={panelId}
        aria-label={userId ? t.trigger(displayName) : undefined}
        className="flex h-10 max-w-56 items-center gap-2.5 rounded-lg pr-1 pl-1 text-sm font-medium text-pantalla transition-colors hover:bg-butaca-2 lg:pr-3"
      >
        {userId ? (
          <>
            <UserInitials name={displayName} />
            <span className="truncate max-lg:sr-only">{displayName}</span>
          </>
        ) : (
          <>
            <span aria-hidden="true" className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-butaca-2 text-humo">
              <UserIcon />
            </span>
            <span className="truncate max-md:sr-only">{t.choose}</span>
          </>
        )}
      </button>

      <div id={panelId} hidden={!open} className="absolute right-0 z-50 mt-2 w-[min(24rem,calc(100vw-2rem))] overflow-hidden rounded-xl bg-butaca ring-1 ring-linea">
        <div className="relative border-b border-linea p-2">
          <label htmlFor={inputId} className="sr-only">
            {t.field}
          </label>
          <span className="pointer-events-none absolute top-1/2 left-5 -translate-y-1/2 text-humo">
            <SearchIcon />
          </span>
          <input
            ref={inputRef}
            id={inputId}
            type="text"
            role="combobox"
            aria-expanded={open}
            aria-controls={listboxId}
            aria-autocomplete="list"
            aria-activedescendant={activeOptionId}
            autoComplete="off"
            spellCheck={false}
            placeholder={t.placeholder}
            value={query}
            onChange={(event) => {
              setQuery(event.target.value);
              setActiveIndex(0);
            }}
            onKeyDown={onKeyDown}
            className="h-10 w-full rounded-lg bg-butaca-2 pr-3 pl-9 text-sm text-pantalla placeholder:text-humo"
          />
        </div>
        <ul
          id={listboxId}
          role="listbox"
          aria-label={t.listbox}
          // Evita que el clic en una opción le quite el foco al campo antes de elegirla.
          onMouseDown={(event) => event.preventDefault()}
          className="max-h-80 overflow-y-auto py-1"
        >
          {matches.map((candidate) => {
            const isActive = candidate.user_id === active?.user_id;
            const isSelected = candidate.user_id === userId;
            return (
              <li
                key={candidate.user_id}
                id={optionId(candidate.user_id)}
                role="option"
                aria-selected={isSelected}
                onClick={() => choose(candidate)}
                onMouseMove={() => setActiveIndex(matches.indexOf(candidate))}
                className={`flex cursor-pointer items-center gap-3 px-3 py-2 text-sm ${isActive ? "bg-butaca-2 text-pantalla" : "text-pantalla/90"}`}
              >
                <span className="min-w-0 flex-1 truncate">
                  <span className="font-medium">{candidate.user_name}</span> <span className="text-xs text-humo tabular-nums">{candidate.user_id}</span>
                </span>
                {isSelected && <CheckIcon className="h-4 w-4 shrink-0 text-marquesina" />}
              </li>
            );
          })}
        </ul>
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-linea px-3 py-2">
          <p className="text-xs text-humo" aria-live="polite">
            {open ? statusText : ""}
          </p>
          {(userId || footer) && (
            <div className="flex items-center gap-1">
              {/* Un enlace del pie (por ejemplo, "Mis reseñas") cierra el panel al usarlo. */}
              {footer && <div onClickCapture={() => close()}>{footer}</div>}
              {userId && (
                <button
                  type="button"
                  onClick={() => {
                    setUserId(null);
                    close({ returnFocus: true });
                  }}
                  className="rounded-md px-2 py-1 text-xs font-semibold text-humo transition-colors hover:bg-butaca-2 hover:text-pantalla"
                >
                  {t.remove}
                </button>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
