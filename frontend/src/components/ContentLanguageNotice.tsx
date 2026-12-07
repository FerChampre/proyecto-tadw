import { useLang } from "../i18n/LangProvider";
import { useMessages } from "../i18n/messages";
import { Badge } from "./Badge";
import { contentLanguageMessages } from "./ContentLanguageNotice.messages";

export interface ContentLanguageNoticeProps {
  /** `contentLanguage` de la respuesta (`getMovie`, `getMovieReviews`, `getUserReviews`): el encabezado `Content-Language`, o `null`. */
  contentLanguage: string | null | undefined;
  /**
   * `true` mientras se ve el contenido del idioma anterior (`isPlaceholderData`) o todavía no hay
   * datos: no se muestra nada, para no anunciar el idioma de algo que está por cambiar.
   */
  pending?: boolean;
  className?: string;
}

/**
 * Aviso del idioma del contenido (spec del cambio §4.3, F27). Solo con la interfaz en español:
 * - `Content-Language: es` → "Traducido con IA", con el color de la IA.
 * - encabezado ausente o distinto de `es` → "Se muestra en inglés…". No es un error.
 * Con la interfaz en inglés no muestra nada.
 */
export function ContentLanguageNotice({ contentLanguage, pending = false, className = "" }: ContentLanguageNoticeProps) {
  const lang = useLang();
  const t = useMessages(contentLanguageMessages);
  if (lang !== "es" || pending) return null;

  const primary = contentLanguage?.split(",")[0]?.trim().toLowerCase() ?? "";
  if (primary === "es" || primary.startsWith("es-")) {
    return (
      <Badge tone="ia" className={className}>
        {t.translated}
      </Badge>
    );
  }
  return <p className={`text-sm text-humo ${className}`}>{t.untranslated}</p>;
}
