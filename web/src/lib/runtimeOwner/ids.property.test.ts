import { describe, expect, it, vi } from "vitest";
import { newPermissionRequestID, newSteerRequestID } from "./ids";

function expectUniqueBatch(factory: () => string, prefix: string, size: number) {
  const ids = new Set<string>();
  for (let index = 0; index < size; index += 1) {
    const id = factory();
    expect(id).not.toBe("");
    if (prefix) expect(id.startsWith(prefix)).toBe(true);
    expect(ids.has(id)).toBe(false);
    ids.add(id);
  }
}

describe("runtime owner request id properties", () => {
  it("native crypto identifiers stay nonempty prefixed and unique across a batch", () => {
    expectUniqueBatch(newSteerRequestID, "", 500);
    expectUniqueBatch(newPermissionRequestID, "permission-", 500);
  });

  it("fallback identifiers stay nonempty prefixed and unique across a batch", () => {
    vi.stubGlobal("crypto", undefined);
    try {
      expectUniqueBatch(newSteerRequestID, "steer-", 500);
      expectUniqueBatch(newPermissionRequestID, "permission-steer-", 500);
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
