import { useId } from "react";
import { Link } from "react-router";
import type { AuditRecord } from "../../api/types";
import { Badge } from "../../components/Badge";
import { useFormat } from "../../i18n/format";
import { useMessages } from "../../i18n/messages";
import { useVocabulary } from "../../i18n/vocabulary";
import { formatAuditValue } from "../../lib/auditLabels";
import { isValidDocumentId } from "../../lib/auditParams";
import { auditMessages } from "./AuditPage.messages";

/** Columnas de la tabla del explorador (detalle + las 7 de la spec §11). */
const AUDIT_TABLE_COLUMNS = 8;

const actionDot: Record<string, string> = {
  normalized: "bg-humo",
  deleted: "bg-alerta",
  merged: "bg-marquesina",
  reassigned: "bg-marquesina",
  imputed: "bg-proyector",
};

const cell = "px-3 py-2";

export interface AuditRecordRowProps {
  record: AuditRecord;
  expanded: boolean;
  /** Fila alterna: va en `butaca` (spec del cambio §5.5). */
  striped?: boolean;
  onToggle: () => void;
}

/**
 * Si el registro eliminó la película: borrada, o copia fusionada en otra (`merged` sin
 * `field`; con `field`, es un campo completado en la que se conservó, que sigue existiendo).
 */
function removesMovie(record: AuditRecord): boolean {
  return record.action === "deleted" || (record.action === "merged" && record.field == null);
}

/**
 * Un registro del explorador (spec §11): fecha y hora local, categoría, acción, colección,
 * documento (enlaza a la ficha si es de `movies` y la película sigue existiendo), campo y
 * origen (el LLM con una etiqueta). Al expandirlo se ven "Antes" y "Después" lado a lado y,
 * en las imputaciones, la reseña que leyó el LLM y su justificación.
 */
export function AuditRecordRow({ record, expanded, striped = false, onToggle }: AuditRecordRowProps) {
  const detailId = useId();
  const t = useMessages(auditMessages);
  const { formatDateTime } = useFormat();
  const { categoryLabel, actionLabel, collectionLabel, sourceLabel } = useVocabulary();
  const date = formatDateTime(record.occurred_at);
  const isMovie = record.collection === "movies";
  const linksToMovie = isMovie && !removesMovie(record);

  return (
    <>
      <tr className={`transition-colors hover:bg-butaca-2 ${striped ? "bg-butaca" : ""}`}>
        <td className="w-12 py-1 pr-1 pl-2">
          <button
            type="button"
            aria-label={t.toggleDetail}
            aria-expanded={expanded}
            aria-controls={expanded ? detailId : undefined}
            onClick={onToggle}
            className="flex h-8 w-8 items-center justify-center rounded-md text-humo transition hover:bg-linea hover:text-pantalla"
          >
            <svg viewBox="0 0 20 20" aria-hidden="true" className={`h-4 w-4 transition-transform duration-200 ${expanded ? "rotate-90" : ""}`}>
              <path d="M7.5 4.5L13 10l-5.5 5.5" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          </button>
        </td>
        <td className={`${cell} whitespace-nowrap text-humo tabular-nums`}>
          {date ? <time dateTime={record.occurred_at}>{date}</time> : "—"}
        </td>
        <td className={`${cell} font-medium text-pantalla`} title={record.category}>
          {categoryLabel(record.category)}
        </td>
        <td className={`${cell} whitespace-nowrap`} title={record.action}>
          <span className="inline-flex items-center gap-1.5">
            <span aria-hidden="true" className={`h-1.5 w-1.5 shrink-0 rounded-full ${actionDot[record.action] ?? "bg-humo"}`} />
            {actionLabel(record.action)}
          </span>
        </td>
        <td className={`${cell} text-humo`}>{collectionLabel(record.collection)}</td>
        <td className={`${cell} text-xs tabular-nums`}>
          {linksToMovie ? (
            <Link
              to={`/movies/${encodeURIComponent(record.document_id)}`}
              className="text-humo underline-offset-2 hover:text-pantalla hover:underline"
              title={t.viewMovie}
            >
              {record.document_id}
            </Link>
          ) : (
            <span className="text-pantalla/80" title={isMovie ? t.movieRemoved : undefined}>
              {record.document_id}
            </span>
          )}
        </td>
        <td className={`${cell} text-xs text-humo`}>
          {record.field ?? (
            <span title={t.wholeDocument}>
              —
            </span>
          )}
        </td>
        <td className={cell}>
          {record.source === "llm" ? <Badge tone="ia">{sourceLabel(record.source)}</Badge> : <span className="text-humo">{sourceLabel(record.source)}</span>}
        </td>
      </tr>
      {expanded && (
        <tr id={detailId} className={striped ? "bg-butaca" : ""}>
          <td colSpan={AUDIT_TABLE_COLUMNS} className="px-3 pt-1 pb-4 sm:px-4">
            <AuditRecordDetail record={record} />
          </td>
        </tr>
      )}
    </>
  );
}

function AuditRecordDetail({ record }: { record: AuditRecord }) {
  const t = useMessages(auditMessages);
  const keptMovie =
    record.collection === "movies" && record.action === "merged" && record.field == null && typeof record.after === "string" && isValidDocumentId(record.after)
      ? record.after
      : null;

  return (
    <div className="flex flex-col gap-3 rounded-xl border border-linea bg-sala p-3 sm:p-4">
      {record.llm_input && (
        <figure className="rounded-lg border border-linea bg-butaca px-3 py-2.5">
          <figcaption className="text-xs font-semibold text-humo">{t.llmInput}</figcaption>
          <blockquote className="mt-1 max-h-48 overflow-auto text-sm leading-relaxed whitespace-pre-wrap break-words text-pantalla/90 [overflow-wrap:anywhere]">
            {record.llm_input}
          </blockquote>
        </figure>
      )}
      <div className="grid gap-3 md:grid-cols-2">
        <ValuePanel label={t.before} value={record.before} dot="bg-alerta" />
        <ValuePanel label={t.after} value={record.after} dot="bg-bien" />
      </div>
      {record.justification && (
        <figure className="rounded-lg border border-proyector/30 bg-proyector-suave/40 px-3 py-2.5">
          <figcaption className="text-xs font-semibold text-proyector">
            {record.source === "llm" ? t.justificationLlm : t.justification}
          </figcaption>
          <blockquote className="mt-1 text-sm leading-relaxed break-words text-pantalla/90 [overflow-wrap:anywhere]">{record.justification}</blockquote>
        </figure>
      )}
      {keptMovie && (
        <p className="text-sm text-humo">
          {t.keptMovieBefore}
          <Link to={`/movies/${keptMovie}`} className="text-xs text-humo underline-offset-2 hover:text-pantalla hover:underline">
            {keptMovie}
          </Link>
          {t.keptMovieAfter}
        </p>
      )}
      <p className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-humo">
        <span>
          {t.recordId} <span className="tabular-nums">{record.record_id}</span>
        </span>
        <span>
          {t.codes} <span>{record.category}</span> / <span>{record.action}</span>
        </span>
      </p>
    </div>
  );
}

function ValuePanel({ label, value, dot }: { label: string; value: unknown; dot: string }) {
  const labelId = useId();
  const missing = value === null || value === undefined;
  return (
    <div role="group" aria-labelledby={labelId} className="flex min-w-0 flex-col overflow-hidden rounded-lg border border-linea bg-butaca">
      <p id={labelId} className="flex items-center gap-2 border-b border-linea px-3 py-1.5 text-xs font-semibold text-humo">
        <span aria-hidden="true" className={`h-1.5 w-1.5 rounded-full ${dot}`} />
        {label}
      </p>
      <pre
        className={`max-h-72 overflow-auto px-3 py-2 font-mono text-xs leading-relaxed whitespace-pre-wrap break-words [overflow-wrap:anywhere] ${missing ? "text-humo" : "text-pantalla"}`}
      >
        {formatAuditValue(value)}
      </pre>
    </div>
  );
}
