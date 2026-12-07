import { spawnSync } from "node:child_process";
import { COMPOSE_PROJECT } from "./env";

/**
 * Acceso de solo lectura al compose levantado (N8): `docker compose -p <proyecto> exec -T`,
 * `ps` e `inspect`. Nunca levanta, detiene ni reconstruye nada.
 */
export interface CommandResult {
  /** Código de salida, o `null` si no terminó (timeout o no se pudo ejecutar). */
  status: number | null;
  stdout: string;
  stderr: string;
  error?: string;
}

function run(command: string, args: string[], timeoutMs = 20_000): CommandResult {
  const result = spawnSync(command, args, { encoding: "utf8", timeout: timeoutMs });
  return {
    status: result.status,
    stdout: result.stdout ?? "",
    stderr: result.stderr ?? "",
    error: result.error?.message,
  };
}

export type Availability = { ok: true } | { ok: false; reason: string };

/** Si hay un `docker` que responde (CLI instalado y daemon accesible). */
export function dockerAvailability(): Availability {
  const result = run("docker", ["version", "--format", "{{.Server.Version}}"], 10_000);
  if (result.status === 0) return { ok: true };
  const detail = result.error ?? (result.stderr.trim() || `salió con ${result.status}`);
  return { ok: false, reason: `docker no está disponible (${detail.split("\n")[0]})` };
}

/** ID del contenedor del servicio en el proyecto de Compose, o `null` si no está corriendo. */
export function serviceContainerId(service: string): string | null {
  const result = run("docker", ["compose", "-p", COMPOSE_PROJECT, "ps", "-q", service]);
  const id = result.stdout.trim().split("\n")[0]?.trim();
  return result.status === 0 && id ? id : null;
}

/** Ejecuta `sh -c script` dentro del contenedor del servicio. */
export function execInService(service: string, script: string, timeoutMs = 20_000): CommandResult {
  return run("docker", ["compose", "-p", COMPOSE_PROJECT, "exec", "-T", service, "sh", "-c", script], timeoutMs);
}

/** IPs del contenedor en cada red, como `{ "<proyecto>_data_net": "172.18.0.2" }`. */
export function containerIps(containerId: string): Record<string, string> {
  const result = run("docker", ["inspect", "--format", "{{json .NetworkSettings.Networks}}", containerId]);
  if (result.status !== 0) return {};
  const networks = JSON.parse(result.stdout) as Record<string, { IPAddress?: string }>;
  return Object.fromEntries(
    Object.entries(networks)
      .filter(([, network]) => network.IPAddress)
      .map(([name, network]) => [name, network.IPAddress as string]),
  );
}

/** Resumen de un comando para los mensajes de los `expect`. */
export function describeResult(result: CommandResult): string {
  const out = [result.stdout.trim(), result.stderr.trim()].filter(Boolean).join(" | ");
  return `salida ${result.status}${result.error ? ` (${result.error})` : ""}${out ? `: ${out}` : ""}`;
}
