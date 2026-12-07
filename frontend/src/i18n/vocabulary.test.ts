import { describe, expect, it } from "vitest";
import { ApiError } from "../api/client";
import { AUDIT_ACTIONS, AUDIT_CATEGORIES, AUDIT_COLLECTIONS, AUDIT_SOURCES, SYSTEM_STATES } from "../api/types";
import { resolveMessages } from "./messages";
import {
  actionLabel,
  actionMessages,
  categoryLabel,
  categoryMessages,
  collectionLabel,
  collectionMessages,
  createVocabulary,
  errorMessage,
  errorMessages,
  fieldErrorMessage,
  notReadyMessage,
  ratingSourceLabel,
  recommendationsDisabledReason,
  sourceLabel,
  sourceMessages,
  statusBannerText,
  statusMessages,
  summaryRowLabel,
  typeLabel,
  voteDisabledReason,
} from "./vocabulary";

const apiError = (status: number, code: string, extra: Partial<ConstructorParameters<typeof ApiError>[0]> = {}) =>
  new ApiError({ status, code, message: "english message from the backend", ...extra });

describe("errores (spec §12, F9)", () => {
  it("arma el texto con el code, nunca con el message del backend", () => {
    expect(errorMessage(apiError(400, "invalid_request"), "es")).toBe("Hay un dato inválido en el pedido.");
    expect(errorMessage(apiError(404, "not_found"), "es")).toBe("No encontramos lo que buscabas.");
    expect(errorMessage(apiError(500, "internal_error"), "es")).toBe("Ocurrió un error inesperado.");
    expect(errorMessage(apiError(418, "teapot"), "es")).toBe(resolveMessages(errorMessages, "es").unexpected);
    for (const lang of ["en", "es"] as const) {
      for (const code of ["invalid_request", "not_found", "not_ready", "dependency_unavailable", "internal_error"]) {
        expect(errorMessage(apiError(400, code), lang)).not.toContain("english message");
      }
    }
  });

  it("los mismos errores en inglés", () => {
    expect(errorMessage(apiError(400, "invalid_request"), "en")).toBe("Something in the request is invalid.");
    expect(errorMessage(apiError(404, "not_found"), "en")).toBe("We couldn't find what you were looking for.");
    expect(errorMessage(apiError(500, "internal_error"), "en")).toBe("An unexpected error occurred.");
  });

  it("dependency_unavailable y red caída: 'Probá de nuevo…' o 'Reintentando…'", () => {
    const down = apiError(0, "dependency_unavailable");
    expect(errorMessage(down, "es")).toBe("El servicio no responde en este momento. Probá de nuevo en unos segundos.");
    expect(errorMessage(down, "es", { retrying: true })).toBe("El servicio no responde en este momento. Reintentando…");
    expect(errorMessage(down, "en")).toBe("The service isn't responding right now. Try again in a few seconds.");
    expect(errorMessage(down, "en", { retrying: true })).toBe("The service isn't responding right now. Retrying…");
  });

  it("not_ready: el motivo según details.state", () => {
    for (const lang of ["en", "es"] as const) {
      expect(errorMessage(apiError(503, "not_ready", { state: "curation_started" }), lang)).toBe(statusBannerText("curation_started", lang));
      expect(notReadyMessage("initializing", lang)).toBe(statusBannerText("initializing", lang));
    }
    expect(notReadyMessage(null, "es")).toMatch(/todavía no está habilitada/);
    expect(notReadyMessage(null, "en")).toMatch(/isn't available yet/);
  });

  it("un error que no es de la API es inesperado", () => {
    expect(errorMessage(new TypeError("boom"), "es")).toBe("Ocurrió un error inesperado.");
    expect(errorMessage(new TypeError("boom"), "en")).toBe("An unexpected error occurred.");
  });

  it("R7: el error de un campo del POST sale de details.field", () => {
    const comment = apiError(400, "invalid_request", { field: "comment" });
    expect(fieldErrorMessage(comment, "comment", "es")).toBe("El comentario tiene que tener entre 1 y 2000 caracteres.");
    expect(fieldErrorMessage(comment, "comment", "en")).toBe("The comment must be between 1 and 2000 characters.");
    expect(fieldErrorMessage(comment, "rating", "es")).toBeNull();
    expect(fieldErrorMessage(apiError(400, "invalid_request", { field: "user_id" }), "user_id", "es")).toBe("El usuario elegido no es válido.");
    expect(fieldErrorMessage(apiError(400, "invalid_request", { field: "rating" }), "rating", "en")).toBe("Choose a rating from 1 to 5 stars.");
    expect(fieldErrorMessage(apiError(400, "invalid_request"), "comment", "es")).toBeNull();
  });
});

describe("estado del sistema (spec §5, §9, §10)", () => {
  it("la banda tiene un texto por estado en cada idioma y ninguno en indexed", () => {
    expect(statusBannerText("indexed", "es")).toBeNull();
    expect(statusBannerText("indexed", "en")).toBeNull();
    for (const state of SYSTEM_STATES.filter((candidate) => candidate !== "indexed")) {
      expect(statusBannerText(state, "es")).toBeTruthy();
      expect(statusBannerText(state, "en")).toBeTruthy();
      expect(statusBannerText(state, "en")).not.toBe(statusBannerText(state, "es"));
    }
    expect(statusBannerText("curation_finished", "es")).toBe(
      "Catálogo curado: ya podés publicar reseñas. Las recomendaciones se habilitan cuando el recomendador termine de entrenar.",
    );
  });

  it("por qué el voto y las recomendaciones están en espera", () => {
    expect(voteDisabledReason(null, "es")).toBe("Consultando el estado del sistema…");
    expect(voteDisabledReason("curation_started", "es")).toBe("Las reseñas se habilitan cuando termine la curación de datos.");
    expect(voteDisabledReason("curation_started", "en")).toBe("Reviews unlock when data curation finishes.");
    expect(recommendationsDisabledReason("curation_finished", "es")).toBe(
      "Las recomendaciones se habilitan cuando termine el entrenamiento del recomendador.",
    );
    expect(recommendationsDisabledReason("initializing", "es")).toBe(
      "Las recomendaciones se habilitan cuando terminen la curación de datos y el entrenamiento del recomendador.",
    );
    expect(recommendationsDisabledReason("initializing", "en")).toBe("Recommendations unlock when data curation and recommender training finish.");
    expect(recommendationsDisabledReason(null, "en")).toBe("Checking system status…");
  });

  it("avisos de desbloqueo y conexión", () => {
    const es = resolveMessages(statusMessages, "es");
    expect([es.unlockVote, es.unlockRecommendations, es.connectionError]).toEqual([
      "Ya podés publicar reseñas",
      "Ya están las recomendaciones",
      "No hay conexión con el servidor; reintentando…",
    ]);
  });
});

describe("etiquetas de auditoría (spec §11, §3.5)", () => {
  it("las 16 categorías de 01 §3.4.1 tienen la etiqueta en español de la spec", () => {
    expect(Object.keys(categoryMessages).sort()).toEqual([...AUDIT_CATEGORIES].sort());
    expect(resolveMessages(categoryMessages, "es")).toEqual({
      duplicate_movie: "Película duplicada",
      missing_title: "Título faltante",
      invalid_year: "Año inválido",
      invalid_runtime: "Duración inválida",
      malformed_genres: "Géneros mal formados",
      invalid_imdb_rating: "Rating de IMDb inválido",
      invalid_imdb_votes: "Votos de IMDb inválidos",
      title_whitespace: "Espacios en el título",
      spam_comment: "Comentario basura",
      invalid_date: "Fecha inválida",
      orphan_review: "Reseña huérfana",
      duplicate_vote: "Voto duplicado",
      anonymous_review: "Reseña anónima",
      rating_wrong_type: "Nota con tipo incorrecto",
      rating_out_of_range: "Nota fuera de rango",
      missing_rating: "Nota faltante",
    });
  });

  it("las acciones, colecciones y orígenes cubren los códigos del contrato", () => {
    expect(Object.keys(actionMessages).sort()).toEqual([...AUDIT_ACTIONS].sort());
    expect(Object.keys(collectionMessages).sort()).toEqual([...AUDIT_COLLECTIONS].sort());
    expect(Object.keys(sourceMessages).sort()).toEqual([...AUDIT_SOURCES].sort());
    expect(resolveMessages(actionMessages, "es")).toEqual({
      normalized: "Normalizado",
      deleted: "Eliminado",
      merged: "Fusionado",
      reassigned: "Reasignado",
      imputed: "Imputado",
    });
  });

  it("L12: las etiquetas de cada idioma, y un código desconocido se ve tal cual", () => {
    expect(categoryLabel("duplicate_movie", "en")).toBe("Duplicate movie");
    expect(categoryLabel("duplicate_movie", "es")).toBe("Película duplicada");
    expect(actionLabel("merged", "en")).toBe("Merged");
    expect(actionLabel("merged", "es")).toBe("Fusionado");
    expect(collectionLabel("movies", "en")).toBe("Movies");
    expect(collectionLabel("reviews", "es")).toBe("Reseñas");
    expect(sourceLabel("rule", "en")).toBe("Rule");
    expect(sourceLabel("rule", "es")).toBe("Regla");
    expect(sourceLabel("llm", "es")).toBe("LLM");
    for (const lang of ["en", "es"] as const) {
      expect(categoryLabel("weird_category", lang)).toBe("weird_category");
      expect(actionLabel("exploded", lang)).toBe("exploded");
      expect(collectionLabel("users", lang)).toBe("users");
      expect(sourceLabel("human", lang)).toBe("human");
      expect(typeLabel("miniseries", lang)).toBe("miniseries");
    }
  });

  it("no confunde propiedades heredadas con códigos conocidos", () => {
    expect(categoryLabel("toString", "es")).toBe("toString");
    expect(actionLabel("constructor", "en")).toBe("constructor");
  });

  it("la fila del resumen se llama 'Categoría, acción'", () => {
    expect(summaryRowLabel("duplicate_movie", "merged", "es")).toBe("Película duplicada, fusionado");
    expect(summaryRowLabel("duplicate_movie", "merged", "en")).toBe("Duplicate movie, merged");
    expect(summaryRowLabel("nuevo", "merged", "es")).toBe("nuevo, fusionado");
  });
});

describe("tipo y origen de la nota (spec §3.5, §3.6)", () => {
  it("type: series", () => {
    expect(typeLabel("series", "en")).toBe("Series");
    expect(typeLabel("series", "es")).toBe("Serie");
  });

  it("rating_source: la nota inferida por IA", () => {
    expect(ratingSourceLabel("llm", "en")).toBe("Rating inferred by AI");
    expect(ratingSourceLabel("llm", "es")).toBe("Nota inferida por IA");
  });
});

describe("createVocabulary", () => {
  it("ata las funciones a un idioma", () => {
    const en = createVocabulary("en");
    const es = createVocabulary("es");
    expect(en.categoryLabel("invalid_year")).toBe("Invalid year");
    expect(es.categoryLabel("invalid_year")).toBe("Año inválido");
    expect(en.status.statusUnknown).toBe("Checking system status…");
    expect(es.errors.unexpected).toBe("Ocurrió un error inesperado.");
    expect(es.errorMessage(apiError(404, "not_found"))).toBe("No encontramos lo que buscabas.");
  });
});
