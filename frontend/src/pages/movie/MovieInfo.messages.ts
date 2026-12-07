import { defineMessages } from "../../i18n/messages";

/**
 * Textos de la cabecera de la ficha y de "Detalles" (spec §8; cambio 01 §5.5, glosario §3.6).
 * Los textos en español son los de la base.
 */
export const movieInfoMessages = defineMessages({
  // Datos de la cabecera (etiquetas para lectores de pantalla)
  year: { en: "Year", es: "Año" },
  runtime: { en: "Runtime", es: "Duración" },
  rated: { en: "Rated", es: "Clasificación" },
  type: { en: "Type", es: "Tipo" },
  imdbRating: { en: "IMDb rating", es: "Rating de IMDb" },
  /** "IMDb" junto a la nota: es el nombre del origen del dato. */
  imdbSource: { en: "IMDb", es: "IMDb" },
  /** Cantidad de votos de IMDb, ya formateada ("1,080,566 IMDb votes"). */
  votes: {
    en: (formatted: string, count: number) => `${formatted} IMDb ${count === 1 ? "vote" : "votes"}`,
    es: (formatted: string, count: number) => `${formatted} ${count === 1 ? "voto" : "votos"} en IMDb`,
  },
  genres: { en: "Genres", es: "Géneros" },
  directors: { en: "Directed by", es: "Dirección" },
  cast: { en: "Cast", es: "Reparto" },
  /** "Calificar" del glosario: lleva el foco al formulario de reseña. */
  rate: { en: "Rate it", es: "Calificar" },

  // Sinopsis (spec §8, D3, base I7)
  synopsis: { en: "Synopsis", es: "Sinopsis" },
  noSynopsis: { en: "No synopsis", es: "Sin sinopsis" },
  readMore: { en: "Read full synopsis", es: "Leer sinopsis completa" },
  showLess: { en: "Show less", es: "Mostrar menos" },

  // "Detalles", al final de la ficha
  details: { en: "Details", es: "Detalles" },
  writers: { en: "Writers", es: "Guion" },
  countries: { en: "Countries", es: "Países" },
  languages: { en: "Languages", es: "Idiomas" },
  released: { en: "Released", es: "Estreno" },
});
