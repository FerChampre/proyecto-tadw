import { useCallback, useMemo } from "react";
import { useSearchParams } from "react-router";
import { useGenres } from "../../api/queries";
import { useNavigate } from "react-router";
import { catalogSearch, parseCatalogParams, type CatalogParams } from "../../lib/catalogParams";

export type NavigateCatalog = (next: CatalogParams, options?: { replace?: boolean }) => void;

/**
 * Estado del catálogo en la URL (spec §7, plan §3.4): lo lee ya normalizado contra la lista de
 * géneros y lo cambia armando la URL con los valores leídos. Cambiar de página o de género
 * agrega una entrada al historial; la búsqueda la reemplaza (`replace`).
 */
export function useCatalogParams() {
  const [searchParams] = useSearchParams();
  const genres = useGenres();
  // El género de la URL se valida contra los valores de la lista, no contra las etiquetas (F26).
  const genreValues = useMemo(() => genres.data?.map((genre) => genre.value), [genres.data]);
  const params = useMemo(() => parseCatalogParams(searchParams, genreValues), [searchParams, genreValues]);
  // Hay un género en la URL que todavía no se pudo validar (la lista no llegó).
  const genrePending = !genres.isSuccess && !!searchParams.get("genre");

  const routerNavigate = useNavigate();
  const navigate = useCallback<NavigateCatalog>(
    (next, options = {}) => {
      // `preventScrollReset`: filtrar o paginar no salta al principio de la ventana (cada
      // acción decide a dónde ir, ver `focusAndScrollTo`).
      routerNavigate({ pathname: "/", search: catalogSearch(next) }, { replace: options.replace, preventScrollReset: true });
    },
    [routerNavigate],
  );

  return { params, genres, genrePending, navigate };
}
