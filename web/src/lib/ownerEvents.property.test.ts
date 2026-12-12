import { describe, expect, it } from "vitest";
import { mergeTranscriptEntries } from "./ownerEvents";
import type { TaskTranscriptEntry } from "./api";

function randomStream(seed: number) {
  let state = seed >>> 0;
  return () => {
    state = (state * 1664525 + 1013904223) >>> 0;
    return state / 0x100000000;
  };
}

function entry(id: string, seq: number): TaskTranscriptEntry {
  return { id, seq, continuation: 1, kind: "message", role: "assistant", text: `${id}-${seq}`, created_at: "2026-01-01T00:00:00Z" };
}

describe("transcript merge properties", () => {
  it("deduplicates stable ids, keeps order, and retains only visible new deltas", () => {
    for (let seed = 1; seed <= 150; seed += 1) {
      const random = randomStream(seed * 9973);
      const existing: TaskTranscriptEntry[] = [];
      let seq = 0;
      const existingCount = Math.floor(random() * 8);
      for (let index = 0; index < existingCount; index += 1) {
        seq += 1 + Math.floor(random() * 3);
        existing.push(entry(`existing-${index}`, seq));
      }
      const maxExisting = existing.length ? existing[existing.length - 1]!.seq : 0;
      const delta: TaskTranscriptEntry[] = [];
      const deltaCount = Math.floor(random() * 10);
      for (let index = 0; index < deltaCount; index += 1) {
        const reuse = existing.length > 0 && random() < 0.45;
        const id = reuse ? existing[Math.floor(random() * existing.length)]!.id : `delta-${index}`;
        const deltaSeq = Math.max(1, maxExisting - 2 + Math.floor(random() * 8));
        delta.push(entry(id, deltaSeq));
      }
      delta.sort((left, right) => left.seq - right.seq);
      const merged = mergeTranscriptEntries(existing, delta);
      const ids = merged.map((item) => item.id);
      expect(new Set(ids).size).toBe(ids.length);
      expect(ids.filter((id) => existing.some((item) => item.id === id))).toEqual(existing.map((item) => item.id));
      const expectedIDs = new Set(existing.map((item) => item.id));
      for (const item of delta) {
        if (expectedIDs.has(item.id) || item.seq > maxExisting) expectedIDs.add(item.id);
      }
      expect(new Set(ids)).toEqual(expectedIDs);
      const existingIDs = new Set(existing.map((item) => item.id));
      const expectedAppended: string[] = [];
      const queued = new Set<string>();
      for (const item of delta) {
        if (existingIDs.has(item.id) || item.seq <= maxExisting || queued.has(item.id)) continue;
        queued.add(item.id);
        expectedAppended.push(item.id);
      }
      expect(ids.filter((id) => !existingIDs.has(id))).toEqual(expectedAppended);
      const inputIDs = new Set([...existing, ...delta].map((item) => item.id));
      expect(ids.every((id) => inputIDs.has(id))).toBe(true);
    }
  });
});
