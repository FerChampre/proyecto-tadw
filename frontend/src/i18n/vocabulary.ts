import { useMemo } from "react";
import { isApiError } from "../api/client";
import type { SystemState } from "../api/types";
import type { Lang } from "./lang";
import { useLang } from "./LangProvider";
import { defineMessages, resolveMessages } from "./messages";

/**
 * Etiquetas de vocabulario cerrado y textos de estado y de error, en los dos idiomas (cambio 01,
 * spec §3.5, plan §3). Antes vivían en `lib/errorMessages.ts`, `lib/statusText.ts` y
 * `lib/auditLabels.ts`. **El valor no se traduce, se traduce su etiqueta**: el código original es
 * el que va en la URL y en los pedidos. Un código desconocido se muestra tal cual.
 *
 * Funciones puras con `lang` (nivel 1) y `useVocabulary()` con las mismas ya atadas al idioma
 * actual. El español es el de la base, sin cambios; el inglés es estadounidense, en oraciones
 * con mayúscula inicial y voz activa (glosario de la spec §3.6).
 */

// ---------------------------------------------------------------------------
// Errores (spec §12, F9): el texto sale de `code`, `field` y `state`, nunca de `message`.

export const errorMessages = defineMessages({
  invalidRequest: { en: "Something in the request is invalid.", es: "Hay un dato inválido en el pedido." },
  notFound: { en: "We couldn't find what you were looking for.", es: "No encontramos lo que buscabas." },
  unavailable: {
    en: "The service isn't responding right now. Try again in a few seconds.",
    es: "El servicio no responde en este momento. Probá de nuevo en unos segundos.",
  },
  unavailableRetrying: {
    en: "The service isn't responding right now. Retrying…",
    es: "El servicio no responde en este momento. Reintentando…",
  },
  unexpected: { en: "An unexpected error occurred.", es: "Ocurrió un error inesperado." },
  /** `503 not_ready` sin `details.state` conocido. */
  notEnabled: {
    en: "This feature isn't available yet. Try again in a few seconds.",
    es: "Esta función todavía no está habilitada. Probá de nuevo en unos segundos.",
  },
  /** `503` de `/api/audit/*` (spec §11, A9). */
  auditUnavailable: { en: "The audit service isn't responding", es: "El servicio de auditoría no responde" },
  tryAgainSoon: { en: "Try again in a few seconds.", es: "Probá de nuevo en unos segundos." },
  /** Errores por campo del `POST` de reseñas (`400` con `details.field`, spec §9). */
  fieldRating: { en: "Choose a rating from 1 to 5 stars.", es: "Elegí una nota de 1 a 5 estrellas." },
  fieldComment: {
    en: "The comment must be between 1 and 2000 characters.",
    es: "El comentario tiene que tener entre 1 y 2000 caracteres.",
  },
  fieldUserId: { en: "The selected user isn't valid.", es: "El usuario elegido no es válido." },
});

const FIELD_ERRORS = { rating: "fieldRating", comment: "fieldComment", user_id: "fieldUserId" } as const;

// ---------------------------------------------------------------------------
// Estado del sistema (spec §5, §9, §10)

export const statusMessages = defineMessages({
  bannerInitializing: {
    en: "We're getting the catalog ready. You can already browse it; reviews and recommendations unlock when setup finishes.",
    es: "Estamos preparando el catálogo. Ya podés explorarlo; las reseñas y las recomendaciones se habilitan cuando termine la puesta a punto.",
  },
  bannerCurationStarted: {
    en: "Data curation is in progress. You can browse the catalog and read reviews, but some data may look incomplete or duplicated. New reviews and recommendations unlock when it finishes.",
    es: "Curación de datos en curso. Podés explorar el catálogo y leer reseñas, pero algunos datos pueden verse incompletos o duplicados. Las reseñas nuevas y las recomendaciones se habilitan al terminar.",
  },
  bannerCurationFinished: {
    en: "The catalog is curated: you can now publish reviews. Recommendations unlock when the recommender finishes training.",
    es: "Catálogo curado: ya podés publicar reseñas. Las recomendaciones se habilitan cuando el recomendador termine de entrenar.",
  },
  connectionError: { en: "Can't reach the server; retrying…", es: "No hay conexión con el servidor; reintentando…" },
  /** Mientras no llegó la primera respuesta de `/api/status` (spec §5, §9 paso 0, §10). */
  statusUnknown: { en: "Checking system status…", es: "Consultando el estado del sistema…" },
  /** Avisos breves cuando una función se desbloquea con el usuario en la página (spec §5). */
  unlockVote: { en: "You can now publish reviews", es: "Ya podés publicar reseñas" },
  unlockRecommendations: { en: "Recommendations are ready", es: "Ya están las recomendaciones" },
  /** Por qué el formulario de reseña está deshabilitado (`features.vote` en `false`, spec §9). */
  voteDisabled: {
    en: "Reviews unlock when data curation finishes.",
    es: "Las reseñas se habilitan cuando termine la curación de datos.",
  },
  /** Por qué las recomendaciones están en espera (`features.recommendations` en `false`, spec §10). */
  recommendationsDisabledTraining: {
    en: "Recommendations unlock when the recommender finishes training.",
    es: "Las recomendaciones se habilitan cuando termine el entrenamiento del recomendador.",
  },
  recommendationsDisabledAll: {
    en: "Recommendations unlock when data curation and recommender training finish.",
    es: "Las recomendaciones se habilitan cuando terminen la curación de datos y el entrenamiento del recomendador.",
  },
});

const BANNER_KEYS = {
  initializing: "bannerInitializing",
  curation_started: "bannerCurationStarted",
  curation_finished: "bannerCurationFinished",
} as const;

/** Aviso de la banda debajo del encabezado; `null` en `indexed` (spec §5). */
export function statusBannerText(state: SystemState, lang: Lang): string | null {
  if (state === "indexed") return null;
  return resolveMessages(statusMessages, lang)[BANNER_KEYS[state]];
}

/** Por qué el formulario de reseña está deshabilitado (spec §9). */
export function voteDisabledReason(state: SystemState | null, lang: Lang): string {
  const t = resolveMessages(statusMessages, lang);
  return state == null ? t.statusUnknown : t.voteDisabled;
}

/** Por qué las recomendaciones están en espera (spec §10). */
export function recommendationsDisabledReason(state: SystemState | null, lang: Lang): string {
  const t = resolveMessages(statusMessages, lang);
  if (state == null) return t.statusUnknown;
  return state === "curation_finished" || state === "indexed" ? t.recommendationsDisabledTraining : t.recommendationsDisabledAll;
}

/** Motivo de un `503 not_ready` según `details.state` (spec §12). */
export function notReadyMessage(state: SystemState | null, lang: Lang): string {
  return (state ? statusBannerText(state, lang) : null) ?? resolveMessages(errorMessages, lang).notEnabled;
}

/**
 * Texto genérico para cualquier error de un pedido (spec §12). `retrying` elige la variante de
 * los errores transitorios: "Reintentando…" si la pantalla reintenta sola.
 */
export function errorMessage(error: unknown, lang: Lang, options: { retrying?: boolean } = {}): string {
  const t = resolveMessages(errorMessages, lang);
  if (!isApiError(error)) return t.unexpected;
  switch (error.code) {
    case "invalid_request":
      return t.invalidRequest;
    case "not_found":
      return t.notFound;
    case "not_ready":
      return notReadyMessage(error.state, lang);
    case "dependency_unavailable":
      return options.retrying ? t.unavailableRetrying : t.unavailable;
    default:
      return t.unexpected;
  }
}

/** Texto del error de un campo, o `null` si el error no es un `400` de ese campo (spec §9). */
export function fieldErrorMessage(error: unknown, field: string, lang: Lang): string | null {
  if (!isApiError(error) || error.code !== "invalid_request" || error.field !== field) return null;
  const t = resolveMessages(errorMessages, lang);
  return Object.hasOwn(FIELD_ERRORS, field) ? t[FIELD_ERRORS[field as keyof typeof FIELD_ERRORS]] : t.invalidRequest;
}

// ---------------------------------------------------------------------------
// Auditoría (spec §11; 01 §3.4.1 dice que el frontend traduce los códigos)

export const categoryMessages = defineMessages({
  duplicate_movie: { en: "Duplicate movie", es: "Película duplicada" },
  missing_title: { en: "Missing title", es: "Título faltante" },
  invalid_year: { en: "Invalid year", es: "Año inválido" },
  invalid_runtime: { en: "Invalid runtime", es: "Duración inválida" },
  malformed_genres: { en: "Malformed genres", es: "Géneros mal formados" },
  invalid_imdb_rating: { en: "Invalid IMDb rating", es: "Rating de IMDb inválido" },
  invalid_imdb_votes: { en: "Invalid IMDb votes", es: "Votos de IMDb inválidos" },
  title_whitespace: { en: "Extra spaces in title", es: "Espacios en el título" },
  spam_comment: { en: "Spam comment", es: "Comentario basura" },
  invalid_date: { en: "Invalid date", es: "Fecha inválida" },
  orphan_review: { en: "Orphan review", es: "Reseña huérfana" },
  duplicate_vote: { en: "Duplicate vote", es: "Voto duplicado" },
  anonymous_review: { en: "Anonymous review", es: "Reseña anónima" },
  rating_wrong_type: { en: "Rating with wrong type", es: "Nota con tipo incorrecto" },
  rating_out_of_range: { en: "Rating out of range", es: "Nota fuera de rango" },
  missing_rating: { en: "Missing rating", es: "Nota faltante" },
});

export const actionMessages = defineMessages({
  normalized: { en: "Normalized", es: "Normalizado" },
  deleted: { en: "Deleted", es: "Eliminado" },
  merged: { en: "Merged", es: "Fusionado" },
  reassigned: { en: "Reassigned", es: "Reasignado" },
  imputed: { en: "Imputed", es: "Imputado" },
});

export const collectionMessages = defineMessages({
  movies: { en: "Movies", es: "Películas" },
  reviews: { en: "Reviews", es: "Reseñas" },
});

/**
 * Origen del registro: el filtro ofrece "Regla" o "LLM" (spec §11). La spec del cambio (§3.5)
 * propone "Rule" / "Regla" y "AI" / "IA"; quedó "LLM" en los dos idiomas (spec §16.1 y §18).
 */
export const sourceMessages = defineMessages({
  rule: { en: "Rule", es: "Regla" },
  llm: { en: "LLM", es: "LLM" },
});

// ---------------------------------------------------------------------------
// Películas y reseñas

/** `type` de la ficha (01 §3.1). */
export const typeMessages = defineMessages({
  movie: { en: "Movie", es: "Película" },
  series: { en: "Series", es: "Serie" },
});

/** `rating_source` de una reseña (01 §3.2): la nota inferida por el LLM lleva la marca de IA. */
export const ratingSourceMessages = defineMessages({
  llm: { en: "Rating inferred by AI", es: "Nota inferida por IA" },
  user: { en: "User rating", es: "Nota del usuario" },
});

type Table = Readonly<Record<string, { readonly en: string; readonly es: string }>>;

/** Etiqueta de `code` en `table`, o el código tal cual si no está (no confunde propiedades heredadas). */
function lookup(table: Table, code: string, lang: Lang): string {
  return Object.hasOwn(table, code) ? table[code][lang] : code;
}

export const categoryLabel = (code: string, lang: Lang) => lookup(categoryMessages, code, lang);
export const actionLabel = (code: string, lang: Lang) => lookup(actionMessages, code, lang);
export const collectionLabel = (code: string, lang: Lang) => lookup(collectionMessages, code, lang);
export const sourceLabel = (code: string, lang: Lang) => lookup(sourceMessages, code, lang);
export const typeLabel = (code: string, lang: Lang) => lookup(typeMessages, code, lang);
export const ratingSourceLabel = (code: string, lang: Lang) => lookup(ratingSourceMessages, code, lang);

/**
 * Nombre accesible de una fila del resumen: "Película duplicada, fusionado". En pantalla, la
 * categoría y la acción se muestran como dos elementos (spec §5.4: sin metadatos unidos con "·").
 */
export function summaryRowLabel(category: string, action: string, lang: Lang): string {
  // La etiqueta de la acción va en minúscula dentro de la frase; un código desconocido, tal cual.
  const actionText = Object.hasOwn(actionMessages, action) ? actionLabel(action, lang).toLocaleLowerCase(lang) : action;
  return `${categoryLabel(category, lang)}, ${actionText}`;
}

// ---------------------------------------------------------------------------
// Con el idioma actual

/** Todo el vocabulario ya atado a un idioma (sin React: para los tests y el código puro). */
export function createVocabulary(lang: Lang) {
  return {
    lang,
    /** Textos de estado: `statusUnknown`, `connectionError`, `unlockVote`, `unlockRecommendations`… */
    status: resolveMessages(statusMessages, lang),
    /** Textos de error genéricos: `unexpected`, `notFound`… */
    errors: resolveMessages(errorMessages, lang),
    errorMessage: (error: unknown, options?: { retrying?: boolean }) => errorMessage(error, lang, options),
    notReadyMessage: (state: SystemState | null) => notReadyMessage(state, lang),
    fieldErrorMessage: (error: unknown, field: string) => fieldErrorMessage(error, field, lang),
    statusBannerText: (state: SystemState) => statusBannerText(state, lang),
    voteDisabledReason: (state: SystemState | null) => voteDisabledReason(state, lang),
    recommendationsDisabledReason: (state: SystemState | null) => recommendationsDisabledReason(state, lang),
    categoryLabel: (code: string) => categoryLabel(code, lang),
    actionLabel: (code: string) => actionLabel(code, lang),
    collectionLabel: (code: string) => collectionLabel(code, lang),
    sourceLabel: (code: string) => sourceLabel(code, lang),
    typeLabel: (code: string) => typeLabel(code, lang),
    ratingSourceLabel: (code: string) => ratingSourceLabel(code, lang),
    summaryRowLabel: (category: string, action: string) => summaryRowLabel(category, action, lang),
  };
}

export type Vocabulary = ReturnType<typeof createVocabulary>;

/** El vocabulario del idioma actual. */
export function useVocabulary(): Vocabulary {
  const lang = useLang();
  return useMemo(() => createVocabulary(lang), [lang]);
}
