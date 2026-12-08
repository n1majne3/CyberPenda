import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { codexPlugin, mimoProvider, autoResolvedProfile, renderPage, waitForPentestTaskType } from "@/test/taskLaunchTestHarness";

describe("TaskLaunchPage recovery and attachments", () => {
  it("explains unavailable launch actions with visible text", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = typeof input === "string" ? input : input.toString();
        if (url.includes("/api/runtime-plugins")) {
          return Promise.resolve(
            new Response(JSON.stringify({ plugins: [codexPlugin] }), {
              status: 200,
              headers: { "Content-Type": "application/json" },
            }),
          );
        }
        if (url.includes("/api/model-providers")) {
          return Promise.resolve(
            new Response(JSON.stringify({ providers: [] }), {
              status: 200,
              headers: { "Content-Type": "application/json" },
            }),
          );
        }
        if (url.includes("/api/runtime-profiles")) {
          return Promise.resolve(
            new Response(JSON.stringify({ profiles: [] }), {
              status: 200,
              headers: { "Content-Type": "application/json" },
            }),
          );
        }
        if (url.includes("/api/projects/project-1")) {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                id: "project-1",
                name: "Acme",
                description: "",
                scope: {},
                defaults: { runner: "sandbox" },
                created_at: "",
                updated_at: "",
              }),
              { status: 200, headers: { "Content-Type": "application/json" } },
            ),
          );
        }
        return Promise.resolve(
          new Response(JSON.stringify({}), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }),
    );

    renderPage();

    expect(await screen.findByText("No compatible providers")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Launch/i })).toBeDisabled();
    expect(await screen.findByText(/Select a compatible model provider/i)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /set up model provider/i })).toHaveAttribute("href", "/model-providers");
    expect(screen.getByRole("link", { name: /set up model provider/i })).toHaveAttribute("target", "_blank");
  });

  it("keeps the provider recovery path visible when compatible providers have no models", async () => {
    vi.stubGlobal("fetch", vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.includes("/api/runtime-plugins")) return Promise.resolve(new Response(JSON.stringify({ plugins: [codexPlugin] })));
      if (url.includes("/api/model-providers")) return Promise.resolve(new Response(JSON.stringify({ providers: [{ ...mimoProvider, id: "incomplete", name: "Incomplete", catalog: {} }] })));
      if (url.includes("/api/runtime-profiles")) return Promise.resolve(new Response(JSON.stringify({ profiles: [] })));
      if (url.includes("/api/projects/project-1")) return Promise.resolve(new Response(JSON.stringify({ id: "project-1", kind: "pentest", scope: {}, defaults: { runner: "sandbox" }, created_at: "", updated_at: "" })));
      return Promise.resolve(new Response(JSON.stringify({})));
    }));

    renderPage();

    expect(await screen.findByText("No model provider is ready for this runtime")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /set up model provider/i })).toBeInTheDocument();
    expect(screen.getByLabelText("Model provider")).toHaveValue("");
  });

  it("refreshes model providers when the operator returns to the launch tab", async () => {
    let providers: unknown[] = [];
    vi.stubGlobal("fetch", vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.includes("/api/runtime-plugins")) return Promise.resolve(new Response(JSON.stringify({ plugins: [codexPlugin] })));
      if (url.includes("/api/model-providers")) return Promise.resolve(new Response(JSON.stringify({ providers })));
      if (url.includes("/api/runtime-profiles")) return Promise.resolve(new Response(JSON.stringify({ profiles: [] })));
      if (url.includes("/api/projects/project-1")) return Promise.resolve(new Response(JSON.stringify({ id: "project-1", kind: "pentest", scope: {}, defaults: { runner: "sandbox" }, created_at: "", updated_at: "" })));
      return Promise.resolve(new Response(JSON.stringify({})));
    }));

    renderPage();

    expect(await screen.findByText("No model provider is ready for this runtime")).toBeInTheDocument();
    providers = [{ ...mimoProvider, id: "incomplete", name: "Incomplete", catalog: {} }, mimoProvider];
    fireEvent.focus(window);

    expect(await screen.findByRole("option", { name: "MiMo" })).toBeInTheDocument();
    expect(screen.queryByText("No model provider is ready for this runtime")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Model provider")).toHaveValue("mimo");
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Inspect the target");
    expect(screen.getByRole("button", { name: /^Launch$/i })).toBeEnabled();
  });

  it("uploads attachments as multipart form-data on launch", async () => {
    let createBody: unknown = null;
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";
      if (url.includes("/api/runtime-plugins")) {
        return Promise.resolve(new Response(JSON.stringify({ plugins: [codexPlugin] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(new Response(JSON.stringify({ providers: [mimoProvider] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/runtime-profiles/resolve-launch") && method === "POST") {
        return Promise.resolve(new Response(JSON.stringify({
          profile_id: "resolved-profile",
          created: true,
          profile: autoResolvedProfile,
        }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/runtime-profiles")) {
        return Promise.resolve(new Response(JSON.stringify({ profiles: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/skills?")) {
        return Promise.resolve(new Response(JSON.stringify({ skills: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/projects/project-1/preflight") && method === "POST") {
        return Promise.resolve(new Response(JSON.stringify({ pass: true, checks: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/projects/project-1/tasks") && method === "POST") {
        createBody = init?.body;
        return Promise.resolve(new Response(JSON.stringify({ id: "task-1" }), {
          status: 201,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/projects/project-1")) {
        return Promise.resolve(new Response(JSON.stringify({
          id: "project-1",
          name: "Acme",
          description: "",
          scope: {},
          defaults: { runner: "sandbox" },
          created_at: "",
          updated_at: "",
        }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return Promise.resolve(new Response(JSON.stringify({}), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }));
    });
    vi.stubGlobal("fetch", fetchMock);

    renderPage();

    await waitForPentestTaskType();
    await userEvent.type(await screen.findByLabelText("What do you want to explore?"), "Run recon");
    const file = new File(["secret-notes"], "notes.txt", { type: "text/plain" });
    await userEvent.upload(screen.getByLabelText("Attachments"), file);
    expect(screen.getByText("notes.txt")).toBeInTheDocument();

    await waitFor(() => expect(screen.getByRole("button", { name: /launch/i })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));

    await waitFor(() => expect(createBody).toBeInstanceOf(FormData));
    const form = createBody as FormData;
    const payload = JSON.parse(String(form.get("payload"))) as { goal?: string };
    expect(payload.goal).toBe("Run recon");
    const uploaded = form.get("attachments") as File;
    expect(uploaded.name).toBe("notes.txt");
  });
});
