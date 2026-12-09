import type { MovieSummary } from "../api/types";
import { MovieCard } from "./MovieCard";
import { MovieCardSkeleton } from "./Skeleton";

/** 2, 3, 4, 6 y 8 columnas: divisores de 24, así no quedan filas incompletas (F34). */
const GRID = "grid grid-cols-2 gap-x-4 gap-y-8 sm:grid-cols-3 sm:gap-x-5 md:grid-cols-4 lg:grid-cols-6 2xl:grid-cols-8";
/** Tarjetas que cargan el poster enseguida: la primera fila en la pantalla más ancha. */
const PRIORITY_COUNT = 8;

export interface MovieGridProps {
  movies: MovieSummary[];
  /** Mientras carga la página siguiente: la grilla actual se ve atenuada, sin saltos (spec §7). */
  dimmed?: boolean;
  /** Nombre accesible de la lista (por ejemplo, "Catálogo"). */
  label?: string;
}

/** Grilla del catálogo: de 2 columnas en un teléfono a 8 en una pantalla grande (F34). */
export function MovieGrid({ movies, dimmed = false, label }: MovieGridProps) {
  return (
    <ul aria-label={label} aria-busy={dimmed || undefined} className={`${GRID} transition-opacity duration-200 ${dimmed ? "pointer-events-none opacity-50" : ""}`}>
      {movies.map((movie, index) => (
        // Durante la curación puede haber títulos repetidos, pero con `id` distinto (C9).
        <li key={movie.id} className="min-w-0">
          <MovieCard movie={movie} priority={index < PRIORITY_COUNT} />
        </li>
      ))}
    </ul>
  );
}

/** Grilla de esqueletos para la primera carga (spec §7). */
export function MovieGridSkeleton({ count = 12 }: { count?: number }) {
  return (
    <div aria-hidden="true" className={GRID}>
      {Array.from({ length: count }, (_, index) => (
        <MovieCardSkeleton key={index} />
      ))}
    </div>
  );
}
