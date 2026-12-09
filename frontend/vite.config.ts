/// <reference types="vitest/config" />
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

/**
 * Precarga del archivo principal de la fuente (cambio 01, spec §7 Q3/Q9, plan §5): el subconjunto
 * latino de Archivo con el eje de ancho. Así el navegador lo pide junto con el HTML, en vez de
 * esperar a leer el CSS, y el cambio de fuente (`font-display: swap`) llega antes. Solo se precarga
 * ese archivo: los de otros alfabetos se bajan solo si una página los usa (`unicode-range`).
 */
function preloadMainFont(): Plugin {
  return {
    name: "dcic-flix26:preload-main-font",
    apply: "build",
    transformIndexHtml: {
      order: "post",
      handler(_html, context) {
        const font = Object.values(context.bundle ?? {}).find((output) => /archivo-latin-wdth-normal[^/]*\.woff2$/.test(output.fileName));
        if (!font) return [];
        return [
          {
            tag: "link",
            attrs: { rel: "preload", as: "font", type: "font/woff2", href: `/${font.fileName}`, crossorigin: "" },
            injectTo: "head",
          },
        ];
      },
    },
  };
}

// Build, servidor de desarrollo y tests de niveles 1 y 2 (plan §2 y §7).
export default defineConfig({
  plugins: [react(), tailwindcss(), preloadMainFont()],
  server: {
    // En desarrollo, /api va al frontend del compose, que a su vez lo reenvía al backend (plan §7).
    proxy: {
      "/api": { target: "http://localhost:8080", changeOrigin: true },
    },
  },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/test/setup.ts"],
    include: ["src/**/*.test.{ts,tsx}"],
    // Fechas deterministas: la "hora local" de los tests es la de Argentina (spec Q4).
    env: { TZ: "America/Argentina/Buenos_Aires" },
    restoreMocks: true,
    unstubGlobals: true,
  },
});
