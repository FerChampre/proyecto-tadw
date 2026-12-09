import { QueryClient } from "@tanstack/react-query";
import type { AppConfig } from "../config";
import { isRetryable, type ApiError } from "./client";

// Los `queryFn` y `mutationFn` de la aplicación solo lanzan `ApiError` (`apiFetch`), así que
// `error` y `failureReason` quedan tipados como `ApiError` en todos los hooks.
declare module "@tanstack/react-query" {
  interface Register {
    defaultError: ApiError;
  }
}

/**
 * `QueryClient` de la aplicación (plan §3.2). Las lecturas se reintentan solas, dos veces,
 * ante `503 dependency_unavailable` o red caída, antes de mostrar el error (spec §12). Las
 * escrituras no se reintentan. Los tests usan el mismo cliente con intervalos chicos.
 */
export function createQueryClient(config: Pick<AppConfig, "readRetryBaseMs">): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: (failureCount, error) => isRetryable(error) && failureCount < 2,
        retryDelay: (attempt) => config.readRetryBaseMs * 2 ** attempt,
        staleTime: 30_000,
        refetchOnWindowFocus: false,
      },
      mutations: {
        retry: false,
      },
    },
  });
}
