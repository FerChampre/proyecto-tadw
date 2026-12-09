import type { MouseEvent } from "react";
import type { Genre } from "../api/types";
import { Link, useNavigate } from "react-router";
import { useMessages } from "../i18n/messages";
import { catalogSearch } from "../lib/catalogParams";
import { genreRailMessages } from "./GenreRail.messages";
import { useTakePendingSearch } from "./headerContext";
import { Row } from "./Row";

export interface GenreRailProps {
  /** La lista de `GET /api/genres`: el valor va en la URL y se muestra la etiqueta (F26). */
  genres: readonly Genre[];
  /** Valor del género activo, o `null` (marca "Todos"). */
  current: string | null;
  /** Búsqueda vigente (`q`): elegir un género la conserva y vuelve a la página 1. */
  q?: string;
  /** Nombre accesible de la lista (por defecto, "Géneros"). */
  label?: string;
}

const PILL = "flex h-9 items-center rounded-full px-4 text-sm font-medium whitespace-nowrap transition-colors";
const PILL_ACTIVE = "bg-marquesina text-sala";
const PILL_IDLE = "bg-butaca-2 text-pantalla hover:bg-linea";

/**
 * "Explorar por género" (spec §5.5): una fila de enlaces al catálogo filtrado (`/?genre=X`),
 * con "Todos" primero y el actual marcado (`aria-current`). Reemplaza al
 * `<select>` de la base. Son filtros, así que tienen forma de píldora (spec §5.3).
 *
 * Si en el buscador del encabezado hay algo escrito que todavía no se aplicó, el enlace lo
 * incluye: la búsqueda y el género se piden juntos (C3).
 */
export function GenreRail({ genres, current, q = "", label }: GenreRailProps) {
  const t = useMessages(genreRailMessages);
  const navigate = useNavigate();
  const takePendingSearch = useTakePendingSearch();
  const options: Array<{ value: string | null; label: string }> = [{ value: null, label: t.all }, ...genres];

  const href = (genre: string | null, search: string) => `/${catalogSearch({ q: search, genre, page: 1 })}`;
  const onClick = (event: MouseEvent<HTMLAnchorElement>, genre: string | null) => {
    const pending = takePendingSearch();
    if (pending == null || pending === q) return;
    event.preventDefault();
    void navigate(href(genre, pending), { preventScrollReset: true });
  };

  return (
    <Row
      items={options}
      getKey={(option) => option.value ?? ""}
      label={label ?? t.label}
      itemClassName=""
      gapClassName="gap-2"
      renderItem={(option) => {
        const active = option.value === current;
        return (
          <Link
            to={href(option.value, q)}
            preventScrollReset
            aria-current={active ? "page" : undefined}
            onClick={(event) => onClick(event, option.value)}
            className={`${PILL} ${active ? PILL_ACTIVE : PILL_IDLE}`}
          >
            {option.label}
          </Link>
        );
      }}
    />
  );
}
