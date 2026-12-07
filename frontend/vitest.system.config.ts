import { defineConfig } from "vitest/config";

// Tests de nivel 4, integración con el sistema real (spec §14, plan §7): `npm run test:system`.
// Necesitan el compose levantado; `npm test` no los incluye (vite.config.ts solo mira `src/`).
// BASE_URL (por defecto http://localhost:8080) apunta al frontend publicado y
// COMPOSE_PROJECT_NAME (por defecto dcic-flix26) al proyecto de Compose, para N8.

// Vitest pisa process.env.BASE_URL en cada worker con el `base` de Vite ("/"), así que el
// valor de quien corre los tests se lee acá y les llega como SYSTEM_BASE_URL.
const baseUrl = process.env.SYSTEM_BASE_URL || process.env.BASE_URL || "http://localhost:8080";

export default defineConfig({
  test: {
    name: "system",
    environment: "node",
    env: { SYSTEM_BASE_URL: baseUrl },
    include: ["tests/system/**/*.test.ts"],
    globalSetup: ["./tests/system/globalSetup.ts"],
    setupFiles: ["./tests/system/setup.ts"],
    // Pedidos reales: la reseña de punta a punta espera hasta 60 s a que aparezca.
    testTimeout: 30_000,
    hookTimeout: 30_000,
    // De a un archivo: el sistema es compartido y la salida se lee mejor en orden.
    fileParallelism: false,
    reporters: ["verbose"],
  },
});
