import { screen, within } from "@testing-library/react";
import { expect, it } from "vitest";
import { mockApi } from "@/test/mockApi";
import { renderPage } from "@/test/taskLaunchTestHarness";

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
