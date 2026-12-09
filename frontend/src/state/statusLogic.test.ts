import { describe, expect, it } from "vitest";
import type { StatusResponse, SystemState } from "../api/types";
import { mergeSessionStatus, parseStatus, statusPollInterval } from "./statusLogic";

const status = (state: SystemState): StatusResponse => ({
  state,
  features: { vote: state === "curation_finished" || state === "indexed", recommendations: state === "indexed", chat: state === "indexed" },
});

const config = { statusFastMs: 3000, statusSlowMs: 30000 };

describe("estado más alto de la sesión (F19)", () => {
  it("sube con cada estado nuevo", () => {
    let session: StatusResponse | null = null;
    for (const state of ["initializing", "curation_started", "curation_finished", "indexed"] as const) {
      session = mergeSessionStatus(session, status(state));
      expect(session).toEqual(status(state));
    }
  });

  it("E8: un initializing después de indexed no baja el estado ni las features", () => {
    expect(mergeSessionStatus(status("indexed"), status("initializing"))).toEqual(status("indexed"));
    expect(mergeSessionStatus(status("curation_finished"), status("curation_started"))).toEqual(status("curation_finished"));
  });

  it("parseStatus valida el estado y normaliza las features", () => {
    expect(parseStatus({ state: "indexed", features: { vote: true, recommendations: true, chat: true } })).toEqual(status("indexed"));
    expect(parseStatus({ state: "curation_finished", features: null })).toEqual({ state: "curation_finished", features: { vote: false, recommendations: false, chat: false } });
    expect(parseStatus({ state: "weird" })).toBeNull();
    expect(parseStatus(null)).toBeNull();
  });
});

describe("intervalo de la consulta de /api/status (spec §5)", () => {
  it("cada 3 s hasta indexed y después cada 30 s", () => {
    expect(statusPollInterval(null, false, config)).toBe(3000);
    expect(statusPollInterval("initializing", false, config)).toBe(3000);
    expect(statusPollInterval("curation_started", false, config)).toBe(3000);
    expect(statusPollInterval("curation_finished", false, config)).toBe(3000);
    expect(statusPollInterval("indexed", false, config)).toBe(30000);
  });

  it("si la última consulta falló, vuelve a cada 3 s aunque la sesión esté en indexed", () => {
    expect(statusPollInterval("indexed", true, config)).toBe(3000);
  });
});
