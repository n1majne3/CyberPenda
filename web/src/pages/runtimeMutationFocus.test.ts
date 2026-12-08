import { describe, expect, it } from "vitest";
import type { RuntimeOwnerView } from "@/lib/runtimeOwner/types";
import { runtimeMutationFocusKey, type RuntimeMutationFocusRequest } from "./runtimeMutationFocus";

function owner(kind: "task" | "session", status: string): RuntimeOwnerView {
  return {
    kind,
    id: "owner-1",
    title: "Owner",
    status,
    runner: "host",
    runtimeProfileID: "profile-1",
    createdAt: "2026-08-01T00:00:00Z",
    updatedAt: "2026-08-01T00:01:00Z",
    capabilities: {
      projectChrome: kind === "task",
      rename: true,
      archive: kind === "session",
      restore: false,
      delete: false,
      finish: kind === "task",
      resumeWithoutMessage: kind === "task",
      attachments: kind === "session",
    },
  };
}

function request(operation: RuntimeMutationFocusRequest["operation"], outcome: RuntimeMutationFocusRequest["outcome"]): RuntimeMutationFocusRequest {
  return { operation, outcome };
}

describe("runtimeMutationFocusKey", () => {
  it("focuses native Resume after a Task stop succeeds", () => {
    expect(runtimeMutationFocusKey(request("stop", "success"), owner("task", "stopped"), true)).toBe("runtime-resume");
  });

  it("focuses the composer after a Session stop succeeds because resume needs a message", () => {
    expect(runtimeMutationFocusKey(request("stop", "success"), owner("session", "stopped"), false)).toBe("runtime-message-input");
  });

  it("focuses the composer after a resume succeeds", () => {
    expect(runtimeMutationFocusKey(request("resume", "success"), owner("task", "running"), true)).toBe("runtime-message-input");
  });

  it("restores the failed operation control", () => {
    expect(runtimeMutationFocusKey(request("stop", "failure"), owner("task", "running"), true)).toBe("runtime-stop");
    expect(runtimeMutationFocusKey(request("resume", "failure"), owner("task", "stopped"), true)).toBe("runtime-resume");
  });

  it("waits when the owner has not reached the resulting state", () => {
    expect(runtimeMutationFocusKey(request("stop", "success"), owner("task", "running"), true)).toBeNull();
    expect(runtimeMutationFocusKey(request("resume", "success"), owner("task", "stopped"), true)).toBeNull();
  });
});
