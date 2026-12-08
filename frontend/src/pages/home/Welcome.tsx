import { useMovies } from "../../api/queries";
import { useHeaderOverlay } from "../../components/headerContext";
import { useMessages } from "../../i18n/messages";
import { DEFAULT_CATALOG_PARAMS } from "../../lib/catalogParams";
import { homeMessages } from "./messages";

export interface WelcomeProps {
  /** Pide el mosaico: es la misma consulta de la grilla (la primera página), así que no agrega pedidos. */
  mosaicEnabled: boolean;
}

/** Cuántos posters entran en el mosaico (de sobra para cubrir el fondo). */
const MOSAIC_COUNT = 24;

/**
 * Bienvenida del inicio (spec §5.5, F31, V2, V3): la cabecera cuando no hay destacada (sin
 * usuario, recomendaciones en espera, cargando o con error). Una frase sobre qué se puede hacer,
 * sobre un mosaico tenue con los posters de la primera página del catálogo. No pide ninguna ficha.
 *
 * La acción que corresponda ("Elegir usuario", o el motivo de espera) es la de la sección
 * "Recomendadas para vos", que `Recommendations` pone dentro del mismo marco, debajo de la
 * frase: así se dice una sola vez. Por eso este componente dibuja el fondo (posicionado contra
 * ese marco) y la frase, no el marco.
 *
 * Como la destacada, empieza debajo del encabezado fijo (que se vuelve transparente) y reserva su
 * alto (Q9). El velo de `sala` garantiza el contraste del texto con cualquier poster (Q8).
 */
export function Welcome({ mosaicEnabled }: WelcomeProps) {
  useHeaderOverlay(true);
  const t = useMessages(homeMessages);
  // La misma consulta que la grilla (primera página, sin filtros): un solo pedido.
  const movies = useMovies(DEFAULT_CATALOG_PARAMS, { enabled: mosaicEnabled });
  const posters = (movies.data?.items ?? [])
    .filter((movie): movie is typeof movie & { poster: string } => typeof movie.poster === "string" && movie.poster.trim() !== "")
    .slice(0, MOSAIC_COUNT);

  return (
    <>
      <div aria-hidden="true" data-testid="welcome-mosaic" className="absolute inset-0 -z-10 grid grid-cols-4 gap-2 opacity-25 sm:grid-cols-6 lg:grid-cols-8">
        {posters.map((movie) => (
          <img
            key={movie.id}
            src={movie.poster}
            alt=""
            loading="lazy"
            decoding="async"
            referrerPolicy="no-referrer"
            // Un poster que no carga deja un hueco, sin imagen rota.
            onError={(event) => {
              event.currentTarget.style.visibility = "hidden";
            }}
            className="aspect-[2/3] w-full rounded-poster object-cover"
          />
        ))}
      </div>
      <div aria-hidden="true" className="pointer-events-none absolute inset-0 -z-10 bg-sala/60" />
      <div aria-hidden="true" className="pointer-events-none absolute inset-x-0 bottom-0 -z-10 h-1/2 bg-gradient-to-t from-sala to-transparent" />
      <div aria-hidden="true" className="pointer-events-none absolute inset-x-0 top-0 -z-10 h-40 bg-gradient-to-b from-sala/80 to-transparent" />

      <div className="flex min-h-[18rem] flex-col justify-end gap-5 pt-[calc(var(--chrome-h,4rem)+3rem)] sm:min-h-[22rem] lg:min-h-[24rem]">
        <h2 className="cartelera max-w-3xl text-4xl text-pantalla sm:text-5xl xl:text-7xl">{t.welcomeTitle}</h2>
        <p className="max-w-[65ch] text-lg leading-[1.6] text-pantalla/90">{t.welcomeText}</p>
      </div>
    </>
  );
}
