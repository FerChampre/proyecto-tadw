import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode, type Ref } from "react";
import { createPortal } from "react-dom";
import { useMessages } from "../i18n/messages";
import { prefersReducedMotion } from "./focusSection";
import { ChevronLeftIcon, ChevronRightIcon } from "./icons";
import { rowMessages } from "./Row.messages";
import { useSectionControls } from "./Section";
import { MovieCardSkeleton } from "./Skeleton";

/** Ancho de una tarjeta en una fila: se ven unas 2,3 en un teléfono y la última queda cortada. */
const CARD_ITEM = "w-36 sm:w-40 lg:w-44 2xl:w-48";
/**
 * La lista sale hasta los bordes de la pantalla (se corta en el borde derecho, spec §5.5) y su
 * primer elemento queda alineado con el resto del contenido (`px-gutter`, `scroll-px-gutter`).
 * `relative` contiene a los descendientes con posición absoluta (como `sr-only`), que si no
 * escapan del desplazamiento y ensanchan la página. El relleno de arriba y abajo deja ver el
 * anillo del foco, que el desplazamiento recortaría.
 */
const LIST =
  "relative -mx-gutter flex snap-x snap-mandatory scroll-px-gutter overflow-x-auto overscroll-x-contain px-gutter pt-1 pb-3 scrollbar-none";
/** Espacio entre elementos por defecto: el de las tarjetas. */
const CARD_GAP = "gap-4 sm:gap-5";

/** Cuánto desplaza cada flecha: un ancho visible, menos un poco para no perder el contexto. */
const PAGE_FRACTION = 0.9;

export interface RowProps<T> {
  items: readonly T[];
  getKey: (item: T) => string;
  renderItem: (item: T, index: number) => ReactNode;
  /** Nombre accesible de la lista (por ejemplo, "Películas similares"). */
  label: string;
  /** Clases de cada elemento; por defecto, el ancho de una tarjeta de película. */
  itemClassName?: string;
  /** Espacio entre elementos; por defecto, el de las tarjetas de película. */
  gapClassName?: string;
}

/**
 * Fila horizontal (spec §5.5, V6). Es una lista que se recorre con el teclado (el tabulador pasa
 * por cada elemento) y, en pantallas táctiles, se desliza. Con un mouse hay flechas, que son
 * botones reales y desplazan un ancho visible; la de cada lado se oculta si no hay más para ver.
 * Dentro de una `Section`, las flechas van a la derecha de su título; si no, arriba de la lista.
 * Con `prefers-reduced-motion`, el desplazamiento no se anima (V9).
 */
export function Row<T>({ items, getKey, renderItem, label, itemClassName = CARD_ITEM, gapClassName = CARD_GAP }: RowProps<T>) {
  const t = useMessages(rowMessages);
  const listRef = useRef<HTMLUListElement>(null);
  const prevRef = useRef<HTMLButtonElement>(null);
  const nextRef = useRef<HTMLButtonElement>(null);
  const [edges, setEdges] = useState({ canPrev: false, canNext: false });
  const slot = useSectionControls();

  const measure = useCallback(() => {
    const list = listRef.current;
    if (!list) return;
    const canPrev = list.scrollLeft > 1;
    const canNext = list.scrollLeft + list.clientWidth < list.scrollWidth - 1;
    setEdges((current) => (current.canPrev === canPrev && current.canNext === canNext ? current : { canPrev, canNext }));
  }, []);

  // Se vuelve a medir al desplazarse, al cambiar el tamaño y al cambiar los elementos.
  useLayoutEffect(measure, [measure, items.length]);
  useEffect(() => {
    const list = listRef.current;
    if (!list) return;
    list.addEventListener("scroll", measure, { passive: true });
    window.addEventListener("resize", measure);
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(measure);
    observer?.observe(list);
    return () => {
      list.removeEventListener("scroll", measure);
      window.removeEventListener("resize", measure);
      observer?.disconnect();
    };
  }, [measure]);

  // Si la flecha que tenía el foco se oculta (se llegó al borde), el foco pasa a la otra: si no,
  // se perdería en el documento.
  useLayoutEffect(() => {
    const active = document.activeElement;
    if (!edges.canNext && active === nextRef.current && edges.canPrev) prevRef.current?.focus();
    if (!edges.canPrev && active === prevRef.current && edges.canNext) nextRef.current?.focus();
  }, [edges]);

  const scrollPage = (direction: -1 | 1) => {
    const list = listRef.current;
    if (!list) return;
    list.scrollBy({ left: direction * list.clientWidth * PAGE_FRACTION, behavior: prefersReducedMotion() ? "auto" : "smooth" });
  };

  const arrows = (
    // En pantallas táctiles no hay flechas: se desliza.
    <div className="flex items-center gap-2 pointer-coarse:hidden">
      <ArrowButton ref={prevRef} label={t.previous} hidden={!edges.canPrev} onClick={() => scrollPage(-1)}>
        <ChevronLeftIcon className="h-5 w-5" />
      </ArrowButton>
      <ArrowButton ref={nextRef} label={t.next} hidden={!edges.canNext} onClick={() => scrollPage(1)}>
        <ChevronRightIcon className="h-5 w-5" />
      </ArrowButton>
    </div>
  );

  return (
    <div className="flex flex-col gap-2">
      {slot ? createPortal(arrows, slot) : <div className="flex justify-end empty:hidden">{edges.canPrev || edges.canNext ? arrows : null}</div>}
      <ul ref={listRef} aria-label={label} className={`${LIST} ${gapClassName}`}>
        {items.map((item, index) => (
          <li key={getKey(item)} className={`shrink-0 snap-start ${itemClassName}`}>
            {renderItem(item, index)}
          </li>
        ))}
      </ul>
    </div>
  );
}

function ArrowButton({
  ref,
  label,
  hidden,
  onClick,
  children,
}: {
  ref: Ref<HTMLButtonElement>;
  label: string;
  hidden: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <button
      ref={ref}
      type="button"
      aria-label={label}
      hidden={hidden}
      onClick={onClick}
      className="flex h-9 w-9 items-center justify-center rounded-full bg-butaca-2 text-pantalla transition-colors hover:bg-linea"
    >
      {children}
    </button>
  );
}

/** Fila de esqueletos mientras cargan las películas de una fila. */
export function RowSkeleton({ count = 8 }: { count?: number }) {
  return (
    <div aria-hidden="true" className={`${LIST} ${CARD_GAP} overflow-hidden`}>
      {Array.from({ length: count }, (_, index) => (
        <div key={index} className={`shrink-0 ${CARD_ITEM}`}>
          <MovieCardSkeleton />
        </div>
      ))}
    </div>
  );
}
