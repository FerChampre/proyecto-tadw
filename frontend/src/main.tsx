import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { RouterProvider } from "react-router";
import { AppProviders } from "./AppProviders";
import { createQueryClient } from "./api/queryClient";
import { defaultConfig } from "./config";
// Archivo variable con los ejes de peso y ancho, servida desde el mismo origen (spec §5.3, F30).
import "@fontsource-variable/archivo/wdth.css";
import "./index.css";
import { createAppRouter } from "./router";

const queryClient = createQueryClient(defaultConfig);
const router = createAppRouter();

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <AppProviders queryClient={queryClient} config={defaultConfig}>
      <RouterProvider router={router} />
    </AppProviders>
  </StrictMode>,
);
