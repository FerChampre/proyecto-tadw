import { isApiError } from "../../api/client";
import type { Lang } from "../../i18n/lang";
import { errorMessage, errorMessages } from "../../i18n/vocabulary";
import { resolveMessages } from "../../i18n/messages";

/** Título y texto del error de una sección de `/audit`; nunca el `message` del backend (F9). */
export function auditErrorText(error: unknown, lang: Lang): { title?: string; message: string } {
  if (isApiError(error) && error.code === "dependency_unavailable") {
    // `503`, red caída o respuesta que no es JSON en `/api/audit/*` (spec §11, A9).
    const t = resolveMessages(errorMessages, lang);
    return { title: t.auditUnavailable, message: t.tryAgainSoon };
  }
  return { message: errorMessage(error, lang) };
}

/** Texto del error en una sola línea (aviso de una actualización que falló, con datos ya visibles). */
export function auditErrorLine(error: unknown, lang: Lang): string {
  const { title, message } = auditErrorText(error, lang);
  return title ? `${title}. ${message}` : message;
}
