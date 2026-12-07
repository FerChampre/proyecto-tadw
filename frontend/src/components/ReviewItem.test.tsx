import { screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { makeReview } from "../test/fixtures";
import { renderWithProviders } from "../test/render";
import { ReviewItem } from "./ReviewItem";
import { ReviewList } from "./ReviewList";

/** `ReviewItem` y `ReviewList` (spec §8; cambio 01 §5.5): los usan la ficha y `/users/:userId`. */

describe("ReviewItem", () => {
  it("D6: la nota inferida por IA lleva la etiqueta en el idioma de la interfaz", () => {
    const review = makeReview({ rating_source: "llm", rating: 3 });
    const { unmount } = renderWithProviders(<ReviewItem review={review} />, { lang: "es" });
    expect(screen.getByText("Nota inferida por IA")).toBeInTheDocument();
    unmount();
    renderWithProviders(<ReviewItem review={review} />, { lang: "en" });
    expect(screen.getByText("Rating inferred by AI")).toBeInTheDocument();
  });

  it("muestra las iniciales del autor; con `title` (reseñas del usuario) no hay iniciales", () => {
    const review = makeReview({ user_id: "usr_0042", user_name: "Isabella Sanchez" });
    const { unmount } = renderWithProviders(<ReviewItem review={review} />);
    expect(screen.getByText("IS")).toBeInTheDocument();
    unmount();
    renderWithProviders(<ReviewItem review={review} title={<a href="/movies/x">Una película</a>} />);
    expect(screen.queryByText("IS")).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Una película" })).toBeInTheDocument();
  });

  it("D5 en inglés: 'No rating', 'No comment' y 'No date'; sin puntos medios entre los datos", () => {
    renderWithProviders(<ReviewItem review={makeReview({ rating: null, comment: null, date: null, user_name: null, user_id: null })} />, { lang: "en" });
    const item = screen.getByRole("article");
    expect(within(item).getByText("No rating")).toBeInTheDocument();
    expect(within(item).getByText("No comment")).toBeInTheDocument();
    expect(within(item).getByText("No date")).toBeInTheDocument();
    expect(within(item).getByText("Anonymous user")).toBeInTheDocument();
    expect(item).not.toHaveTextContent("·");
  });

  it("la fecha usa el formato del idioma", () => {
    const review = makeReview({ date: "2026-12-06T15:00:00Z" });
    const { unmount } = renderWithProviders(<ReviewItem review={review} />, { lang: "en" });
    expect(screen.getByText("Dec 6, 2026")).toBeInTheDocument();
    unmount();
    renderWithProviders(<ReviewItem review={review} />, { lang: "es" });
    expect(screen.getByText(/6 dic 2026/)).toBeInTheDocument();
  });
});

describe("ReviewList", () => {
  it("sin reseñas muestra `emptyText`, o el texto por defecto del idioma", () => {
    const { unmount } = renderWithProviders(<ReviewList reviews={[]} />, { lang: "en" });
    expect(screen.getByText("No reviews yet.")).toBeInTheDocument();
    unmount();
    const second = renderWithProviders(<ReviewList reviews={[]} />, { lang: "es" });
    expect(screen.getByText("Todavía no hay reseñas.")).toBeInTheDocument();
    second.unmount();
    renderWithProviders(<ReviewList reviews={[]} emptyText="Nada por acá." />);
    expect(screen.getByText("Nada por acá.")).toBeInTheDocument();
  });
});
