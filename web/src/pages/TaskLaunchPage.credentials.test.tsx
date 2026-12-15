import { screen, within } from "@testing-library/react";
import { expect, it } from "vitest";
import { mockApi } from "@/test/mockApi";
import { codexPlugin, mimoProvider, renderPage } from "@/test/taskLaunchTestHarness";

it.each([
  { globalDisabled: false, projectDisabled: true, scopeLabel: "Inherited" },
  { globalDisabled: true, projectDisabled: false, scopeLabel: "Project binding" },
])("shows the selected Model Provider key as configured via $scopeLabel", async ({ globalDisabled, projectDisabled, scopeLabel }) => {
  const ref = "LEGACY_CHECK_API_KEY";
  mockApi({
    "/api/runtime-plugins": { plugins: [codexPlugin] },
    "/api/model-providers": { providers: [{ ...mimoProvider, id: "legacy-check", name: "Legacy Check", api_key_env: ref }] },
    "/api/projects/project-1/credential-bindings": {
      bindings: [{ id: "local", credential_ref: ref, scope: "project", disabled: projectDisabled, source: { kind: "literal", value: "[configured]", destination_env: ref } }],
    },
    "/api/credential-bindings": {
      bindings: [{ id: "global", credential_ref: ref, scope: "global", disabled: globalDisabled, source: { kind: "literal", value: "[configured]", destination_env: ref } }],
    },
    "/api/projects/project-1": { id: "project-1", kind: "pentest", scope: {}, defaults: { runner: "sandbox" } },
  });
  renderPage();
  await screen.findByText(/Legacy Check ·/);
  const list = await screen.findByRole("list", { name: "Project credential bindings" });
  expect(await screen.findByText(/^configured$/i)).toBeInTheDocument();
  expect(within(list).getByRole("listitem")).toHaveTextContent(ref + scopeLabel);
  expect(screen.queryByText(/^not configured$/i)).not.toBeInTheDocument();
});

it("shows project binding metadata instead of shadowed global credentials", async () => {
  const binding = (ref: string, dest: string, scope = "global", disabled = false) => ({
    id: scope + ref, credential_ref: ref, scope, disabled,
    source: { kind: "literal", value: "[configured]", destination_env: dest },
  });
  mockApi({
    "/api/projects/project-1/credential-bindings": {
      bindings: [binding("override", "PROJECT_ENV", "project"), binding("mask", "MASKED_ENV", "project", true)],
    },
    "/api/credential-bindings": {
      bindings: [binding("override", "SHADOWED_ENV"), binding("mask", "MASKED_ENV"), binding("default", "GLOBAL_ENV")],
    },
  });
  renderPage();
  const list = await screen.findByRole("list", { name: "Project credential bindings" });
  expect(within(list).getByText("PROJECT_ENV")).toBeInTheDocument();
  expect(within(list).getByText("GLOBAL_ENV")).toBeInTheDocument();
  expect(within(list).getByText("Disabled")).toBeInTheDocument();
  expect(within(list).queryByText("SHADOWED_ENV")).not.toBeInTheDocument();
  expect(within(list).queryByText("[configured]")).not.toBeInTheDocument();
});
