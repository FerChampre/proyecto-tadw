/**
 * `?page=` de las pantallas paginadas por URL (catálogo, `/audit`, `/users/:userId`): un entero
 * ≥ 1 (solo dígitos); cualquier otra cosa es la 1, así el backend nunca responde `400` (spec §7).
 * Se lee con `searchParams.get()`: si el parámetro se repite, vale el primero.
 */
export function parsePage(raw: string | null): number {
  const text = raw?.trim() ?? "";
  if (!/^\d+$/.test(text)) return 1;
  const page = Number(text);
  return Number.isSafeInteger(page) && page >= 1 ? page : 1;
}
