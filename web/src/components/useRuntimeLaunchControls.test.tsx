import { act, renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { useRuntimeLaunchControls } from "./useRuntimeLaunchControls";
import { codexPlugin, mimoProvider } from "@/test/taskLaunchTestHarness";

describe("useRuntimeLaunchControls", () => {
  it("keeps provider default as an absent override across launch load and focus refresh", async () => {
    const orderedProvider = {
      ...mimoProvider,
      catalog: { manual: ["catalog-first", "provider-default"], default_model: "provider-default" },
    };
    let providers = [orderedProvider];
    let providerRequests = 0;
    const fetchMock = vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.includes("/api/runtime-plugins")) {
        return Promise.resolve(new Response(JSON.stringify({ plugins: [codexPlugin] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/model-providers")) {
        providerRequests += 1;
        return Promise.resolve(new Response(JSON.stringify({ providers }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/runtime-profiles")) {
        return Promise.resolve(new Response(JSON.stringify({ profiles: [] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return Promise.resolve(new Response(JSON.stringify({}), { status: 200, headers: { "Content-Type": "application/json" } }));
    });
    vi.stubGlobal("fetch", fetchMock);

    const { result } = renderHook(() => useRuntimeLaunchControls());
    await waitFor(() => expect(result.current.form.modelProviderId).toBe("mimo"));
    expect(result.current.form.modelOverride).toBe("");
    expect(result.current.launchPayload()).not.toHaveProperty("model");

    act(() => result.current.updateModelProvider("mimo"));
    expect(result.current.form.modelOverride).toBe("");

    providers = [{
      ...orderedProvider,
      catalog: { manual: ["catalog-first", "provider-default", "provider-default-new"], default_model: "provider-default-new" },
    }];
    const beforeRefreshRequests = providerRequests;
    act(() => window.dispatchEvent(new Event("focus")));
    await waitFor(() => expect(providerRequests).toBeGreaterThan(beforeRefreshRequests));
    await waitFor(() => expect(result.current.form.modelOverride).toBe(""));
    expect(result.current.launchPayload()).not.toHaveProperty("model");

    act(() => result.current.setForm((current) => ({ ...current, modelOverride: "catalog-first" })));
    act(() => window.dispatchEvent(new Event("focus")));
    await waitFor(() => expect(providerRequests).toBeGreaterThan(beforeRefreshRequests + 1));
    expect(result.current.form.modelOverride).toBe("catalog-first");
    expect(result.current.launchPayload()).toMatchObject({ model: "catalog-first" });
  });

  it("requires an explicit model when the provider has no default", async () => {
    const noDefaultProvider = {
      ...mimoProvider,
      catalog: { manual: ["catalog-first"] },
    };
    const fetchMock = vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.includes("/api/runtime-plugins")) {
        return Promise.resolve(new Response(JSON.stringify({ plugins: [codexPlugin] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(new Response(JSON.stringify({ providers: [noDefaultProvider] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/runtime-profiles")) {
        return Promise.resolve(new Response(JSON.stringify({ profiles: [] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return Promise.resolve(new Response(JSON.stringify({}), { status: 200, headers: { "Content-Type": "application/json" } }));
    });
    vi.stubGlobal("fetch", fetchMock);

    const { result } = renderHook(() => useRuntimeLaunchControls());
    await waitFor(() => expect(result.current.form.modelProviderId).toBe("mimo"));
    expect(result.current.form.modelOverride).toBe("");
    expect(result.current.launchReady("inspect the target")).toBe(false);

    act(() => result.current.setForm((current) => ({ ...current, modelOverride: "catalog-first" })));
    expect(result.current.launchReady("inspect the target")).toBe(true);
  });

  it("uses a preset profile override when the provider has no default", async () => {
    const noDefaultProvider = {
      ...mimoProvider,
      catalog: { manual: ["catalog-first"] },
    };
    const withoutOverride = {
      id: "without-override", name: "Without override", provider: "codex",
      fields: { model_provider_id: "mimo" }, created_at: "", updated_at: "",
    };
    const withOverride = {
      ...withoutOverride, id: "with-override", name: "With override",
      fields: { model_provider_id: "mimo", model_override: "profile-model" },
    };
    const fetchMock = vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.includes("/api/runtime-plugins")) {
        return Promise.resolve(new Response(JSON.stringify({ plugins: [codexPlugin] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(new Response(JSON.stringify({ providers: [noDefaultProvider] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/runtime-profiles")) {
        return Promise.resolve(new Response(JSON.stringify({ profiles: [withoutOverride, withOverride] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return Promise.resolve(new Response(JSON.stringify({}), { status: 200, headers: { "Content-Type": "application/json" } }));
    });
    vi.stubGlobal("fetch", fetchMock);

    const { result } = renderHook(() => useRuntimeLaunchControls());
    await waitFor(() => expect(result.current.form.modelProviderId).toBe("mimo"));

    act(() => result.current.updatePreset("without-override"));
    expect(result.current.form.modelOverride).toBe("");
    expect(result.current.launchReady("inspect the target")).toBe(false);

    act(() => result.current.updatePreset("with-override"));
    expect(result.current.form.modelOverride).toBe("");
    expect(result.current.launchPayload()).not.toHaveProperty("model");
    expect(result.current.launchReady("inspect the target")).toBe(true);
  });

  it("does not apply a hidden blank custom sandbox network to Host launches", async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.includes("/api/runtime-plugins")) {
        return Promise.resolve(new Response(JSON.stringify({ plugins: [codexPlugin] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(new Response(JSON.stringify({ providers: [mimoProvider] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/runtime-profiles")) {
        return Promise.resolve(new Response(JSON.stringify({ profiles: [] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return Promise.resolve(new Response(JSON.stringify({}), { status: 200, headers: { "Content-Type": "application/json" } }));
    });
    vi.stubGlobal("fetch", fetchMock);

    const { result } = renderHook(() => useRuntimeLaunchControls());
    await waitFor(() => expect(result.current.form.runtime).toBe("codex"));

    act(() => result.current.setSandboxNetworkCustom(true));
    expect(result.current.launchReady("inspect the target")).toBe(false);

    act(() => result.current.setForm((current) => ({ ...current, runner: "host" })));
    expect(result.current.launchReady("inspect the target")).toBe(true);

    act(() => result.current.setForm((current) => ({ ...current, runner: "sandbox" })));
    expect(result.current.launchReady("inspect the target")).toBe(false);
  });
});
