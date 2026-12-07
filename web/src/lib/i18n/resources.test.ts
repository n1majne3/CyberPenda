import { describe, expect, it } from "vitest";
import { en, zhCN } from "./resources";

describe("translation resources", () => {
  it("keeps Chinese and English keys in parity", () => {
    expect(Object.keys(zhCN).sort()).toEqual(Object.keys(en).sort());
  });

  it("provides distinct Chinese translations for core navigation", () => {
    expect(zhCN["navigation.projects"]).not.toBe(en["navigation.projects"]);
    expect(zhCN["navigation.sessions"]).not.toBe(en["navigation.sessions"]);
  });
});
