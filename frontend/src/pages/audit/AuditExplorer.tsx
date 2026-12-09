import { useId, useState, type ReactNode } from "react";
import { useAuditRecords } from "../../api/queries";
import {
  AUDIT_ACTIONS,
  AUDIT_CATEGORIES,
  AUDIT_COLLECTIONS,
  AUDIT_SOURCES,
  type AuditAction,
  type AuditCategory,
  type AuditCollection,
  type AuditSource,
} from "../../api/types";
import { Button } from "../../components/Button";
import { EmptyState } from "../../components/EmptyState";
import { ErrorState, InlineError } from "../../components/ErrorState";
import { ChevronDownIcon } from "../../components/icons";
import { Pagination } from "../../components/Pagination";
import { RefreshButton } from "../../components/RefreshButton";
import { Section } from "../../components/Section";
import { Skeleton } from "../../components/Skeleton";
import { useConfig } from "../../config";
import { hasActiveFilters, normalizeDocumentId, type AuditParams, type AuditUrlState } from "../../lib/auditParams";
import { useFormat } from "../../i18n/format";
import { useLang } from "../../i18n/LangProvider";
import { useMessages } from "../../i18n/messages";
import { useVocabulary } from "../../i18n/vocabulary";
import { totalPages } from "../../lib/format";
import { AuditRecordRow } from "./AuditRecordRow";
import { auditErrorLine, auditErrorText } from "./auditErrors";
import { auditMessages } from "./AuditPage.messages";

const FIELD =
  "h-9 w-full min-w-0 rounded-lg border bg-butaca px-3 text-sm text-pantalla placeholder:text-humo transition-colors hover:border-humo focus:border-marquesina focus:outline-none";

/** Categorías agrupadas por colección (01 §3.4.1) y ordenadas por etiqueta. */
const MOVIE_CATEGORIES = AUDIT_CATEGORIES.slice(0, 8);
const REVIEW_CATEGORIES = AUDIT_CATEGORIES.slice(8);

export interface AuditExplorerProps {
  params: AuditParams;
  /** Cambia la URL. `scroll`: lleva la vista al principio del explorador (cambio de página). */
  onNavigate: (next: AuditUrlState, options?: { scroll?: boolean }) => void;
}

/**
 * Explorador de `/audit` (spec §11): filtros combinables en la URL, 20 registros por página, los
 * más recientes primero. No se actualiza solo (para que las filas no se muevan mientras se leen):
 * tiene "Actualizar". Con un `document_id` inválido muestra el error en el campo y no pide nada.
 */
export function AuditExplorer({ params, onNavigate }: AuditExplorerProps) {
  const { pageSizes } = useConfig();
  const lang = useLang();
  const t = useMessages(auditMessages);
  const { formatCount, locale } = useFormat();
  const { categoryLabel, actionLabel, collectionLabel, sourceLabel } = useVocabulary();
  const collator = new Intl.Collator(locale);
  const byLabel = (codes: readonly AuditCategory[]) => [...codes].sort((a, b) => collator.compare(categoryLabel(a), categoryLabel(b)));
  const documentInvalid = params.documentIdInput != null && params.documentId == null;
  const records = useAuditRecords(
    {
      category: params.category,
      action: params.action,
      collection: params.collection,
      source: params.source,
      documentId: params.documentId,
      page: params.page,
    },
    { enabled: !documentInvalid },
  );
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(() => new Set());
  const filtered = hasActiveFilters(params);

  const current: AuditUrlState = {
    category: params.category,
    action: params.action,
    collection: params.collection,
    source: params.source,
    documentIdInput: params.documentIdInput,
    page: params.page,
  };
  const setFilter = (patch: Partial<AuditUrlState>) => onNavigate({ ...current, ...patch, page: 1 });
  const goToPage = (page: number) => onNavigate({ ...current, page }, { scroll: true });
  const clearFilters = () =>
    onNavigate({ category: null, action: null, collection: null, source: null, documentIdInput: null, page: 1 });
  const toggle = (recordId: string) =>
    setExpanded((previous) => {
      const next = new Set(previous);
      if (!next.delete(recordId)) next.add(recordId);
      return next;
    });

  const data = documentInvalid ? undefined : records.data;
  const pages = data ? totalPages(data.total, pageSizes.audit) : 1;
  const from = data ? (data.page - 1) * data.page_size + 1 : 0;
  const to = data ? from + data.items.length - 1 : 0;
  const dimmed = records.isPlaceholderData;

  let body: ReactNode;
  if (documentInvalid) {
    body = <EmptyState title={t.documentInvalidTitle} message={t.documentInvalidMessage} />;
  } else if (records.isPending) {
    body = <TableSkeleton />;
  } else if (!data) {
    body = <ErrorState {...auditErrorText(records.error, lang)} onRetry={() => void records.refetch()} />;
  } else if (data.total === 0) {
    body = filtered ? (
      <EmptyState title={t.noMatchTitle} message={t.noMatchMessage} />
    ) : (
      <EmptyState title={t.emptyTitle} message={t.emptyMessage} />
    );
  } else if (data.items.length === 0) {
    body = (
      <EmptyState
        title={t.pageMissing}
        message={t.pageMissingMessage(pages, formatCount(pages) ?? String(pages))}
        action={
          <Button variant="primary" onClick={() => goToPage(1)}>
            {t.goToFirstPage}
          </Button>
        }
      />
    );
  } else {
    body = (
      <>
        {records.isError && (
          <InlineError>
            {t.explorerRefreshFailed} {auditErrorLine(records.error, lang)}
          </InlineError>
        )}
        <div className="relative overflow-x-auto rounded-xl border border-linea [scrollbar-width:thin]">
          <table
            aria-busy={dimmed || undefined}
            className={`w-full min-w-[60rem] border-collapse text-left text-sm transition-opacity duration-200 ${dimmed ? "opacity-50" : ""}`}
          >
            <caption className="sr-only">{t.tableCaption}</caption>
            <thead className="border-b border-linea bg-butaca-2 text-xs text-humo">
              <tr>
                <th scope="col" className="w-12 py-2.5 pl-2">
                  <span className="sr-only">{t.columnDetail}</span>
                </th>
                {[t.columnDateTime, t.columnCategory, t.columnAction, t.columnCollection, t.columnDocument, t.columnField, t.columnSource].map((name) => (
                  <th key={name} scope="col" className="px-3 py-2.5 font-semibold whitespace-nowrap">
                    {name}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {data.items.map((record, index) => (
                <AuditRecordRow
                  key={record.record_id}
                  record={record}
                  striped={index % 2 === 1}
                  expanded={expanded.has(record.record_id)}
                  onToggle={() => toggle(record.record_id)}
                />
              ))}
            </tbody>
          </table>
        </div>
        {pages > 1 && (
          <Pagination page={params.page} totalPages={pages} onPageChange={goToPage} disabled={dimmed} label={t.paginationLabel} />
        )}
      </>
    );
  }

  return (
    <Section
      title={t.explorerTitle}
      description={t.explorerDescription}
      action={<RefreshButton onRefresh={() => void records.refetch()} refreshing={records.isFetching && !dimmed} disabled={documentInvalid} />}
    >
      <div className="grid grid-cols-1 gap-3 rounded-xl border border-linea bg-butaca p-3 sm:grid-cols-2 lg:grid-cols-4 xl:grid-cols-[repeat(4,minmax(0,1fr))_minmax(0,1.6fr)]">
        <SelectFilter label={t.filterCategory} value={params.category} onChange={(value) => setFilter({ category: value as AuditCategory | null })}>
          <option value="">{t.filterCategoryAll}</option>
          <optgroup label={collectionLabel("movies")}>
            {byLabel(MOVIE_CATEGORIES).map((code) => (
              <option key={code} value={code}>
                {categoryLabel(code)}
              </option>
            ))}
          </optgroup>
          <optgroup label={collectionLabel("reviews")}>
            {byLabel(REVIEW_CATEGORIES).map((code) => (
              <option key={code} value={code}>
                {categoryLabel(code)}
              </option>
            ))}
          </optgroup>
        </SelectFilter>
        <SelectFilter label={t.filterAction} value={params.action} onChange={(value) => setFilter({ action: value as AuditAction | null })}>
          <option value="">{t.filterActionAll}</option>
          {AUDIT_ACTIONS.map((code) => (
            <option key={code} value={code}>
              {actionLabel(code)}
            </option>
          ))}
        </SelectFilter>
        <SelectFilter label={t.filterCollection} value={params.collection} onChange={(value) => setFilter({ collection: value as AuditCollection | null })}>
          <option value="">{t.filterCollectionAll}</option>
          {AUDIT_COLLECTIONS.map((code) => (
            <option key={code} value={code}>
              {collectionLabel(code)}
            </option>
          ))}
        </SelectFilter>
        <SelectFilter label={t.filterSource} value={params.source} onChange={(value) => setFilter({ source: value as AuditSource | null })}>
          <option value="">{t.filterSourceAll}</option>
          {AUDIT_SOURCES.map((code) => (
            <option key={code} value={code}>
              {sourceLabel(code)}
            </option>
          ))}
        </SelectFilter>
        <DocumentFilter value={params.documentIdInput} invalid={documentInvalid} onApply={(value) => setFilter({ documentIdInput: value })} />
      </div>

      <div className="flex min-h-8 flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <p aria-live="polite" className={`text-sm text-humo transition-opacity ${dimmed ? "opacity-50" : ""}`}>
          {data && data.items.length > 0 && (
            <>
              {t.showing(formatCount(from) ?? String(from), formatCount(to) ?? String(to))}{" "}
              <strong className="font-semibold text-pantalla">{t.records(data.total, formatCount(data.total) ?? String(data.total))}</strong>
            </>
          )}
        </p>
        {filtered && (
          <Button size="sm" variant="ghost" onClick={clearFilters}>
            <span aria-hidden="true">✕</span>
            {t.clearFilters}
          </Button>
        )}
      </div>

      {body}
    </Section>
  );
}

function SelectFilter({
  label,
  value,
  onChange,
  children,
}: {
  label: string;
  value: string | null;
  onChange: (value: string | null) => void;
  children: ReactNode;
}) {
  const id = useId();
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <label htmlFor={id} className="text-xs font-semibold text-humo">
        {label}
      </label>
      <div className="relative">
        <select
          id={id}
          value={value ?? ""}
          onChange={(event) => onChange(event.target.value || null)}
          className={`${FIELD} cursor-pointer appearance-none pr-9 ${value ? "border-marquesina/60" : "border-linea"}`}
        >
          {children}
        </select>
        <span className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-humo">
          <ChevronDownIcon />
        </span>
      </div>
    </div>
  );
}

/**
 * Filtro por `document_id`: se aplica con Enter o "Filtrar", en minúsculas. Si no tiene 24
 * caracteres hexadecimales, el error se ve en el campo y el explorador no pide nada (A6). El
 * texto se vuelve a tomar de la URL cuando cambia (atrás/adelante, "Limpiar filtros").
 */
function DocumentFilter({ value, invalid, onApply }: { value: string | null; invalid: boolean; onApply: (value: string | null) => void }) {
  const id = useId();
  const t = useMessages(auditMessages);
  const errorId = `${id}-error`;
  const [draft, setDraft] = useState(value ?? "");
  const [syncedValue, setSyncedValue] = useState(value);
  if (syncedValue !== value) {
    setSyncedValue(value);
    setDraft(value ?? "");
  }

  return (
    <form
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        onApply(normalizeDocumentId(draft));
      }}
      className="flex min-w-0 flex-col gap-1.5 sm:col-span-2 lg:col-span-4 xl:col-span-1"
    >
      <label htmlFor={id} className="text-xs font-semibold text-humo">
        {t.filterDocument}
      </label>
      <div className="flex gap-2">
        <div className="relative min-w-0 flex-1">
          <input
            id={id}
            type="text"
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
            placeholder={t.documentPlaceholder}
            spellCheck={false}
            autoComplete="off"
            aria-invalid={invalid || undefined}
            aria-describedby={invalid ? errorId : undefined}
            className={`${FIELD} tabular-nums ${value ? "pr-9" : ""} ${invalid ? "border-alerta focus:border-alerta" : value ? "border-marquesina/60" : "border-linea"}`}
          />
          {value && (
            <button
              type="button"
              onClick={() => onApply(null)}
              aria-label={t.documentClear}
              title={t.documentClear}
              className="absolute top-1/2 right-1.5 flex h-7 w-7 -translate-y-1/2 items-center justify-center rounded-md text-humo transition hover:bg-butaca-2 hover:text-pantalla"
            >
              <span aria-hidden="true">✕</span>
            </button>
          )}
        </div>
        <Button type="submit">{t.documentApply}</Button>
      </div>
      {invalid && (
        <p id={errorId} className="text-xs text-alerta">
          {t.documentError}
        </p>
      )}
    </form>
  );
}

function TableSkeleton() {
  return (
    <div aria-hidden="true" className="flex flex-col gap-0 overflow-hidden rounded-xl border border-linea">
      <div className="h-9 border-b border-linea bg-butaca-2" />
      {Array.from({ length: 6 }, (_, index) => (
        <div key={index} className="flex items-center gap-4 border-b border-linea px-4 py-2.5 last:border-b-0">
          <Skeleton className="h-4 w-4" />
          <Skeleton className="h-3 w-32" />
          <Skeleton className="h-3 w-28" />
          <Skeleton className="h-3 w-20" />
          <Skeleton className="h-3 w-44 max-sm:hidden" />
          <Skeleton className="ml-auto h-3 w-12" />
        </div>
      ))}
    </div>
  );
}
