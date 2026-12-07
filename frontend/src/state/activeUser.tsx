import { useQuery } from "@tanstack/react-query";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { usersQueryOptions } from "../api/queryKeys";
import type { User } from "../api/types";
import { useGetLang } from "../i18n/LangProvider";

/**
 * Usuario activo (spec §6, plan §3.5). Al principio no hay ninguno (F5). La elección se guarda
 * en `localStorage` y se usa enseguida, sin esperar a la lista de usuarios; cuando la lista
 * llega, si el guardado no está, se descarta (U4). Un `404` de un pedido con ese usuario también
 * lo descarta (ver `discardUserIfActive`).
 */

export const USER_STORAGE_KEY = "dcic-flix26.user_id";

function readStoredUserId(): string | null {
  try {
    const value = globalThis.localStorage?.getItem(USER_STORAGE_KEY);
    return value && value.trim() !== "" ? value : null;
  } catch {
    return null;
  }
}

function writeStoredUserId(userId: string | null): void {
  try {
    if (userId) globalThis.localStorage?.setItem(USER_STORAGE_KEY, userId);
    else globalThis.localStorage?.removeItem(USER_STORAGE_KEY);
  } catch {
    // Sin almacenamiento (modo privado, cuota): la elección dura lo que la pestaña.
  }
}

export interface ActiveUserContextValue {
  /** `user_id` elegido, o `null`. Puede venir de `localStorage` antes de que llegue la lista. */
  userId: string | null;
  /** El usuario elegido, cuando la lista ya llegó. */
  user: User | null;
  /** Elige (o quita, con `null`) el usuario activo y lo guarda en `localStorage`. */
  setUserId: (userId: string | null) => void;
  /** Descarta el usuario activo si es `userId` (por ejemplo, porque un pedido con él dio `404`). */
  discardUserIfActive: (userId: string) => void;
  /** Si `userId` está en la lista del backend: decide si el nombre de una reseña enlaza a `/users/:id` (spec §8). */
  isKnownUser: (userId: string | null | undefined) => boolean;
  /** Busca un usuario de la lista por `user_id`. */
  getUser: (userId: string | null | undefined) => User | undefined;
  /** La lista de `GET /api/users`, o `undefined` mientras carga o si falló. */
  users: User[] | undefined;
  usersStatus: "pending" | "error" | "success";
  /** Abre el selector del encabezado y le da el foco (botón "Elegí un usuario…", spec §9 R2). */
  openUserSelector: () => void;
  /** Lo usa `UserSelector` para recibir los pedidos de `openUserSelector`. */
  registerUserSelector: (open: (() => void) | null) => void;
}

const ActiveUserContext = createContext<ActiveUserContextValue | null>(null);

export function ActiveUserProvider({ children }: { children: ReactNode }) {
  const [storedId, setStoredId] = useState<string | null>(readStoredUserId);
  const usersQuery = useQuery(usersQueryOptions(useGetLang()));
  const users = usersQuery.data?.items;

  const byId = useMemo(() => new Map((users ?? []).map((user) => [user.user_id, user])), [users]);

  // U4: cuando llega la lista, un guardado que no está en ella se descarta.
  const storedIsUnknown = users != null && storedId != null && !byId.has(storedId);
  const userId = storedIsUnknown ? null : storedId;
  useEffect(() => {
    if (storedIsUnknown) writeStoredUserId(null);
  }, [storedIsUnknown]);

  const setUserId = useCallback((next: string | null) => {
    setStoredId(next);
    writeStoredUserId(next);
  }, []);

  const discardUserIfActive = useCallback((id: string) => {
    setStoredId((current) => (current === id ? null : current));
    if (readStoredUserId() === id) writeStoredUserId(null);
  }, []);

  const selectorOpener = useRef<(() => void) | null>(null);
  const registerUserSelector = useCallback((open: (() => void) | null) => {
    selectorOpener.current = open;
  }, []);
  const openUserSelector = useCallback(() => selectorOpener.current?.(), []);

  const value = useMemo<ActiveUserContextValue>(
    () => ({
      userId,
      user: userId ? (byId.get(userId) ?? null) : null,
      setUserId,
      discardUserIfActive,
      isKnownUser: (id) => id != null && byId.has(id),
      getUser: (id) => (id != null ? byId.get(id) : undefined),
      users,
      usersStatus: usersQuery.status,
      openUserSelector,
      registerUserSelector,
    }),
    [userId, byId, setUserId, discardUserIfActive, users, usersQuery.status, openUserSelector, registerUserSelector],
  );

  return <ActiveUserContext.Provider value={value}>{children}</ActiveUserContext.Provider>;
}

// oxlint-disable-next-line react/only-export-components
export function useActiveUser(): ActiveUserContextValue {
  const value = useContext(ActiveUserContext);
  if (!value) throw new Error("useActiveUser necesita <ActiveUserProvider>");
  return value;
}
