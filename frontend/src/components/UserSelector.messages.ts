import { defineMessages } from "../i18n/messages";

/** Textos de `UserSelector` (spec §6, glosario §3.6). */
export const userSelectorMessages = defineMessages({
  /** Nombre del botón sin usuario elegido (glosario: "Elegir usuario"). */
  choose: { en: "Choose a user", es: "Elegir usuario" },
  /** Nombre del botón con usuario elegido. */
  trigger: {
    en: (name: string) => `Active user: ${name}`,
    es: (name: string) => `Usuario activo: ${name}`,
  },
  /** Nombre del campo de búsqueda del panel. */
  field: { en: "Active user", es: "Usuario activo" },
  placeholder: { en: "Search by name or ID", es: "Buscá por nombre o ID" },
  listbox: { en: "Users", es: "Usuarios" },
  remove: { en: "Remove user", es: "Quitar usuario" },
  loading: { en: "Loading users…", es: "Cargando usuarios…" },
  loadError: { en: "We couldn't load the user list.", es: "No pudimos cargar la lista de usuarios." },
  noMatches: { en: "No users match.", es: "No hay usuarios que coincidan." },
  /** Hay más coincidencias que las que se muestran (como máximo 50). */
  showing: {
    en: (shown: string, total: string) => `Showing ${shown} of ${total}. Type to filter.`,
    es: (shown: string, total: string) => `Mostrando ${shown} de ${total}. Escribí para filtrar.`,
  },
  count: {
    en: (count: number, formatted: string) => (count === 1 ? "1 user" : `${formatted} users`),
    es: (count: number, formatted: string) => (count === 1 ? "1 usuario" : `${formatted} usuarios`),
  },
});
