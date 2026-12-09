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

/** Idiomas principales de un `Content-Language` (`"es-AR, en"` → `["es", "en"]`), en minúsculas. */
function contentLanguages(header: string | null | undefined): string[] {
  return (header ?? "")
    .split(",")
    .map((tag) => tag.trim().toLowerCase().split("-")[0])
    .filter((tag) => tag !== "");
}

/**
 * Aviso del idioma del contenido (spec §19.3, F27). Solo con la interfaz en español:
 * - `Content-Language: es` → "Traducido con IA", con el color de la IA.
 * - `es` y otro idioma (`es, en`: el backend tradujo una parte, 05 §1.1) → "Traducido con IA" y
 *   "Algunos textos se muestran en inglés…".
 * - encabezado ausente o sin `es` → "Se muestra en inglés…". No es un error.
 * Con la interfaz en inglés no muestra nada.
 */
export function ContentLanguageNotice({ contentLanguage, pending = false, className = "" }: ContentLanguageNoticeProps) {
  const lang = useLang();
  const t = useMessages(contentLanguageMessages);
  if (lang !== "es" || pending) return null;

  const languages = contentLanguages(contentLanguage);
  const hasSpanish = languages.includes("es");
  if (hasSpanish && languages.every((tag) => tag === "es")) {
    return (
      <Badge tone="ia" className={className}>
        {t.translated}
      </Badge>
    );
  }
  if (hasSpanish) {
    return (
      <div className={`flex flex-wrap items-center gap-x-2 gap-y-1 ${className}`}>
        <Badge tone="ia">{t.translated}</Badge>
        <p className="text-sm text-humo">{t.partial}</p>
      </div>
    );
  }
  return <p className={`text-sm text-humo ${className}`}>{t.untranslated}</p>;
}
