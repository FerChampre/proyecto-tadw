import { useEffect, useState, type ReactElement } from "react";

/** Muestra un elemento que el test puede reemplazar (lo usa `rerender` de `renderWithProviders`). */
export function ElementHolder({ initial, register }: { initial: ReactElement; register: (set: (element: ReactElement) => void) => void }) {
  const [element, setElement] = useState(initial);
  useEffect(() => register(setElement), [register]);
  return element;
}
