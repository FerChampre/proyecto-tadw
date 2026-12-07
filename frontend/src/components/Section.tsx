import { createContext, useContext, useId, useState, type ReactNode, type Ref } from "react";

export interface SectionProps {
  title: ReactNode;
  /** Texto chico debajo del título (por ejemplo, "Elegidas para Ana, según sus reseñas."). */
  description?: ReactNode;
  /** Acción a la derecha del título (por ejemplo, el botón "Actualizar"). */
  action?: ReactNode;
  children: ReactNode;
  className?: string;
  /** Para llevar el foco al título (con `tabIndex={-1}`) al cambiar de página. */
  headingRef?: Ref<HTMLHeadingElement>;
  /** `id` del título, si la pantalla lo necesita (si no, se genera uno). */
  headingId?: string;
}

/**
 * Lugar del encabezado de la sección donde una `Row` pone sus flechas, a la derecha del título
 * (spec §5.5). Sin `Section`, la fila las pone arriba de la lista.
 */
const SectionControlsContext = createContext<HTMLElement | null>(null);

// oxlint-disable-next-line react/only-export-components
export function useSectionControls(): HTMLElement | null {
  return useContext(SectionControlsContext);
}

/**
 * Sección con encabezado consistente: el título (24 px, voz de cartelera) es la única etiqueta
 * (spec §5.4). Queda etiquetada por su título (`aria-labelledby`).
 */
export function Section({ title, description, action, children, className = "", headingRef, headingId }: SectionProps) {
  const generatedId = useId();
  const id = headingId ?? generatedId;
  const [controls, setControls] = useState<HTMLDivElement | null>(null);
  return (
    <section aria-labelledby={id} className={`flex flex-col gap-4 ${className}`}>
      <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-2">
        <div className="min-w-0">
          <h2 id={id} ref={headingRef} tabIndex={headingRef ? -1 : undefined} className="cartelera-seccion text-2xl text-pantalla focus:outline-none">
            {title}
          </h2>
          {description && <p className="mt-1 text-sm text-humo">{description}</p>}
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {action}
          <div ref={setControls} className="flex items-center gap-2 empty:hidden" />
        </div>
      </div>
      <SectionControlsContext.Provider value={controls}>{children}</SectionControlsContext.Provider>
    </section>
  );
}
