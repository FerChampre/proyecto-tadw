import { describe, expect, it } from "vitest";
import { parsePage } from "./pageParam";

describe("parsePage", () => {
  it("acepta solo enteros positivos seguros", () => {
    expect(parsePage(null)).toBe(1);
    expect(parsePage(" 4 ")).toBe(4);
    expect(parsePage("4.0")).toBe(1);
    expect(parsePage(String(Number.MAX_SAFE_INTEGER))).toBe(Number.MAX_SAFE_INTEGER);
    for (const bad of ["0", "-2", "abc", "1.5", "", "2abc", "1e3", String(Number.MAX_SAFE_INTEGER + 2)]) {
      expect(parsePage(bad), bad).toBe(1);
    }
  });
});
