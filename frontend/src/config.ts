import { createContext, createElement, useContext, type ReactNode } from "react";

/**
 * Intervalos y tamaños de la aplicación (plan §3.3, spec F13). Los tests de nivel 2 los pisan
 * con valores de milisegundos mediante `ConfigProvider`, en vez de usar *fake timers*.
 */
export interface AppConfig {
  /** Consulta de `/api/status` mientras el estado de la sesión no es `indexed` o la última falló (spec §5). */
  statusFastMs: number;
  /** Consulta de `/api/status` con el estado de la sesión en `indexed` (spec §5). */
  statusSlowMs: number;
  /** Actualización del resumen de `/audit` mientras el estado no es `indexed` (spec §11, F12). */
  auditRefreshMs: number;
  /** Espera de la búsqueda del catálogo después de la última tecla (spec §7). */
  searchDebounceMs: number;
  /** Milisegundos por cada segundo de `Retry-After`: 1.000 en la aplicación (spec §10). */
  retryAfterUnitMs: number;
  /** `Retry-After` que se usa si la respuesta no lo trae (spec §10). */
  defaultRetryAfterS: number;
  /** Base del reintento de las lecturas: `base · 2^intento` (spec §12). */
  readRetryBaseMs: number;
  /** Cuánto se ve un aviso breve antes de cerrarse solo. */
  toastMs: number;
  pageSizes: {
    catalog: number;
    reviews: number;
    recommendations: number;
    similar: number;
    audit: number;
  };
  /** Máximo de coincidencias visibles en el selector de usuario (spec §6). */
  userSearchLimit: number;
}

export const defaultConfig: AppConfig = {
  statusFastMs: 3_000,
  statusSlowMs: 30_000,
  auditRefreshMs: 5_000,
  searchDebounceMs: 300,
  retryAfterUnitMs: 1_000,
  defaultRetryAfterS: 5,
  readRetryBaseMs: 1_000,
  toastMs: 6_000,
  pageSizes: {
    catalog: 24,
    reviews: 10,
    recommendations: 12,
    similar: 12,
    audit: 20,
  },
  userSearchLimit: 50,
};

const ConfigContext = createContext<AppConfig>(defaultConfig);

export function ConfigProvider({ config, children }: { config: AppConfig; children: ReactNode }) {
  return createElement(ConfigContext.Provider, { value: config }, children);
}

export function useConfig(): AppConfig {
  return useContext(ConfigContext);
}
