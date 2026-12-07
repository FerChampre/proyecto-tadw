import { useLayoutEffect, useRef } from "react";
import { Outlet, ScrollRestoration } from "react-router";
import { useMessages } from "../i18n/messages";
import { ToastViewport } from "../state/toasts";
import { ChatDrawer } from "./ChatDrawer";
import { Header } from "./Header";
import { HeaderProvider, useHeaderOverlayRequested } from "./headerContext";
import { layoutMessages } from "./Layout.messages";
import { StatusBanner } from "./StatusBanner";

/**
 * Contenedor de todas las pantallas (plan §4 de la base, §5 del cambio): encabezado y banda de
 * estado (fijos arriba), contenido, pie y avisos.
 *
 * - El encabezado y la banda forman el "marco" fijo. Su alto se mide y queda en la variable CSS
 *   `--chrome-h`, que usan el contenido (para empezar debajo), el `Billboard` y el
 *   `scroll-padding-top` de `index.css` (para que lo que se enfoca no quede tapado).
 * - Con una destacada o la cabecera de una ficha (`useHeaderOverlay`), el contenido empieza
 *   arriba de todo y el `Billboard` queda debajo del encabezado transparente.
 * - Márgenes laterales `clamp(16px, 4vw, 64px)` (`px-gutter`), contenido alineado a la izquierda.
 */
export function Layout() {
  return (
    <HeaderProvider>
      <Frame />
    </HeaderProvider>
  );
}

function Frame() {
  const t = useMessages(layoutMessages);
  const overlay = useHeaderOverlayRequested();
  const chromeRef = useChromeHeight();

  return (
    <div className="flex min-h-dvh flex-col">
      <a
        href="#contenido"
        className="sr-only z-50 rounded-lg bg-marquesina px-4 py-2 font-semibold text-sala focus:not-sr-only focus:fixed focus:top-3 focus:left-3"
      >
        {t.skipToContent}
      </a>
      <div ref={chromeRef} className="fixed inset-x-0 top-0 z-40">
        <Header overlay={overlay} />
        <StatusBanner />
      </div>
      <main
        id="contenido"
        tabIndex={-1}
        className={`flex w-full flex-1 flex-col px-gutter pb-16 focus:outline-none ${overlay ? "" : "pt-[calc(var(--chrome-h,4rem)+2rem)]"}`}
      >
        <Outlet />
      </main>
      <Footer projectText={t.footerProject} note={t.footerNote} />
      <ChatDrawer />
      <ToastViewport />
      <ScrollRestoration />
    </div>
  );
}

/** Mide el marco fijo y guarda su alto en `--chrome-h` (en el `<html>`, así lo ve `scroll-padding`). */
function useChromeHeight() {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) return;
    const root = document.documentElement;
    const update = () => {
      const height = element.offsetHeight;
      // jsdom no calcula el diseño: sin medida, queda el valor por defecto del CSS.
      if (height > 0) root.style.setProperty("--chrome-h", `${height}px`);
    };
    update();
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(update);
    observer?.observe(element);
    return () => {
      observer?.disconnect();
      root.style.removeProperty("--chrome-h");
    };
  }, []);
  return ref;
}

/** Nombre de la aplicación: no se traduce. */
const APP_NAME = "DCIC-Flix26";

function Footer({ projectText, note }: { projectText: string; note: string }) {
  return (
    <footer className="border-t border-linea px-gutter py-8">
      <div className="flex flex-col gap-1 text-sm text-humo sm:flex-row sm:items-baseline sm:gap-6">
        <p className="cartelera text-base text-pantalla">{APP_NAME}</p>
        <p>{projectText}</p>
        <p className="sm:ml-auto">{note}</p>
      </div>
    </footer>
  );
}
