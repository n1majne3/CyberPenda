import { describe, expect, it } from "vitest";
import { normalizeLocale, resolveInitialLocale } from "./locale";

describe("locale resolution", () => {
  it("uses Chinese for Chinese browser locales", () => {
    expect(resolveInitialLocale(null, ["zh-CN", "en-US"])).toBe("zh-CN");
    expect(resolveInitialLocale(null, ["zh-Hant-TW"])).toBe("zh-CN");
  });

  it("uses English for English or unsupported browser locales", () => {
    expect(resolveInitialLocale(null, ["en-US"])).toBe("en");
    expect(resolveInitialLocale(null, ["fr-FR"])).toBe("en");
  });

  it("prefers a valid stored locale over the browser locale", () => {
    expect(resolveInitialLocale("en", ["zh-CN"])).toBe("en");
    expect(resolveInitialLocale("zh-CN", ["en-US"])).toBe("zh-CN");
  });

  it("ignores invalid stored locales", () => {
    expect(resolveInitialLocale("not-a-locale", ["zh-CN"])).toBe("zh-CN");
    expect(normalizeLocale("not-a-locale")).toBeNull();
  });
});
