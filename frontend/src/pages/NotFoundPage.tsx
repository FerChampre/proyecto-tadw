import { buttonClasses } from "../components/buttonClasses";
import { useDocumentTitle } from "../components/useDocumentTitle";
import { Link } from "react-router";
import { useMessages } from "../i18n/messages";
import { notFoundMessages } from "./NotFoundPage.messages";

/**
 * Cualquier ruta desconocida (spec §4, L8): "Página no encontrada", con un enlace al inicio que
 * conserva el idioma.
 */
export function NotFoundPage() {
  const t = useMessages(notFoundMessages);
  useDocumentTitle(t.title);
  return (
    <div className="flex max-w-xl flex-col items-start gap-4 py-12 sm:py-20">
      <h1 className="cartelera text-4xl sm:text-5xl">{t.title}</h1>
      <p className="max-w-prose text-lg text-humo">{t.message}</p>
      <Link to="/" className={buttonClasses({ variant: "primary", className: "mt-2" })}>
        {t.home}
      </Link>
    </div>
  );
}
