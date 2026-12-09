import { useCallback, useMemo, useRef } from "react";
import { useSearchParams } from "react-router";
import { useNavigate } from "react-router";
import type { AuditAction, AuditCategory } from "../../api/types";
import { prefersReducedMotion } from "../../components/focusSection";
import { useDocumentTitle } from "../../components/useDocumentTitle";
import { useMessages } from "../../i18n/messages";
import { auditSearchParams, parseAuditParams, type AuditUrlState } from "../../lib/auditParams";
import { AuditExplorer } from "./AuditExplorer";
import { auditMessages } from "./AuditPage.messages";
import { AuditSummary } from "./AuditSummary";

/**
 * Auditoría de la curación (spec §11, RF-FE-08). Ruta accesible solo por URL directa: ninguna
 * pantalla la enlaza (A1), y lleva `<meta name="robots" content="noindex">`, que React 19 lleva
 * al `<head>`. Arriba, el resumen; abajo, el explorador, con sus filtros en la URL.
 */
export function AuditPage() {
  const t = useMessages(auditMessages);
  useDocumentTitle(t.documentTitle);
  const [searchParams] = useSearchParams();
  const routerNavigate = useNavigate();
  const params = useMemo(() => parseAuditParams(searchParams), [searchParams]);
  const explorerRef = useRef<HTMLDivElement>(null);

  const scrollToExplorer = useCallback(() => {
    explorerRef.current?.scrollIntoView({ behavior: prefersReducedMotion() ? "auto" : "smooth", block: "start" });
  }, []);

  // La URL se arma con los valores ya leídos (nunca copiando la query) y sin volver arriba de todo.
  const navigate = useCallback(
    (next: AuditUrlState, options: { scroll?: boolean } = {}) => {
      const search = auditSearchParams(next).toString();
      routerNavigate({ search: search ? `?${search}` : "" }, { preventScrollReset: true });
      if (options.scroll) scrollToExplorer();
    },
    [routerNavigate, scrollToExplorer],
  );

  const selectRow = useCallback(
    (category: AuditCategory, action: AuditAction) =>
      navigate({ category, action, collection: null, source: null, documentIdInput: null, page: 1 }, { scroll: true }),
    [navigate],
  );

  return (
    <>
      <meta name="robots" content="noindex" />
      <div className="flex flex-col gap-10">
        <div className="flex flex-col gap-2">
          <h1 className="cartelera text-3xl sm:text-4xl">{t.title}</h1>
          <p className="max-w-3xl text-sm leading-relaxed text-humo sm:text-base">{t.intro}</p>
        </div>
        <AuditSummary activeCategory={params.category} activeAction={params.action} onSelectRow={selectRow} />
        <div ref={explorerRef} className="scroll-mt-24">
          <AuditExplorer params={params} onNavigate={navigate} />
        </div>
      </div>
    </>
  );
}
