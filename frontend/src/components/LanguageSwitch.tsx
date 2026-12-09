import type { Lang } from "../i18n/lang";
import { useLang, useSetLang } from "../i18n/LangProvider";
import { useMessages } from "../i18n/messages";
import { languageSwitchMessages } from "./LanguageSwitch.messages";

/**
 * Selector de idioma del encabezado (spec §3.2): un grupo "Idioma" con dos botones, cada uno con
 * su idioma en su propio idioma ("English", "Español"; en pantallas chicas, "EN" y "ES") y el
 * actual marcado con `aria-pressed`.
 *
 * Cambiar de idioma no navega: escribe la cookie `lang` y la interfaz cambia en el lugar, así se
 * conservan la URL, la posición en la página, la página de reseñas y lo escrito. No agrega una
 * entrada al historial.
 */
export function LanguageSwitch({ className = "" }: { className?: string }) {
  const t = useMessages(languageSwitchMessages);
  const lang = useLang();
  const setLang = useSetLang();
  const options: Array<{ lang: Lang; name: string; code: string }> = [
    { lang: "en", name: t.english, code: t.englishCode },
    { lang: "es", name: t.spanish, code: t.spanishCode },
  ];

  return (
    <div role="group" aria-label={t.label} className={`flex items-center rounded-lg bg-butaca/80 p-0.5 ${className}`}>
      {options.map((option) => {
        const current = option.lang === lang;
        return (
          <button
            key={option.lang}
            type="button"
            lang={option.lang}
            aria-pressed={current}
            onClick={() => setLang(option.lang)}
            className={`flex h-8 items-center rounded-md px-2.5 text-sm font-semibold transition-colors ${
              current ? "bg-butaca-2 text-marquesina" : "text-humo hover:text-pantalla"
            }`}
          >
            {/* El nombre se anuncia en su idioma; el código es su versión corta para pantallas chicas. */}
            <span className="max-xl:sr-only">{option.name}</span>
            <span aria-hidden="true" className="xl:hidden">
              {option.code}
            </span>
          </button>
        );
      })}
    </div>
  );
}
