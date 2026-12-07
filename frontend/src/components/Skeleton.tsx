/**
 * Bloque de carga (esqueleto) con la forma final, con un pulso suave que se apaga con
 * `prefers-reduced-motion` (spec §5.5). Es decorativo: los lectores de pantalla no lo leen. Es un
 * `<span>` (con `display: block`) para poder ir también dentro de un título o de un texto.
 */
export function Skeleton({ className = "" }: { className?: string }) {
  return <span aria-hidden="true" className={`block animate-pulso rounded-md bg-butaca motion-reduce:animate-none ${className}`} />;
}

/** Esqueleto de una `MovieCard`: poster 2:3, título y año. */
export function MovieCardSkeleton() {
  return (
    <div aria-hidden="true" className="flex flex-col gap-2.5">
      <Skeleton className="aspect-[2/3] w-full rounded-poster" />
      <Skeleton className="h-4 w-4/5" />
      <Skeleton className="h-3.5 w-1/3" />
    </div>
  );
}
