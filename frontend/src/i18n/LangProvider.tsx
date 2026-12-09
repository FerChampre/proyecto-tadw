import { createContext, useContext, useEffect, useMemo, useSyncExternalStore, type ReactNode } from "react";
import { LANG_CHANGE_EVENT, readLangCookie, writeLangCookie, type Lang } from "./lang";

/**
 * Idioma actual de la interfaz (spec §3.1, plan §4.2): sale de la cookie `lang`. No depende del
 * router. Se vuelve a leer cuando el selector la escribe (evento propio) y cuando la pestaña
 * recupera el foco o se hace visible, así todas las pestañas comparten el idioma (L16).
 */

interface LangContextValue {
  lang: Lang;
  setLang: (lang: Lang) => void;
}

const LangContext = createContext<LangContextValue | null>(null);

function subscribe(onChange: () => void): () => void {
  window.addEventListener(LANG_CHANGE_EVENT, onChange);
  window.addEventListener("focus", onChange);
  document.addEventListener("visibilitychange", onChange);
  return () => {
    window.removeEventListener(LANG_CHANGE_EVENT, onChange);
    window.removeEventListener("focus", onChange);
    document.removeEventListener("visibilitychange", onChange);
  };
}

export function LangProvider({ children }: { children: ReactNode }) {
  const lang = useSyncExternalStore(subscribe, readLangCookie, () => "en" as Lang);

  // `<html lang>` vale `en` o `es` (spec §3.1, L1, L2).
  useEffect(() => {
    document.documentElement.lang = lang;
  }, [lang]);

  const value = useMemo(() => ({ lang, setLang: writeLangCookie }), [lang]);
  return <LangContext.Provider value={value}>{children}</LangContext.Provider>;
}

function useLangContext(): LangContextValue {
  const value = useContext(LangContext);
  if (!value) throw new Error("useLang necesita <LangProvider>");
  return value;
}

/** Idioma de la interfaz: `"es"` con la cookie `lang=es`; si no, `"en"`. */
// oxlint-disable-next-line react/only-export-components
export function useLang(): Lang {
  return useLangContext().lang;
}

/** Función estable que cambia el idioma: escribe la cookie y no navega (spec §3.2). */
// oxlint-disable-next-line react/only-export-components
export function useSetLang(): (lang: Lang) => void {
  return useLangContext().setLang;
}

/**
 * Función estable que devuelve el idioma vigente al llamarla (lee la cookie en ese momento). Para
 * los `queryFn` de las consultas que no llevan el idioma en su clave (estado, usuarios,
 * auditoría): cambiar de idioma no las reinicia, pero sus pedidos siguientes salen con el idioma
 * nuevo (plan §4.5, L9).
 */
// oxlint-disable-next-line react/only-export-components
export function useGetLang(): () => Lang {
  return readLangCookie;
}
