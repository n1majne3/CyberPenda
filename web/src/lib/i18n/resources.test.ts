import { describe, expect, it } from "vitest";
import i18n from "@/lib/i18n";
import { en, zhCN } from "./resources";

describe("translation resources", () => {
  it("keeps Chinese and English keys in parity", () => {
    expect(Object.keys(zhCN).sort()).toEqual(Object.keys(en).sort());
  });

  it("resolves pluralized project asset labels", () => {
    expect(i18n.t("projects.domainCount", { count: 1, lng: "en" })).toBe("1 domain");
    expect(i18n.t("projects.domainCount", { count: 2, lng: "en" })).toBe("2 domains");
    expect(i18n.t("projects.domainCount", { count: 2, lng: "zh-CN" })).toBe("2 个域名");
  });

  it("provides distinct Chinese translations for core navigation", () => {
    expect(zhCN["navigation.projects"]).not.toBe(en["navigation.projects"]);
    expect(zhCN["navigation.sessions"]).not.toBe(en["navigation.sessions"]);
  });
});
