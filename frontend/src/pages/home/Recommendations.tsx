import { useRecommendations } from "../../api/queries";
import { useMessages } from "../../i18n/messages";
import { useActiveUser } from "../../state/activeUser";
import { useSystemStatus } from "../../state/status";
import { Featured } from "./Featured";
import { homeMessages } from "./messages";
import { RecommendedSection } from "./RecommendedSection";
import { Welcome } from "./Welcome";

/** Marco de la bienvenida: sale hasta los bordes y su fondo (el mosaico) queda detrás de todo. */
const WELCOME_FRAME = "relative isolate -mx-gutter overflow-hidden bg-sala px-gutter pb-4";

/**
 * Todo lo que el inicio muestra de las recomendaciones (spec §5.5, §10, F14, F31): la cabecera
 * (la destacada o la bienvenida) y la fila "Recomendadas para vos". `HomePage` lo monta solo sin
 * búsqueda ni filtro y en la página 1, así que sin eso no se pide nada (M8).
 *
 * **La destacada es la primera recomendada** y la fila empieza en la segunda. Hay destacada solo
 * si el estado se conoce, `features.recommendations` está en `true`, hay un usuario y el pedido
 * devolvió al menos una película. En cualquier otro caso (sin usuario, en espera, cargando, con
 * error o lista vacía) la cabecera es la bienvenida, y la fila muestra el estado que corresponda
 * (spec §10). Con la bienvenida, la sección va dentro de su marco: su motivo o "Elegir usuario"
 * es la acción de la bienvenida, y no se repite.
 *
 * La cabecera y la fila usan la misma consulta (`useRecommendations`): un solo pedido.
 */
export function Recommendations({ catalogReady }: { catalogReady: boolean }) {
  const t = useMessages(homeMessages);
  const { known, features } = useSystemStatus();
  const { userId, user } = useActiveUser();
  const recommendations = useRecommendations(userId);

  const ready = known && features.recommendations && userId != null;
  const name = user?.user_name ?? userId;
  const items = ready ? (recommendations.data?.items ?? []) : [];
  const featured = items[0] ?? null;
  const fallback = recommendations.data?.strategy === "popular_fallback";

  // El mismo marco en los dos casos, así la sección no se vuelve a montar al pasar de la
  // bienvenida a la destacada. Con la bienvenida, el marco es la bienvenida: su fondo cubre
  // también la sección, y el motivo de espera o "Elegir usuario" de la sección es la acción de la
  // bienvenida (V2, V3), dicha una sola vez.
  return (
    <div data-testid={featured ? undefined : "welcome"} className={`flex flex-col gap-10 sm:gap-14 ${featured ? "" : WELCOME_FRAME}`}>
      {featured ? (
        <Featured movie={featured} reason={fallback ? t.reasonPopular : t.reasonPersonalized(name ?? "")} />
      ) : (
        <Welcome mosaicEnabled={catalogReady} />
      )}
      <RecommendedSection recommendations={recommendations} ready={ready} featured={featured != null} />
    </div>
  );
}
