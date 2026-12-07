/** Íconos chicos compartidos (SVG en línea, decorativos: `aria-hidden`). */

interface IconProps {
  className?: string;
}

const stroke = { fill: "none", stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round", strokeLinejoin: "round" } as const;

export function SearchIcon({ className = "h-4 w-4" }: IconProps) {
  return (
    <svg viewBox="0 0 20 20" {...stroke} aria-hidden="true" className={className}>
      <circle cx="8.5" cy="8.5" r="5.5" />
      <path d="m13 13 4 4" />
    </svg>
  );
}

export function ChevronDownIcon({ className = "h-4 w-4" }: IconProps) {
  return (
    <svg viewBox="0 0 20 20" {...stroke} aria-hidden="true" className={className}>
      <path d="m5 7.5 5 5 5-5" />
    </svg>
  );
}

export function ChevronLeftIcon({ className = "h-4 w-4" }: IconProps) {
  return (
    <svg viewBox="0 0 20 20" {...stroke} aria-hidden="true" className={className}>
      <path d="m12.5 5-5 5 5 5" />
    </svg>
  );
}

export function ChevronRightIcon({ className = "h-4 w-4" }: IconProps) {
  return (
    <svg viewBox="0 0 20 20" {...stroke} aria-hidden="true" className={className}>
      <path d="m7.5 5 5 5-5 5" />
    </svg>
  );
}

export function CloseIcon({ className = "h-4 w-4" }: IconProps) {
  return (
    <svg viewBox="0 0 20 20" {...stroke} aria-hidden="true" className={className}>
      <path d="m5 5 10 10M15 5 5 15" />
    </svg>
  );
}

export function CheckIcon({ className = "h-4 w-4" }: IconProps) {
  return (
    <svg viewBox="0 0 20 20" {...stroke} aria-hidden="true" className={className}>
      <path d="m4.5 10.5 3.5 3.5 7.5-8" />
    </svg>
  );
}

export function UserIcon({ className = "h-4 w-4" }: IconProps) {
  return (
    <svg viewBox="0 0 20 20" {...stroke} aria-hidden="true" className={className}>
      <circle cx="10" cy="7" r="3.25" />
      <path d="M4 16.5c.9-2.9 3.2-4.5 6-4.5s5.1 1.6 6 4.5" />
    </svg>
  );
}

export function RefreshIcon({ className = "h-4 w-4", spinning = false }: IconProps & { spinning?: boolean }) {
  return (
    <svg viewBox="0 0 20 20" {...stroke} aria-hidden="true" className={`${className} ${spinning ? "animate-spin motion-reduce:animate-none" : ""}`}>
      <path d="M16 10a6 6 0 1 1-1.76-4.24" />
      <path d="M16 3.5v3.25h-3.25" />
    </svg>
  );
}

export function SpinnerIcon({ className = "h-4 w-4" }: IconProps) {
  return (
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true" className={`animate-spin motion-reduce:animate-none ${className}`}>
      <circle cx="10" cy="10" r="7" stroke="currentColor" strokeOpacity="0.25" strokeWidth="2.5" />
      <path d="M17 10a7 7 0 0 0-7-7" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" />
    </svg>
  );
}

export function ChatSparkIcon({ className = "h-4 w-4" }: IconProps) {
  return (
    <svg viewBox="0 0 20 20" {...stroke} aria-hidden="true" className={className}>
      <path d="M4.5 5.5A2.5 2.5 0 0 1 7 3h6a2.5 2.5 0 0 1 2.5 2.5v5A2.5 2.5 0 0 1 13 13H8.5L5 16v-3H7a2.5 2.5 0 0 1-2.5-2.5v-5Z" />
      <path d="M10 6.25v3.5M8.25 8h3.5" />
    </svg>
  );
}

export function SendIcon({ className = "h-4 w-4" }: IconProps) {
  return (
    <svg viewBox="0 0 20 20" {...stroke} aria-hidden="true" className={className}>
      <path d="M16.5 3.5 9.25 10.75" />
      <path d="m16.5 3.5-4.75 13-2.5-5.75L3.5 8.25l13-4.75Z" />
    </svg>
  );
}

export function TrashIcon({ className = "h-4 w-4" }: IconProps) {
  return (
    <svg viewBox="0 0 20 20" {...stroke} aria-hidden="true" className={className}>
      <path d="M4.5 5.5h11M7.5 5.5V4a1 1 0 0 1 1-1h3a1 1 0 0 1 1 1v1.5M6.5 5.5l.75 10a1 1 0 0 0 1 .92h3.5a1 1 0 0 0 1-.92l.75-10" />
    </svg>
  );
}
