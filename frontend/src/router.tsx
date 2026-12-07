import { createBrowserRouter, type RouteObject } from "react-router";
import { Layout } from "./components/Layout";
import { RouteError } from "./components/RouteError";
import { AuditPage } from "./pages/audit/AuditPage";
import { HomePage } from "./pages/home/HomePage";
import { MoviePage } from "./pages/movie/MoviePage";
import { NotFoundPage } from "./pages/NotFoundPage";
import { UserPage } from "./pages/user/UserPage";

/**
 * Rutas de la spec §4 (plan §4). Las usan `main.tsx` (con `createBrowserRouter`) y
 * `test/render.tsx` (con `createMemoryRouter`), así los tests recorren el mismo árbol.
 * Ninguna pantalla enlaza a `/audit` (RF-FE-08, A1).
 */
export const routes: RouteObject[] = [
  {
    element: <Layout />,
    errorElement: <RouteError />,
    children: [
      { index: true, element: <HomePage /> },
      { path: "movies/:movieId", element: <MoviePage /> },
      { path: "users/:userId", element: <UserPage /> },
      { path: "audit", element: <AuditPage /> },
      { path: "*", element: <NotFoundPage /> },
    ],
  },
];

export function createAppRouter() {
  return createBrowserRouter(routes);
}
