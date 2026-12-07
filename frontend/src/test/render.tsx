import type { QueryClient } from "@tanstack/react-query";
import { act, render } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactElement } from "react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { AppProviders } from "../AppProviders";
import { createQueryClient } from "../api/queryClient";
import { defaultConfig, type AppConfig } from "../config";
import { writeLangCookie, type Lang } from "../i18n/lang";
import { routes } from "../router";
import { USER_STORAGE_KEY } from "../state/activeUser";
import { ElementHolder } from "./ElementHolder";

/**
 * Configuración de los tests de nivel 2: los mismos valores que la aplicación, pero con
 * intervalos de milisegundos (plan §3.3). Un "segundo" de `Retry-After` dura `retryAfterUnitMs`.
 */
const testConfig: AppConfig = {
  ...defaultConfig,
  statusFastMs: 25,
  statusSlowMs: 150,
  auditRefreshMs: 40,
  searchDebounceMs: 10,
  retryAfterUnitMs: 4,
  readRetryBaseMs: 1,
  toastMs: 60_000,
};

type TestConfigOverrides = Partial<Omit<AppConfig, "pageSizes">> & { pageSizes?: Partial<AppConfig["pageSizes"]> };

export interface RenderWithProvidersOptions {
  /** Ruta inicial cuando se renderiza un elemento suelto (por defecto `/`). Con una ruta como primer argumento, no se usa. */
  route?: string;
  /** Pisa valores de `testConfig`. */
  config?: TestConfigOverrides;
  /** Un `QueryClient` propio (por defecto, el de la aplicación con `gcTime: Infinity`). */
  queryClient?: QueryClient;
  /** Usuario activo guardado en `localStorage` antes de montar (`null` lo borra). */
  userId?: string | null;
  /**
   * Idioma de la interfaz (por defecto `"es"`): escribe la cookie `lang` antes de montar, así los
   * tests de la base siguen en español sin tocar sus rutas. Con `"en"` la borra. Con `null` no
   * la toca: para probar una cookie propia (`lang=fr`, L15) o la que dejó otro test. `setup.ts`
   * la borra después de cada test.
   */
  lang?: Lang | null;
}

function createTestQueryClient(config: AppConfig = testConfig): QueryClient {
  const client = createQueryClient(config);
  const defaults = client.getDefaultOptions();
  client.setDefaultOptions({ ...defaults, queries: { ...defaults.queries, gcTime: Infinity } });
  return client;
}

/**
 * Monta la aplicación con todos los proveedores (QueryClient, configuración de test, avisos,
 * estado del sistema y usuario activo) y un router en memoria.
 *
 * - `renderWithProviders("/movies/573a...")`: el árbol de rutas real (`router.tsx`), con
 *   `Layout` (encabezado, selector, banda de estado y avisos). Para tests de pantalla.
 * - `renderWithProviders(<Componente />, { route: "/?q=x" })`: solo el componente (sin
 *   `Layout`), dentro de un router en memoria en esa ruta. Para tests de componente.
 *
 * Antes de montar escribe la cookie `lang` según `options.lang` (por defecto `"es"`): la app
 * arranca en español (spec del cambio 01, plan §6). La URL nunca lleva el idioma.
 *
 * Devuelve lo de Testing Library más `user` (`userEvent.setup()`), `router`, `queryClient` y
 * `config`. Con un elemento, `rerender(nuevoElemento)` lo reemplaza sin perder los proveedores
 * ni la caché (el `rerender` de Testing Library los perdería).
 */
export function renderWithProviders(target: string | ReactElement, options: RenderWithProvidersOptions = {}) {
  const config: AppConfig = {
    ...testConfig,
    ...options.config,
    pageSizes: { ...testConfig.pageSizes, ...options.config?.pageSizes },
  };
  const queryClient = options.queryClient ?? createTestQueryClient(config);

  if (options.userId !== undefined) {
    if (options.userId === null) localStorage.removeItem(USER_STORAGE_KEY);
    else localStorage.setItem(USER_STORAGE_KEY, options.userId);
  }

  let setElement: ((element: ReactElement) => void) | undefined;
  const register = (set: (element: ReactElement) => void) => {
    setElement = set;
  };
  const lang = options.lang === undefined ? "es" : options.lang;
  if (lang !== null) writeLangCookie(lang);
  const router =
    typeof target === "string"
      ? createMemoryRouter(routes, { initialEntries: [target] })
      : createMemoryRouter([{ path: "*", element: <ElementHolder initial={target} register={register} /> }], {
          initialEntries: [options.route ?? "/"],
        });

  const user = userEvent.setup();
  const result = render(
    <AppProviders queryClient={queryClient} config={config}>
      <RouterProvider router={router} />
    </AppProviders>,
  );
  const rerender = (element: ReactElement) => {
    const set = setElement;
    if (!set) throw new Error("rerender solo funciona si se renderizó un elemento, no una ruta");
    act(() => set(element));
  };
  return { ...result, rerender, user, router, queryClient, config };
}

