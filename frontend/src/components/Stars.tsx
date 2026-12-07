import { useState } from "react";
import { useMessages } from "../i18n/messages";
import { starsMessages } from "./Stars.messages";

const STAR_PATH = "M10 1.5l2.6 5.3 5.9.9-4.25 4.1 1 5.85L10 14.9l-5.25 2.75 1-5.85L1.5 7.7l5.9-.9z";

/** Estrella decorativa: llena en `marquesina`, vacía con el contorno en `humo`. */
export function StarIcon({ filled, className = "" }: { filled: boolean; className?: string }) {
  return (
    <svg viewBox="0 0 20 20" aria-hidden="true" className={`${filled ? "fill-marquesina text-marquesina" : "fill-transparent text-humo/60"} ${className}`}>
      <path d={STAR_PATH} stroke="currentColor" strokeWidth="1.2" strokeLinejoin="round" />
    </svg>
  );
}

export interface StarsProps {
  /** Nota de 1 a 5; `null` → "Sin nota" (spec §8). */
  value: number | null | undefined;
  size?: "sm" | "md";
  className?: string;
}

/** Nota en estrellas, de solo lectura. Se anuncia como "4 de 5 estrellas". */
export function Stars({ value, size = "sm", className = "" }: StarsProps) {
  const t = useMessages(starsMessages);
  if (typeof value !== "number" || !Number.isFinite(value)) {
    return <span className={`text-sm text-humo italic ${className}`}>{t.noRating}</span>;
  }
  const rounded = Math.min(5, Math.max(0, Math.round(value)));
  const iconSize = size === "sm" ? "h-4 w-4" : "h-5 w-5";
  return (
    <span role="img" aria-label={t.outOfFive(rounded)} className={`inline-flex items-center gap-0.5 ${className}`}>
      {[1, 2, 3, 4, 5].map((star) => (
        <StarIcon key={star} filled={star <= rounded} className={iconSize} />
      ))}
    </span>
  );
}

export interface StarsInputProps {
  value: number | null;
  onChange: (value: number) => void;
  /** `name` del grupo de radios (único en la página). */
  name: string;
  /** Por defecto, "Nota" / "Rating". */
  legend?: string;
  disabled?: boolean;
  /** Mensaje de error del campo (se asocia con `aria-describedby`). */
  error?: string | null;
  errorId?: string;
}

/**
 * Nota de 1 a 5 como grupo de opciones nativo (radios), así funciona con el teclado: Tab entra
 * al grupo y las flechas cambian la nota (spec §9, Q2). Cada opción se llama "N estrella(s)".
 */
export function StarsInput({ value, onChange, name, legend, disabled = false, error, errorId }: StarsInputProps) {
  const t = useMessages(starsMessages);
  const [hover, setHover] = useState<number | null>(null);
  const shown = hover ?? value ?? 0;
  return (
    <fieldset disabled={disabled} aria-describedby={error && errorId ? errorId : undefined} className="min-w-0">
      <legend className="mb-1 text-sm font-medium text-pantalla">{legend ?? t.legend}</legend>
      <div className="flex items-center gap-1" onMouseLeave={() => setHover(null)}>
        {[1, 2, 3, 4, 5].map((star) => (
          <label
            key={star}
            onMouseEnter={() => !disabled && setHover(star)}
            className="relative cursor-pointer rounded-md p-0.5 has-[:disabled]:cursor-not-allowed has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-marquesina"
          >
            <input
              type="radio"
              name={name}
              value={star}
              checked={value === star}
              onChange={() => onChange(star)}
              aria-label={t.option(star)}
              className="peer sr-only"
            />
            <StarIcon filled={star <= shown} className="h-7 w-7" />
          </label>
        ))}
        <span className="ml-2 text-sm text-humo tabular-nums" aria-hidden="true">
          {value ? `${value}/5` : ""}
        </span>
      </div>
    </fieldset>
  );
}
