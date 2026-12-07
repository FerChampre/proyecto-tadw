import { useEffect, useState } from "react";
import { Link, NavLink } from "react-router";
import { useMessages } from "../i18n/messages";
import { useActiveUser } from "../state/activeUser";
import { headerMessages } from "./Header.messages";
import { useChatDrawer } from "./headerContext";
import { HeaderSearch } from "./HeaderSearch";
import { ChatSparkIcon } from "./icons";
import { LanguageSwitch } from "./LanguageSwitch";
import { UserSelector } from "./UserSelector";

/** Nombre de la aplicación: no se traduce. */
const APP_NAME = "DCIC-Flix26";

/** La página está arriba de todo: con una destacada, el encabezado puede ser transparente. */
function useAtTop(threshold = 8): boolean {
  const [atTop, setAtTop] = useState(() => typeof window === "undefined" || window.scrollY < threshold);
  useEffect(() => {
    const update = () => setAtTop(window.scrollY < threshold);
    update();
    window.addEventListener("scroll", update, { passive: true });
    return () => window.removeEventListener("scroll", update);
  }, [threshold]);
  return atTop;
}

/**
 * Logo y nombre: el enlace se llama "DCIC-Flix26". La marca es un afiche en `marquesina` con
 * una franja de luz, y el nombre va en voz de cartelera.
 */
function Brand() {
  return (
    <Link to="/" className="flex shrink-0 items-center gap-2 rounded-md">
      <svg viewBox="0 0 20 28" aria-hidden="true" className="h-7 w-5">
        <rect width="20" height="28" rx="2" className="fill-marquesina" />
        <rect x="4" y="5" width="12" height="2.5" rx="1" className="fill-sala" />
        <rect x="4" y="10" width="12" height="13" rx="1" className="fill-sala/25" />
      </svg>
      <span className="cartelera text-[1.375rem] text-pantalla">{APP_NAME}</span>
    </Link>
  );
}

const navLinkClass = ({ isActive }: { isActive: boolean }) =>
  `relative flex h-10 items-center rounded-md px-3 text-sm font-medium transition-colors ${
    isActive
      ? "text-pantalla after:absolute after:inset-x-3 after:bottom-1 after:h-0.5 after:rounded-full after:bg-marquesina"
      : "text-humo hover:text-pantalla"
  }`;

/**
 * Encabezado de todas las pantallas (spec §4, §5.5): nombre (enlace a `/`), "Inicio", "Mis
 * reseñas" si hay usuario elegido (F6), búsqueda, idioma y usuario activo. No enlaza a `/audit`
 * (A1).
 *
 * Es fijo arriba (lo posiciona `Layout`). Mientras una pantalla pide el encabezado transparente
 * (`overlay`, la destacada y la ficha) y la página está arriba de todo, es transparente con un
 * degradado oscuro para que se lea; si no, es `sala` sólido.
 *
 * En pantallas chicas quedan el nombre, la lupa, el idioma y las iniciales: "Inicio" ya es el
 * nombre, y "Mis reseñas" pasa al panel del usuario.
 */
export function Header({ overlay = false }: { overlay?: boolean }) {
  const t = useMessages(headerMessages);
  const { userId } = useActiveUser();
  const { chatOpen, toggleChat } = useChatDrawer();
  const atTop = useAtTop();
  const transparent = overlay && atTop;
  const myReviews = userId ? `/users/${encodeURIComponent(userId)}` : null;

  return (
    <header data-transparent={transparent || undefined} className="relative h-header">
      <div aria-hidden="true" className={`absolute inset-0 bg-sala transition-opacity duration-200 ${transparent ? "opacity-0" : "opacity-100"}`} />
      <div aria-hidden="true" className={`absolute inset-0 bg-gradient-to-b from-sala/85 to-transparent transition-opacity duration-200 ${transparent ? "opacity-100" : "opacity-0"}`} />
      <div className="relative flex h-full items-center gap-2 px-gutter sm:gap-4">
        <Brand />
        <nav aria-label={t.nav} className="ml-2 hidden items-center md:flex">
          <NavLink to="/" end className={navLinkClass}>
            {t.home}
          </NavLink>
          {myReviews && (
            <NavLink to={myReviews} className={navLinkClass}>
              {t.myReviews}
            </NavLink>
          )}
        </nav>
        <div className="ml-auto flex items-center gap-1.5 sm:gap-3">
          <HeaderSearch />
          <button
            type="button"
            onClick={toggleChat}
            aria-expanded={chatOpen}
            aria-controls="chat-drawer"
            aria-label={t.assistant}
            className={`flex h-9 items-center gap-1.5 rounded-lg border px-2.5 text-sm font-medium transition-colors ${
              chatOpen
                ? "border-proyector bg-proyector text-sala"
                : "border-proyector/25 bg-proyector-suave text-proyector hover:bg-proyector/20"
            }`}
          >
            <ChatSparkIcon className="h-4 w-4 shrink-0" />
            <span className="max-sm:sr-only">{t.assistant}</span>
          </button>
          <LanguageSwitch />
          <UserSelector
            footer={
              myReviews && (
                <Link to={myReviews} className="rounded-md px-2 py-1 text-xs font-semibold text-humo transition-colors hover:bg-butaca-2 hover:text-pantalla md:hidden">
                  {t.myReviews}
                </Link>
              )
            }
          />
        </div>
      </div>
    </header>
  );
}
