import { Link } from "react-router";
import { useMessages } from "../i18n/messages";
import { buttonClasses } from "./buttonClasses";
import { ErrorState } from "./ErrorState";
import { routeErrorMessages } from "./RouteError.messages";

/** Error inesperado al renderizar una ruta (`errorElement` del router). */
export function RouteError() {
  const t = useMessages(routeErrorMessages);
  return (
    <main className="flex min-h-dvh items-center px-gutter">
      <ErrorState
        className="w-full max-w-xl"
        title={t.title}
        message={t.message}
        onRetry={() => window.location.reload()}
        retryLabel={t.reload}
        action={
          <Link to="/" className={buttonClasses({ variant: "primary" })}>
            {t.home}
          </Link>
        }
      />
    </main>
  );
}
