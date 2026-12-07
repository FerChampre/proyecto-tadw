import { fireEvent, screen, within } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { dirty, findMovie, IDS, makeReview, toSummary } from "../test/fixtures";
import { renderWithProviders } from "../test/render";
import { MovieCard } from "./MovieCard";
import { MovieGrid } from "./MovieGrid";
import { Pagination } from "./Pagination";
import { Poster } from "./Poster";
import { ReviewItem } from "./ReviewItem";
import { Stars, StarsInput } from "./Stars";

describe("Poster (plan §3.7)", () => {
  it("C8: con poster null se ve un poster genérico con el título", () => {
    renderWithProviders(<Poster src={null} title="Película sin poster" />);
    const fallback = screen.getByRole("img", { name: "Película sin poster" });
    expect(fallback).toHaveAttribute("data-testid", "poster-fallback");
    expect(within(fallback).getByText("Película sin poster")).toBeInTheDocument();
  });

  it("C8: si la URL no carga, se reemplaza por el poster genérico", () => {
    renderWithProviders(<Poster src="https://example.com/roto.jpg" title="The Matrix" />);
    const image = screen.getByRole("img", { name: "The Matrix" });
    expect(image.tagName).toBe("IMG");
    expect(image).toHaveAttribute("loading", "lazy");
    expect(image).toHaveAttribute("referrerpolicy", "no-referrer");
    fireEvent.error(image);
    expect(screen.getByTestId("poster-fallback")).toHaveAccessibleName("The Matrix");
  });
});

describe("MovieCard y MovieGrid (spec §7)", () => {
  it("F33: muestra poster, título, año y rating, sin géneros, y enlaza a la ficha", () => {
    renderWithProviders(<MovieCard movie={{ ...toSummary(findMovie(IDS.matrix)), genres: ["Action", "Sci-Fi", "Drama", "War"] }} />);
    const link = screen.getByRole("link", { name: "The Matrix" });
    expect(link).toHaveAttribute("href", `/movies/${IDS.matrix}`);
    expect(link).toHaveAccessibleDescription("1999, IMDb 8,7");
    expect(within(link).getByRole("img", { name: "The Matrix" })).toBeInTheDocument();
    expect(within(link).getByText("1999")).toBeInTheDocument();
    expect(within(link).getByText("8,7")).toBeInTheDocument();
    expect(within(link).queryByText(/Action|Sci-Fi|Drama|War/)).not.toBeInTheDocument();
    // Sin metadatos unidos con puntos medios (spec §5.4).
    expect(link.textContent).not.toContain("·");
  });

  it("en inglés, la descripción usa el formato y los textos en inglés", () => {
    renderWithProviders(<MovieCard movie={toSummary(findMovie(IDS.matrix))} />, { lang: "en" });
    const link = screen.getByRole("link", { name: "The Matrix" });
    expect(link).toHaveAttribute("href", `/movies/${IDS.matrix}`);
    expect(link).toHaveAccessibleDescription("1999, IMDb rating 8.7");
  });

  it("F34: la grilla va de 2 a 8 columnas", () => {
    renderWithProviders(<MovieGrid movies={[toSummary(findMovie(IDS.matrix))]} label="Catálogo" />);
    const grid = screen.getByRole("list", { name: "Catálogo" });
    for (const columns of ["grid-cols-2", "sm:grid-cols-3", "md:grid-cols-4", "lg:grid-cols-6", "2xl:grid-cols-8"]) expect(grid).toHaveClass(columns);
  });

  it("omite los campos null o vacíos", () => {
    renderWithProviders(<MovieCard movie={toSummary(dirty.movie({ title: "Solo título" }))} />);
    const link = screen.getByRole("link", { name: "Solo título" });
    expect(link).toHaveAccessibleDescription("");
    expect(within(link).getByTestId("poster-fallback")).toBeInTheDocument();
  });

  it("C9: dos películas con el mismo título se muestran las dos", () => {
    const a = toSummary(dirty.movie({ title: "Duplicada" }));
    const b = toSummary(dirty.movie({ title: "Duplicada" }));
    renderWithProviders(<MovieGrid movies={[a, b]} label="Catálogo" />);
    expect(within(screen.getByRole("list", { name: "Catálogo" })).getAllByRole("link", { name: "Duplicada" })).toHaveLength(2);
  });
});

describe("Pagination (spec §7, §8)", () => {
  it("'Página X de Y' con Anterior y Siguiente deshabilitados en los extremos", async () => {
    const onPageChange = vi.fn();
    const { user, rerender } = renderWithProviders(<Pagination page={1} totalPages={3} onPageChange={onPageChange} />);
    expect(screen.getByText("Página 1 de 3")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Anterior" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Siguiente" }));
    expect(onPageChange).toHaveBeenCalledWith(2);
    rerender(<Pagination page={3} totalPages={3} onPageChange={onPageChange} />);
    expect(screen.getByRole("button", { name: "Siguiente" })).toBeDisabled();
  });
});

describe("ReviewItem (spec §8)", () => {
  it("D5: rating, comment y date null → 'Sin nota', 'Sin comentario' y 'Sin fecha'", () => {
    renderWithProviders(<ReviewItem review={dirty.review()} />);
    expect(screen.getByText("Sin nota")).toBeInTheDocument();
    expect(screen.getByText("Sin comentario")).toBeInTheDocument();
    expect(screen.getByText("Sin fecha")).toBeInTheDocument();
  });

  it("D6: rating_source llm → 'Nota inferida por IA'; muestra estrellas, comentario y fecha local", () => {
    renderWithProviders(<ReviewItem review={makeReview({ rating: 4, rating_source: "llm", comment: "Muy buena", date: "2026-12-07T01:00:00Z" })} />);
    expect(screen.getByText("Nota inferida por IA")).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "4 de 5 estrellas" })).toBeInTheDocument();
    expect(screen.getByText("Muy buena")).toBeInTheDocument();
    expect(screen.getByText("6 dic 2026")).toBeInTheDocument();
  });

  it("el nombre enlaza a /users/:id solo si el usuario está en la lista", async () => {
    renderWithProviders(
      <>
        <ReviewItem review={makeReview({ user_id: "usr_0042", user_name: "Isabella Sanchez" })} />
        <ReviewItem review={dirty.anonymousReview()} />
        <ReviewItem review={makeReview({ user_id: "", user_name: null })} />
      </>,
    );
    expect(await screen.findByRole("link", { name: "Isabella Sanchez" })).toHaveAttribute("href", "/users/usr_0042");
    expect(screen.getByText("Anonymous")).not.toHaveAttribute("href");
    expect(screen.queryByRole("link", { name: "Anonymous" })).not.toBeInTheDocument();
    expect(screen.getByText("Usuario anónimo")).toBeInTheDocument();
  });

  it("con title, muestra ese encabezado en lugar del autor (reseñas del usuario)", () => {
    renderWithProviders(<ReviewItem review={makeReview()} title={<a href="/movies/x">The Matrix</a>} />);
    expect(screen.getByRole("link", { name: "The Matrix" })).toBeInTheDocument();
    expect(screen.queryByText("Benjamin Williams")).not.toBeInTheDocument();
  });
});

describe("Stars", () => {
  it("se anuncia como 'N de 5 estrellas'", () => {
    renderWithProviders(<Stars value={1} />);
    expect(screen.getByRole("img", { name: "1 de 5 estrellas" })).toBeInTheDocument();
  });

  it("StarsInput es un grupo de opciones que se usa con el teclado", async () => {
    function Field() {
      const [value, setValue] = useState<number | null>(null);
      return (
        <>
          <StarsInput name="rating" value={value} onChange={setValue} />
          <output>{value ?? "sin nota"}</output>
        </>
      );
    }
    const { user } = renderWithProviders(<Field />);
    expect(screen.getByRole("group", { name: "Nota" })).toBeInTheDocument();
    await user.click(screen.getByRole("radio", { name: "3 estrellas" }));
    expect(screen.getByRole("status")).toHaveTextContent("3");
    await user.keyboard("{ArrowRight}");
    expect(screen.getByRole("radio", { name: "4 estrellas" })).toBeChecked();
    expect(screen.getByRole("status")).toHaveTextContent("4");
  });
});
