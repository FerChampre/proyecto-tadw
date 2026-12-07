import { useDocumentTitle } from "../../components/useDocumentTitle";
import { hasCatalogFilters } from "../../lib/catalogParams";
import { useMessages } from "../../i18n/messages";
import { Catalog } from "./Catalog";
import { homeMessages } from "./messages";
import { Recommendations } from "./Recommendations";
import { useCatalogParams } from "./useCatalogParams";

/**
 * Inicio (spec §4, cambio 01 §5.5): sin búsqueda ni filtro y en la página 1 es la destacada (o la
 * bienvenida), "Recomendadas para vos" (§10), "Explorar por género" y "Todo el catálogo, de la A a
 * la Z" (§7). Con búsqueda, género o página > 1 no hay destacada ni recomendaciones (F14): el
 * título dice lo que se ve, y debajo van los géneros y la grilla. Con un género en la URL que
 * todavía no se validó, se espera a la lista de géneros para decidir (así no se piden de más).
 */
export function HomePage() {
  const t = useMessages(homeMessages);
  useDocumentTitle(null);
  const { params, genres, genrePending, navigate } = useCatalogParams();
  const home = !hasCatalogFilters(params) && params.page === 1 && !genrePending;

  return (
    <div className="flex flex-col gap-10 sm:gap-14">
      <h1 className="sr-only">{t.pageTitle}</h1>
      {home && <Recommendations catalogReady={genres.isSuccess} />}
      <Catalog params={params} genres={genres} navigate={navigate} home={home} />
    </div>
  );
}
