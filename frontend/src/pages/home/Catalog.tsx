import type { UseQueryResult } from "@tanstack/react-query";
import { useEffect, useId, useRef } from "react";
import type { ApiError } from "../../api/client";
import { useGenreLabel, useMovies } from "../../api/queries";
import type { Genre } from "../../api/types";
import { Button } from "../../components/Button";
import { buttonClasses } from "../../components/buttonClasses";
import { EmptyState } from "../../components/EmptyState";
import { ErrorState } from "../../components/ErrorState";
import { focusAndScrollTo } from "../../components/focusSection";
import { GenreRail } from "../../components/GenreRail";
import { MovieGrid, MovieGridSkeleton } from "../../components/MovieGrid";
import { Pagination } from "../../components/Pagination";
import { Section } from "../../components/Section";
import { Skeleton } from "../../components/Skeleton";
import { useConfig } from "../../config";
import { useFormat } from "../../i18n/format";
import { Link } from "react-router";
import { useMessages } from "../../i18n/messages";
import { useVocabulary } from "../../i18n/vocabulary";
import { catalogSearch, DEFAULT_CATALOG_PARAMS, hasCatalogFilters, type CatalogParams } from "../../lib/catalogParams";
import { totalPages } from "../../lib/format";
import { homeMessages } from "./messages";
import type { NavigateCatalog } from "./useCatalogParams";

export interface CatalogProps {
  params: CatalogParams;
  genres: UseQueryResult<Genre[], ApiError>;
  navigate: NavigateCatalog;
  /**
   * Inicio sin búsqueda ni filtro y en la página 1 (F14): arriba de la grilla hay "Explorar por
   * género" y la sección se titula "Todo el catálogo, de la A a la Z". Si no, el título dice lo que
   * se ve (spec §5.5) y la fila de géneros va debajo.
   */
  home: boolean;
}

/**
 * Catálogo en `/` (spec §7, §5.5): fila de géneros (reemplaza al `<select>`), grilla y
 * paginación, todo en la URL; la búsqueda por título está en el encabezado (F32).
 * El pedido espera la lista de géneros (el género de la URL se valida contra ella) y se arma con
 * los valores ya leídos. Mientras carga otra página, la anterior se ve atenuada.
 */
export function Catalog({ params, genres, navigate, home }: CatalogProps) {
  const t = useMessages(homeMessages);
  const { pageSizes } = useConfig();
  const format = useFormat();
  const genreLabel = useGenreLabel();
  const { errorMessage } = useVocabulary();
  const movies = useMovies(params, { enabled: genres.isSuccess });
  const headingId = useId();
  const headingRef = useRef<HTMLHeadingElement>(null);

  // Al cambiar de página con los botones, se vuelve al principio de la grilla. Se hace después
  // de mostrar la página nueva: "Recomendadas para vos" puede desaparecer y mover la grilla.
  const pageChangeRequested = useRef(false);
  useEffect(() => {
    if (!pageChangeRequested.current) return;
    pageChangeRequested.current = false;
    focusAndScrollTo(headingRef.current);
  }, [params.page]);

  const goToPage = (page: number) => {
    pageChangeRequested.current = true;
    navigate({ ...params, page });
  };
  const clearFilters = () => navigate(DEFAULT_CATALOG_PARAMS);

  const data = movies.data;
  const settled = data != null && !movies.isPlaceholderData;
  const lastPage = data ? totalPages(data.total, pageSizes.catalog) : 1;
  const genreText = params.genre ? genreLabel(params.genre) : null;

  // Título: en el inicio, el del catálogo; con búsqueda o género, lo que se ve (con la etiqueta).
  let title: string;
  if (params.q && genreText) title = t.genreSearchResultsTitle(genreText, params.q);
  else if (params.q) title = t.searchResultsTitle(params.q);
  else if (genreText) title = genreText;
  else title = t.catalogTitle;

  let summary: string | null = null;
  if (settled) {
    const count = format.formatCount(data.total) ?? String(data.total);
    summary = hasCatalogFilters(params) ? t.resultsCount(data.total, count, params.q, genreText) : t.titlesCount(data.total, count);
  } else if (data) {
    summary = t.loadingSummary;
  }

  let body;
  if (genres.isError || movies.isError) {
    const error = genres.isError ? genres.error : movies.error;
    body = (
      <ErrorState
        title={t.loadError}
        message={errorMessage(error)}
        onRetry={() => void (genres.isError ? genres.refetch() : movies.refetch())}
      />
    );
  } else if (!data) {
    body = (
      <>
        <p role="status" className="sr-only">
          {t.loadingCatalog}
        </p>
        <MovieGridSkeleton count={pageSizes.catalog} />
      </>
    );
  } else if (settled && data.total === 0) {
    body = (
      <EmptyState
        title={t.noMovies}
        message={hasCatalogFilters(params) ? t.noMoviesFiltered : t.noMoviesEmpty}
        action={
          hasCatalogFilters(params) && (
            <Button variant="primary" onClick={clearFilters}>
              {t.clearFilters}
            </Button>
          )
        }
      />
    );
  } else if (settled && data.items.length === 0) {
    body = (
      <EmptyState
        title={t.pageMissing}
        message={lastPage === 1 ? t.pageMissingSingle : t.pageMissingMany(lastPage, format.formatCount(lastPage) ?? String(lastPage))}
        action={
          <Link to={`/${catalogSearch({ ...params, page: 1 })}`} className={buttonClasses({ variant: "primary" })}>
            {t.goToFirstPage}
          </Link>
        }
      />
    );
  } else {
    body = (
      <div className="flex flex-col gap-8">
        <MovieGrid movies={data.items} dimmed={movies.isPlaceholderData} label={t.gridLabel} />
        {lastPage > 1 && (
          <Pagination
            page={params.page}
            totalPages={lastPage}
            onPageChange={goToPage}
            disabled={movies.isPlaceholderData}
            label={t.paginationLabel}
            className="border-t border-linea/60 pt-6"
          />
        )}
      </div>
    );
  }

  // La lista de géneros todavía no llegó (o falló: el error ya está en el cuerpo): se reserva su lugar.
  const rail = genres.data ? <GenreRail genres={genres.data} current={params.genre} q={params.q} /> : <GenreRailSkeleton />;

  return (
    <>
      {home && <Section title={t.genresTitle}>{rail}</Section>}
      <Section
        title={title}
        headingId={headingId}
        headingRef={headingRef}
        description={
          <span aria-live="polite" className="block min-h-5">
            {summary}
          </span>
        }
      >
        {!home && rail}
        {body}
      </Section>
    </>
  );
}

/** Píldoras de esqueleto mientras llega la lista de géneros. */
function GenreRailSkeleton() {
  return (
    <div aria-hidden="true" className="flex gap-2 overflow-hidden">
      {Array.from({ length: 8 }, (_, index) => (
        <Skeleton key={index} className="h-9 w-24 shrink-0 rounded-full" />
      ))}
    </div>
  );
}
