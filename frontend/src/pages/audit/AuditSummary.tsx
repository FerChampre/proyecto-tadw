import { useMemo, type ReactNode } from "react";
import { useAuditLlmTotal, useAuditSummary } from "../../api/queries";
import { AUDIT_ACTIONS, AUDIT_CATEGORIES, type AuditAction, type AuditCategory, type AuditSummaryRow } from "../../api/types";
import { Badge } from "../../components/Badge";
import { EmptyState } from "../../components/EmptyState";
import { ErrorState, InlineError } from "../../components/ErrorState";
import { RefreshButton } from "../../components/RefreshButton";
import { Section } from "../../components/Section";
import { Skeleton } from "../../components/Skeleton";
import { useFormat } from "../../i18n/format";
import { useLang } from "../../i18n/LangProvider";
import { useMessages } from "../../i18n/messages";
import { summaryRowLabel, useVocabulary } from "../../i18n/vocabulary";
import { sortSummaryRows } from "../../lib/auditLabels";
import { useSystemStatus } from "../../state/status";
import { auditErrorLine, auditErrorText } from "./auditErrors";
import { auditMessages } from "./AuditPage.messages";

function isKnownPair(row: AuditSummaryRow): row is AuditSummaryRow & { category: AuditCategory; action: AuditAction } {
  return (AUDIT_CATEGORIES as readonly string[]).includes(row.category) && (AUDIT_ACTIONS as readonly string[]).includes(row.action);
}

export interface AuditSummaryProps {
  /** Filtros actuales del explorador, para marcar la fila elegida. */
  activeCategory: string | null;
  activeAction: string | null;
  /** Clic en una fila: el explorador pasa a filtrar por esa categoría y acción (A4). */
  onSelectRow: (category: AuditCategory, action: AuditAction) => void;
}

/**
 * Resumen de `/audit` (spec §11): total de registros, fecha y hora del último, cuántos ítems
 * resolvió el LLM y una fila por `(category, action)` con una barra proporcional. Se actualiza
 * solo cada `auditRefreshMs` mientras el estado no es `indexed` (F12, A7) y tiene "Actualizar".
 */
export function AuditSummary({ activeCategory, activeAction, onSelectRow }: AuditSummaryProps) {
  const lang = useLang();
  const t = useMessages(auditMessages);
  const { formatCount, formatDateTime } = useFormat();
  const summary = useAuditSummary();
  const llmTotal = useAuditLlmTotal();
  const { known, state } = useSystemStatus();
  const live = known && state !== "indexed";
  const refreshing = summary.isFetching || llmTotal.isFetching;
  const refresh = () => {
    void summary.refetch();
    void llmTotal.refetch();
  };

  const data = summary.data;
  return (
    <Section
      title={t.summaryTitle}
      description={
        live ? (
          <span className="inline-flex items-center gap-2">
            <span aria-hidden="true" className="relative flex h-2 w-2">
              <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-bien opacity-60" />
              <span className="relative inline-flex h-2 w-2 rounded-full bg-bien" />
            </span>
            {t.summaryLive}
          </span>
        ) : (
          t.summaryIdle
        )
      }
      action={<RefreshButton onRefresh={refresh} refreshing={refreshing} />}
    >
      {summary.isPending ? (
        <SummarySkeleton />
      ) : !data ? (
        <ErrorState {...auditErrorText(summary.error, lang)} onRetry={refresh} />
      ) : (
        <>
          {summary.isError && (
            <InlineError>
              {t.summaryRefreshFailed} {auditErrorLine(summary.error, lang)}
            </InlineError>
          )}
          <dl className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <StatCard label={t.statRecords} value={formatCount(data.total_records)} hint={t.statRecordsHint} />
            <StatCard
              label={t.statLast}
              compact
              value={
                data.last_record_at ? <time dateTime={data.last_record_at}>{formatDateTime(data.last_record_at) ?? "—"}</time> : "—"
              }
              hint={data.last_record_at ? t.statLastHint : t.statLastNone}
            />
            <StatCard
              label={t.statLlm}
              accent
              value={
                llmTotal.data != null ? formatCount(llmTotal.data) : llmTotal.isPending ? <Skeleton className="mt-1 h-8 w-16" /> : "—"
              }
              hint={t.statLlmHint}
            />
          </dl>
          <Breakdown
            rows={data.by_category}
            total={data.total_records}
            activeCategory={activeCategory}
            activeAction={activeAction}
            onSelectRow={onSelectRow}
          />
        </>
      )}
    </Section>
  );
}

function StatCard({ label, value, hint, compact = false, accent = false }: { label: string; value: ReactNode; hint: string; compact?: boolean; accent?: boolean }) {
  return (
    <div className={`rounded-xl border bg-butaca p-4 sm:p-5 ${accent ? "border-proyector/40" : "border-linea"}`}>
      <dt className={`text-xs font-semibold ${accent ? "text-proyector" : "text-humo"}`}>{label}</dt>
      <dd className={`mt-2 font-bold tracking-tight text-pantalla tabular-nums ${compact ? "text-lg sm:text-xl" : "text-3xl"}`}>{value}</dd>
      <dd className="mt-1 text-xs text-humo">{hint}</dd>
    </div>
  );
}

function Breakdown({
  rows,
  total,
  activeCategory,
  activeAction,
  onSelectRow,
}: {
  rows: AuditSummaryRow[];
  total: number;
  activeCategory: string | null;
  activeAction: string | null;
  onSelectRow: AuditSummaryProps["onSelectRow"];
}) {
  const lang = useLang();
  const t = useMessages(auditMessages);
  const sorted = sortSummaryRows(rows, lang);
  const max = Math.max(1, ...sorted.map((row) => row.count));
  const denominator = total > 0 ? total : sorted.reduce((sum, row) => sum + row.count, 0);

  return (
    <div className="rounded-xl border border-linea bg-butaca p-3 sm:p-4">
      <div className="flex items-baseline justify-between gap-4 px-2 pb-2">
        <h3 className="text-sm font-semibold text-pantalla">{t.breakdownTitle}</h3>
        {sorted.length > 0 && (
          <span aria-hidden="true" className="text-xs font-semibold text-humo">
            {t.breakdownColumn}
          </span>
        )}
      </div>
      {sorted.length === 0 ? (
        <EmptyState title={t.emptyTitle} message={t.emptyMessage} />
      ) : (
        <>
          <ul aria-label={t.breakdownLabel} className="flex flex-col gap-0.5">
            {sorted.map((row) => (
              <li key={`${row.category}\u0000${row.action}`}>
                <BreakdownRow
                  row={row}
                  widthPct={(row.count / max) * 100}
                  share={denominator > 0 ? row.count / denominator : 0}
                  active={row.category === activeCategory && row.action === activeAction}
                  onSelect={isKnownPair(row) ? () => onSelectRow(row.category, row.action) : undefined}
                />
              </li>
            ))}
          </ul>
          <p className="mt-3 px-2 text-xs leading-relaxed text-humo">{t.breakdownNote}</p>
        </>
      )}
    </div>
  );
}

function BreakdownRow({
  row,
  widthPct,
  share,
  active,
  onSelect,
}: {
  row: AuditSummaryRow;
  widthPct: number;
  share: number;
  active: boolean;
  onSelect?: () => void;
}) {
  const lang = useLang();
  const t = useMessages(auditMessages);
  const { formatCount, locale } = useFormat();
  const { sourceLabel, categoryLabel, actionLabel } = useVocabulary();
  const percentFormat = useMemo(() => new Intl.NumberFormat(locale, { style: "percent", maximumFractionDigits: 1 }), [locale]);
  const label = summaryRowLabel(row.category, row.action, lang);
  const llm = row.action === "imputed";
  const content = (
    <>
      <span className="flex items-start justify-between gap-3">
        {/* Categoría y acción son dos datos: cada uno en su elemento, diferenciados por color (spec §5.4). */}
        <span className="flex min-w-0 flex-col gap-x-3 gap-y-0.5 sm:flex-row sm:flex-wrap sm:items-baseline">
          <span className="text-sm font-medium break-words text-pantalla [overflow-wrap:anywhere]">{categoryLabel(row.category)}</span>
          <span className="inline-flex items-center gap-2 text-sm text-humo">
            {actionLabel(row.action)}
            {llm && <Badge tone="ia">{sourceLabel("llm")}</Badge>}
          </span>
        </span>
        <span className="shrink-0 text-sm tabular-nums">
          <span className="font-semibold text-pantalla">{formatCount(row.count)}</span>
          <span className="ml-2 inline-block w-12 text-right text-xs text-humo">{percentFormat.format(share)}</span>
        </span>
      </span>
      <span aria-hidden="true" className="mt-2 block h-1.5 overflow-hidden rounded-full bg-butaca-2">
        <span
          className={`block h-full rounded-full transition-[width] duration-500 ${active ? "bg-marquesina" : "bg-humo"}`}
          style={{ width: `${Math.max(widthPct, row.count > 0 ? 1 : 0)}%` }}
        />
      </span>
    </>
  );

  if (!onSelect) {
    return (
      <div className="block rounded-lg px-2 py-2" title={t.unknownCode}>
        {content}
      </div>
    );
  }
  return (
    <button
      type="button"
      aria-pressed={active}
      aria-label={`${label}: ${t.records(row.count, formatCount(row.count) ?? String(row.count))}`}
      onClick={onSelect}
      className={`block w-full cursor-pointer rounded-lg px-2 py-2 text-left transition-colors hover:bg-butaca-2 ${
        active ? "bg-butaca-2 ring-1 ring-marquesina/50" : ""
      }`}
    >
      {content}
    </button>
  );
}

function SummarySkeleton() {
  return (
    <div aria-hidden="true" className="flex flex-col gap-3">
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        {[0, 1, 2].map((index) => (
          <div key={index} className="flex flex-col gap-3 rounded-xl border border-linea bg-butaca p-5">
            <Skeleton className="h-3 w-24" />
            <Skeleton className="h-8 w-20" />
          </div>
        ))}
      </div>
      <div className="flex flex-col gap-4 rounded-xl border border-linea bg-butaca p-5">
        {[0, 1, 2, 3, 4].map((index) => (
          <div key={index} className="flex flex-col gap-2">
            <Skeleton className="h-3 w-48" />
            <Skeleton className="h-1.5 w-full" />
          </div>
        ))}
      </div>
    </div>
  );
}
