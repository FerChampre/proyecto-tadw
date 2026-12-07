/**
 * Al cambiar de página en un listado (catálogo, reseñas), se vuelve al principio y el foco pasa
 * al encabezado de la sección (con `tabIndex={-1}`), para que el foco no quede en un botón que
 * se fue de la pantalla (spec §7, Q2). Respeta "reducir movimiento".
 */
export function focusAndScrollTo(element: HTMLElement | null): void {
  if (!element) return;
  element.focus({ preventScroll: true });
  element.scrollIntoView({ block: "start", behavior: prefersReducedMotion() ? "auto" : "smooth" });
}

/** Si el usuario pidió "reducir movimiento": el scroll es instantáneo en vez de suave. */
export function prefersReducedMotion(): boolean {
  return globalThis.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false;
}
