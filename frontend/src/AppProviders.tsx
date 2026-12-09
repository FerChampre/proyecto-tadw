import { QueryClientProvider, type QueryClient } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { ConfigProvider, type AppConfig } from "./config";
import { LangProvider } from "./i18n/LangProvider";
import { ActiveUserProvider } from "./state/activeUser";
import { StatusProvider } from "./state/status";
import { ToastProvider } from "./state/toasts";

/**
 * Proveedores de la aplicación, en orden de dependencia: `QueryClient` → `Config` → `Lang` →
 * `Toasts` → `Status` → `ActiveUser`. Los comparten `main.tsx` y `test/render.tsx`, así los tests
 * de nivel 2 montan exactamente lo mismo.
 *
 * El idioma sale de la cookie `lang`, no del router (cambio 01, plan §4.2).
 */
export function AppProviders({
  queryClient,
  config,
  children,
}: {
  queryClient: QueryClient;
  config: AppConfig;
  children: ReactNode;
}) {
  return (
    <QueryClientProvider client={queryClient}>
      <ConfigProvider config={config}>
        <LangProvider>
          <ToastProvider>
            <StatusProvider>
              <ActiveUserProvider>{children}</ActiveUserProvider>
            </StatusProvider>
          </ToastProvider>
        </LangProvider>
      </ConfigProvider>
    </QueryClientProvider>
  );
}
