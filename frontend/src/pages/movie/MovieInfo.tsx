import { useId, useState, type ReactNode } from "react";
import { useGenreLabel } from "../../api/queries";
import type { MovieDetail, WithContentLanguage } from "../../api/types";
import { Billboard } from "../../components/Billboard";
import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { ContentLanguageNotice } from "../../components/ContentLanguageNotice";
import { useHeaderOverlay } from "../../components/headerContext";
import { Section } from "../../components/Section";
import { Skeleton } from "../../components/Skeleton";
import { StarIcon } from "../../components/Stars";
import { useFormat } from "../../i18n/format";
import { Link } from "react-router";
import { useMessages } from "../../i18n/messages";
import { useVocabulary } from "../../i18n/vocabulary";
import { catalogSearch } from "../../lib/catalogParams";
import { cleanList, cleanText } from "../../lib/text";
import { movieInfoMessages } from "./MovieInfo.messages";

/** Texto con la fila `dt`/`dd` de una lista de definiciones. */
interface Datum {
  label: string;
  value: string;
}

function joinList(values: ReadonlyArray<string | null | undefined> | null | undefined): string | null {
  const list = cleanList(values);
  return list.length > 0 ? list.join(", ") : null;
}

function present(items: Array<{ label: string; value: string | null }>): Datum[] {
  return items.filter((item): item is Datum => item.value != null);
}

export interface MovieInfoProps {
  /** La ficha, con el `Content-Language` de la respuesta (spec del cambio §4.3). */
  movie: WithContentLanguage<MovieDetail>;
  /** `true` mientras se ve la ficha del idioma anterior (`isPlaceholderData`): sin aviso y atenuada. */
  pending?: boolean;
  /** "Calificar": lleva el foco al formulario de reseña (V5). */
  onRate: () => void;
}

/**
 * Cabecera de la ficha (spec §8; cambio 01 §5.5): el `Billboard` con el poster y, al lado, el
 * título en voz de cartelera, los datos principales (año, duración, clasificación y tipo), el
 * rating de IMDb con sus votos, los géneros con su etiqueta y enlace al catálogo, la sinopsis con
 * el aviso del idioma, dirección, reparto y "Calificar". Los campos `null` o vacíos se omiten
 * (D4). Sin poster, la cabecera es lisa con el poster genérico (V8). Guion, países, idiomas y
 * estreno van al final, en `MovieDetails`.
 */
export function MovieInfo({ movie, pending = false, onRate }: MovieInfoProps) {
  const t = useMessages(movieInfoMessages);
  const { typeLabel } = useVocabulary();
  const { formatCount, formatRating, formatRuntime } = useFormat();
  const genreLabel = useGenreLabel();
  const year = typeof movie.year === "number" ? String(movie.year) : null;
  const runtime = formatRuntime(movie.runtime);
  const rated = cleanText(movie.rated);
  const genres = cleanList(movie.genres);
  const rating = formatRating(movie.imdb?.rating);
  const votes = movie.imdb?.votes;
  const formattedVotes = typeof votes === "number" ? formatCount(votes) : null;
  const directors = joinList(movie.directors);
  const cast = joinList(movie.cast);
  const isSeries = movie.type === "series";
  const hasFacts = year != null || runtime != null || rated != null || isSeries;

  return (
    <Billboard poster={movie.poster} title={movie.title} align="start">
      <h1 className="cartelera text-4xl break-words [overflow-wrap:anywhere] sm:text-5xl xl:text-7xl">{movie.title}</h1>

      {hasFacts && (
        <dl className="flex flex-wrap items-center gap-x-4 gap-y-2 text-base text-humo tabular-nums">
          {year && (
            <Fact label={t.year}>
              <span className="font-medium text-pantalla">{year}</span>
            </Fact>
          )}
          {runtime && (
            <Fact label={t.runtime}>
              <span className="font-medium text-pantalla">{runtime}</span>
            </Fact>
          )}
          {rated && (
            // El código de clasificación viene así de la base y se muestra tal cual (spec §3.5).
            <Fact label={t.rated}>
              <span className="rounded border border-humo/60 px-1.5 py-px text-sm font-semibold text-pantalla">{rated}</span>
            </Fact>
          )}
          {isSeries && (
            <Fact label={t.type}>
              <Badge tone="neutral">{typeLabel("series")}</Badge>
            </Fact>
          )}
        </dl>
      )}

      {(rating || genres.length > 0) && (
        <dl className="flex flex-wrap items-center gap-x-6 gap-y-3">
          {rating && (
            <div>
              <dt className="sr-only">{t.imdbRating}</dt>
              <dd className="flex flex-wrap items-baseline gap-x-2">
                <span className="inline-flex items-baseline gap-1.5 tabular-nums">
                  <StarIcon filled className="h-5 w-5 self-center" />
                  <span className="text-xl font-bold text-pantalla">{rating}</span>
                  <span className="text-sm text-humo">/10</span>
                </span>
                <span className="text-sm text-humo">{typeof votes === "number" && formattedVotes ? t.votes(formattedVotes, votes) : t.imdbSource}</span>
              </dd>
            </div>
          )}
          {genres.length > 0 && (
            <div>
              <dt className="sr-only">{t.genres}</dt>
              <dd>
                <ul className="flex flex-wrap gap-2">
                  {genres.map((genre) => (
                    <li key={genre}>
                      {/* El valor va en la URL; el `Link` agrega el idioma (L6). La etiqueta sale de la lista de géneros (§3.5). */}
                      <Link
                        to={`/${catalogSearch({ q: "", genre, page: 1 })}`}
                        className="inline-flex items-center rounded-full bg-butaca-2 px-3 py-1 text-sm font-medium text-pantalla transition-colors hover:bg-linea"
                      >
                        {genreLabel(genre)}
                      </Link>
                    </li>
                  ))}
                </ul>
              </dd>
            </div>
          )}
        </dl>
      )}

      <Synopsis plot={movie.plot} fullplot={movie.fullplot} contentLanguage={movie.contentLanguage} pending={pending} />

      {(directors || cast) && (
        <dl className="flex max-w-[65ch] flex-col gap-1.5 text-base">
          {directors && <Credit label={t.directors}>{directors}</Credit>}
          {cast && <Credit label={t.cast}>{cast}</Credit>}
        </dl>
      )}

      <div className="flex pt-2">
        <Button variant="primary" size="lg" onClick={onRate} className="w-full sm:w-auto">
          <StarIcon filled={false} className="h-5 w-5 text-sala" />
          {t.rate}
        </Button>
      </div>
    </Billboard>
  );
}

/** Un dato de la cabecera: la etiqueta solo para lectores de pantalla (el dato se explica solo). */
function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-center">
      <dt className="sr-only">{label}</dt>
      <dd>{children}</dd>
    </div>
  );
}

/** Dirección o reparto: la etiqueta en `humo` y el valor en `pantalla`. */
function Credit({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5 sm:flex-row sm:gap-4">
      <dt className="shrink-0 text-humo sm:w-28">{label}</dt>
      <dd className="min-w-0 break-words text-pantalla/90 [overflow-wrap:anywhere]">{children}</dd>
    </div>
  );
}

/**
 * Sinopsis: `plot`, y "Leer sinopsis completa" si `fullplot` existe y es distinto (D3). Si no hay
 * `plot` pero sí `fullplot` (datos sucios, base I7), se muestra `fullplot` directamente; sin
 * ninguno de los dos, "Sin sinopsis". Junto a ella, el aviso del idioma del contenido (§4.3).
 */
function Synopsis({
  plot,
  fullplot,
  contentLanguage,
  pending,
}: {
  plot: string | null;
  fullplot: string | null;
  contentLanguage: string | null;
  pending: boolean;
}) {
  const t = useMessages(movieInfoMessages);
  const [expanded, setExpanded] = useState(false);
  const textId = useId();
  const short = cleanText(plot);
  const full = cleanText(fullplot);
  const canExpand = short != null && full != null && full.trim() !== short.trim();
  const text = canExpand && expanded ? full : (short ?? full);

  return (
    <section aria-label={t.synopsis} aria-busy={pending || undefined} className="flex max-w-[65ch] flex-col items-start gap-2">
      {text ? (
        <p
          id={textId}
          className={`text-lg leading-[1.6] whitespace-pre-line break-words text-pantalla [overflow-wrap:anywhere] transition-opacity duration-200 ${pending ? "opacity-50" : ""}`}
        >
          {text}
        </p>
      ) : (
        <p className="text-lg text-humo italic">{t.noSynopsis}</p>
      )}
      {canExpand && (
        <button
          type="button"
          aria-expanded={expanded}
          aria-controls={textId}
          onClick={() => setExpanded((value) => !value)}
          className="rounded text-base font-semibold text-marquesina hover:underline"
        >
          {expanded ? t.showLess : t.readMore}
        </button>
      )}
      {text && <ContentLanguageNotice contentLanguage={contentLanguage} pending={pending} />}
    </section>
  );
}

/**
 * "Detalles", al final de la ficha (spec §8): guion, países, idiomas y estreno (en UTC, D8), como
 * lista de definiciones. Si no hay ninguno, la sección no se muestra.
 */
export function MovieDetails({ movie }: { movie: MovieDetail }) {
  const t = useMessages(movieInfoMessages);
  const { formatReleased } = useFormat();
  const items = present([
    { label: t.writers, value: joinList(movie.writers) },
    { label: t.countries, value: joinList(movie.countries) },
    { label: t.languages, value: joinList(movie.languages) },
    { label: t.released, value: formatReleased(movie.released) },
  ]);
  if (items.length === 0) return null;
  return (
    <Section title={t.details}>
      <dl className="grid gap-x-10 gap-y-4 sm:grid-cols-2">
        {items.map((item) => (
          <div key={item.label} className="min-w-0">
            <dt className="text-sm text-humo">{item.label}</dt>
            <dd className="mt-0.5 text-base break-words text-pantalla/90 [overflow-wrap:anywhere]">{item.value}</dd>
          </div>
        ))}
      </dl>
    </Section>
  );
}

/**
 * Esqueleto de la ficha mientras carga: la misma cabecera (poster 2:3 y líneas de texto), con el
 * encabezado transparente, así al llegar los datos no salta nada (Q9).
 */
export function MovieInfoSkeleton() {
  useHeaderOverlay();
  return (
    <div aria-hidden="true" className="-mx-gutter bg-butaca">
      <div className="flex min-h-[34rem] flex-col items-center gap-6 px-gutter pt-[calc(var(--chrome-h,4rem)+1.5rem)] pb-10 sm:min-h-[30rem] sm:flex-row sm:items-start sm:gap-10 sm:pt-[calc(var(--chrome-h,4rem)+3rem)] sm:pb-14 lg:min-h-[36rem]">
        <div className="w-40 shrink-0 sm:w-48 lg:w-60 xl:w-64">
          <Skeleton className="aspect-[2/3] w-full rounded-poster bg-butaca-2" />
        </div>
        <div className="flex w-full min-w-0 flex-1 flex-col gap-4">
          <Skeleton className="h-12 w-3/4 bg-butaca-2" />
          <Skeleton className="h-5 w-1/3 bg-butaca-2" />
          <div className="flex gap-2">
            <Skeleton className="h-8 w-20 rounded-full bg-butaca-2" />
            <Skeleton className="h-8 w-20 rounded-full bg-butaca-2" />
          </div>
          <Skeleton className="h-5 w-full max-w-[65ch] bg-butaca-2" />
          <Skeleton className="h-5 w-full max-w-[65ch] bg-butaca-2" />
          <Skeleton className="h-5 w-2/3 max-w-[65ch] bg-butaca-2" />
        </div>
      </div>
    </div>
  );
}
