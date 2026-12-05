import { vi } from "vitest";

type Routes = Record<string, unknown>;

const defaultSemanticHealth = {
  schema: "blackboard-health/v2",
  revision: 0,
  status: "healthy",
  attention: {
    bytes: 128,
    estimated_tokens: 32,
    state: "within_target",
    complete: true,
    launchable: true,
    consolidation_offered: false,
    consolidation_required: false,
  },
  anomalies: [],
  proposals: [],
};

export function mockApi(routes: Routes) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = typeof input === "string" ? input : input.toString();
    for (const [key, body] of Object.entries(routes)) {
      if (url.includes(key)) {
        return new Response(JSON.stringify(body), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      }
    }
    if (url.includes("/api/v2/") && url.includes("/blackboard/health")) {
      return new Response(JSON.stringify(defaultSemanticHealth), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    }
    return new Response(JSON.stringify({}), {
      status: 200,
      headers: { "Content-Type": "application/json" },
    });
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}
