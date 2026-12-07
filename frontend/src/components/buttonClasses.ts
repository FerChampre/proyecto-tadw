/**
 * Clases de botón compartidas por `Button` y los `<Link>` con aspecto de botón (spec §5.3).
 * Radio de 8 px (botones y campos), sin sombras: la profundidad sale del tono. El foco es el
 * anillo global de `index.css`.
 *
 * - `primary`: la acción principal, en `marquesina` con el texto en `sala`.
 * - `secondary`: acciones de apoyo, un escalón de tono arriba del fondo.
 * - `ghost`: acciones discretas, sin fondo hasta el *hover*.
 */

export type ButtonVariant = "primary" | "secondary" | "ghost";
export type ButtonSize = "sm" | "md" | "lg";

const base =
  "inline-flex items-center justify-center gap-2 rounded-lg font-semibold whitespace-nowrap transition-colors select-none disabled:cursor-not-allowed disabled:opacity-50";

const variants: Record<ButtonVariant, string> = {
  primary: "bg-marquesina text-sala hover:bg-[#f6c25e] disabled:hover:bg-marquesina",
  secondary: "bg-butaca-2 text-pantalla hover:bg-linea disabled:hover:bg-butaca-2",
  ghost: "text-humo hover:bg-butaca-2 hover:text-pantalla disabled:hover:bg-transparent disabled:hover:text-humo",
};

const sizes: Record<ButtonSize, string> = {
  sm: "h-8 px-3 text-sm",
  md: "h-10 px-4 text-sm",
  lg: "h-12 px-5 text-base",
};

/** Clases de botón, para usarlas también en un `<Link>` con aspecto de botón. */
export function buttonClasses({ variant = "secondary", size = "md", className = "" }: { variant?: ButtonVariant; size?: ButtonSize; className?: string } = {}): string {
  return `${base} ${variants[variant]} ${sizes[size]} ${className}`.trim();
}
