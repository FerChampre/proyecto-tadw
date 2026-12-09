import { beforeAll, describe, expect, it, type TestContext } from "vitest";
import { containerIps, describeResult, dockerAvailability, execInService, serviceContainerId } from "./support/docker";
import { COMPOSE_PROJECT } from "./support/env";

/**
 * N8 (RF-CIC-05, enunciado §3): desde el contenedor `frontend` del compose, `mongo` no se
 * resuelve ni se alcanza por TCP. Se comprueba con `docker compose exec -T frontend` (la
 * imagen es nginx:alpine: `getent` y el `nc` de busybox). Antes, un control positivo: el
 * mismo contenedor sí resuelve y alcanza `backend`, así el fallo con `mongo` significa algo.
 */

const docker = dockerAvailability();
let frontendId: string | null = null;

function requireFrontend(ctx: TestContext): void {
  if (!docker.ok) ctx.skip(`N8 salteado: ${docker.reason}`);
  expect(
    frontendId,
    `no hay un contenedor del servicio frontend corriendo en el proyecto de Compose "${COMPOSE_PROJECT}" ` +
      "(COMPOSE_PROJECT_NAME elige otro proyecto)",
  ).not.toBeNull();
}

beforeAll(() => {
  if (docker.ok) frontendId = serviceContainerId("frontend");
});

describe("N8: el frontend no puede resolver ni alcanzar mongo (RF-CIC-05)", () => {
  it("N8 (control): el contenedor frontend resuelve backend y le abre una conexión TCP al 8000", (ctx) => {
    requireFrontend(ctx);
    const resolve = execInService("frontend", "getent hosts backend");
    expect(resolve.status, `getent hosts backend → ${describeResult(resolve)}`).toBe(0);
    expect(resolve.stdout).toMatch(/\bbackend\b/);
    const connect = execInService("frontend", "nc -z -w 2 backend 8000");
    expect(connect.status, `nc -z -w 2 backend 8000 → ${describeResult(connect)}`).toBe(0);
  });

  it("N8: resolver mongo falla (getent hosts mongo)", (ctx) => {
    requireFrontend(ctx);
    const result = execInService("frontend", "getent hosts mongo");
    expect(result.status, `el frontend resolvió mongo: ${describeResult(result)}`).not.toBe(0);
    expect(result.stdout.trim()).toBe("");
  });

  it("N8: una conexión TCP a mongo:27017 falla (nc -z -w 2 mongo 27017)", (ctx) => {
    requireFrontend(ctx);
    const result = execInService("frontend", "nc -z -w 2 mongo 27017");
    expect(result.status, `el frontend se conectó a mongo:27017: ${describeResult(result)}`).not.toBe(0);
  });

  it("N8: tampoco llega a la IP de mongo (aislamiento de red, no solo de DNS)", (ctx) => {
    requireFrontend(ctx);
    const mongoId = serviceContainerId("mongo");
    if (!mongoId) return ctx.skip(`no hay contenedor mongo en el proyecto "${COMPOSE_PROJECT}" para saber su IP`);
    const ips = containerIps(mongoId);
    expect(Object.keys(ips).length, "docker inspect no devolvió IPs de mongo").toBeGreaterThan(0);
    for (const [network, ip] of Object.entries(ips)) {
      expect(ip, "IP de docker inspect con un formato inesperado").toMatch(/^[0-9a-f.:]+$/i);
      const result = execInService("frontend", `nc -z -w 2 ${ip} 27017`);
      expect(result.status, `el frontend se conectó a mongo en ${network} (${ip}:27017): ${describeResult(result)}`).not.toBe(0);
    }
  });
});
