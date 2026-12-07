import type { UseQueryResult } from "@tanstack/react-query";
import type { ReactNode } from "react";
import type { ApiError } from "../api/client";
import type { ScoredMovie } from "../api/types";
import { useMessages } from "../i18n/messages";
import { useVocabulary } from "../i18n/vocabulary";
import { EmptyState } from "./EmptyState";
import { ErrorState } from "./ErrorState";
import { SpinnerIcon } from "./icons";
import { MovieCard } from "./MovieCard";
import { recommenderRowMessages } from "./RecommenderRow.messages";
import { Row, RowSkeleton } from "./Row";

/**
 * Lo que comparten "Recomendadas para vos" (inicio) y "Más como esta" (ficha), spec §10:
 * los avisos de la sección y el resultado del pedido al recomendador. El orden de prioridad
 * (estado desconocido → `features.recommendations` en `false` → sin usuario) lo decide cada
 * sección; esto resuelve lo que viene después (cargando, reintentando, error, vacía, fila).
 */

/** Aviso en lugar de la fila: estado desconocido, en espera, sin usuario, vacía. */
export function RowNotice({ title, action }: { title: ReactNode; action?: ReactNode }) {
  return <EmptyState title={title} action={action} />;
}

export interface RecommenderRowProps {
  query: UseQueryResult<{ items: ScoredMovie[] }, ApiError>;
  /** Nombre accesible de la fila (el título de la sección). */
  label: string;
  /** Máximo de películas (el `limit` del pedido: 12). Puede llegar menos (spec §12.1). */
  limit: number;
  /** Título del error genérico ("No pudimos cargar…"). */
  errorTitle: string;
  /** Texto para un `404` (similares: la película no está en el modelo). Sin él, un `404` es un error más. */
  notFoundText?: string;
  /**
   * Cuántas películas del principio de la lista no se muestran en la fila (por defecto, ninguna).
   * El inicio salta la primera: ya está en la destacada (spec §5.5, F31).
   */
  skip?: number;
}

export function RecommenderRow({ query, label, limit, errorTitle, notFoundText, skip = 0 }: RecommenderRowProps) {
  const t = useMessages(recommenderRowMessages);
  const { errorMessage } = useVocabulary();
  if (query.isPending) {
    // Mientras reintenta un `503` (el recomendador cargando su modelo o el backend reiniciándose),
    // la consulta sigue pendiente y `failureReason` dice por qué (plan §3.2).
    const code = query.failureReason?.code;
    const retrying = code === "dependency_unavailable" || code === "not_ready";
    return (
      <div className="flex flex-col gap-3">
        {retrying ? (
          <p role="status" className="flex items-center gap-2 text-sm text-humo">
            <SpinnerIcon className="h-4 w-4 text-marquesina" />
            {t.retrying}
          </p>
        ) : (
          <p role="status" className="sr-only">
            {t.loading}
          </p>
        )}
        <RowSkeleton />
      </div>
    );
  }

  if (query.isError) {
    if (notFoundText && query.error.code === "not_found") {
      return <RowNotice title={notFoundText} />;
    }
    return <ErrorState title={errorTitle} message={errorMessage(query.error)} onRetry={() => void query.refetch()} />;
  }

  // El `score` no se muestra (spec §10); `MovieCard` usa solo la vista `MovieSummary`.
  const all = query.data.items.slice(0, limit);
  if (all.length === 0) {
    return <RowNotice title={t.empty} />;
  }
  const movies = all.slice(skip);
  if (movies.length === 0) return null;
  return <Row items={movies} getKey={(movie) => movie.id} renderItem={(movie) => <MovieCard movie={movie} />} label={label} />;
}
