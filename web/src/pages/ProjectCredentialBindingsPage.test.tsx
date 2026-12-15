import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Link, MemoryRouter, Route, Routes } from "react-router-dom";
import { expect, it, vi } from "vitest";
import { mockApi } from "@/test/mockApi";
import { ProjectCredentialBindingsPage } from "./CredentialBindingsPage";

it.each([
  { destination: "EXAMPLE_PROVIDER_API_KEY", providerKey: "EXAMPLE_PROVIDER_API_KEY" },
  { destination: "ANTHROPIC_API_KEY", providerKey: "EXAMPLE_PROVIDER_API_KEY" },
  { destination: "ANTHROPIC_AUTH_TOKEN", providerKey: "EXAMPLE_PROVIDER_API_KEY" },
])("shows protected global $destination as read-only and lets operators delete an existing override", async ({ destination, providerKey }) => {
  const inherited = {
    id: "global", credential_ref: "provider-alias", scope: "global",
    source: { kind: "literal", value: "[configured]", destination_env: destination },
  };
  const path = "/api/projects/first/credential-bindings";
  const local = { ...inherited, id: "legacy", scope: "project", source: { ...inherited.source, destination_env: "OTHER_ENV" } };
  const api = mockApi({
    "/api/credential-bindings": { bindings: [inherited] },
    "/api/model-providers": { providers: [{ id: "example", api_key_env: providerKey }] },
  });
  let deleted = false;
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    if (String(input) === path) return Response.json({ bindings: deleted ? [] : [local] });
    if (String(input) === path + "/legacy" && init?.method === "DELETE") {
      deleted = true;
      return new Response(null, { status: 204 });
    }
    return api(input);
  });
  vi.stubGlobal("fetch", fetchMock);
  render(
    <MemoryRouter initialEntries={["/projects/first/credentials"]}>
      <Routes>
        <Route path="/projects/:projectId/credentials" element={<ProjectCredentialBindingsPage />} />
      </Routes>
    </MemoryRouter>,
  );
  expect(await screen.findByTestId("credential-row-global")).toHaveTextContent("Inherited");
  const localRow = screen.getByTestId("credential-row-legacy");
  expect(localRow).toHaveTextContent("Project binding");
  const user = userEvent.setup();
  await user.click(within(screen.getByTestId("credential-row-global")).getByRole("button", { name: "View provider-alias binding" }));
  expect(screen.getByText("Managed globally")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Override for this project" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Disable for this project" })).not.toBeInTheDocument();
  expect(within(localRow).queryByRole("button", { name: "Edit provider-alias binding" })).not.toBeInTheDocument();
  await user.click(within(localRow).getByRole("button", { name: "View provider-alias binding" }));
  const details = screen.getByRole("region", { name: "Credential details" });
  expect(within(details).getByText("Read-only project binding")).toBeInTheDocument();
  expect(within(details).queryByRole("button", { name: "More" })).not.toBeInTheDocument();
  expect(within(details).queryByRole("button", { name: "Disable for this project" })).not.toBeInTheDocument();
  expect(within(details).getByRole("button", { name: "Delete binding" })).toBeInTheDocument();
  await user.click(within(localRow).getByRole("button", { name: "Delete provider-alias binding" }));
  await user.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Delete" }));
  expect(await screen.findByTestId("credential-row-global")).toHaveTextContent("Inherited");
  expect(screen.queryByTestId("credential-row-legacy")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "New binding" }));
  await user.type(screen.getByLabelText("Credential reference"), "provider-alias");
  await user.type(screen.getByLabelText("Secret value"), "fake-project-value");
  await user.type(screen.getByLabelText("Runtime environment variable name"), "OTHER_ENV");
  await user.click(screen.getByRole("button", { name: "Create binding" }));
  expect(screen.getByText("Model Provider and runtime authentication credentials are managed globally.")).toBeInTheDocument();
  expect(fetchMock.mock.calls.filter(([, init]) => init?.method).map(([url, init]) => [url, init?.method]))
    .toEqual([[path + "/legacy", "DELETE"]]);
});

it("manages isolated project overrides and restores inheritance", async () => {
  const path = "/api/projects/first/credential-bindings";
  const global = {
    id: "global", credential_ref: "example", scope: "global",
    source: { kind: "literal", value: "[configured]", destination_env: "EXAMPLE" },
  };
  let local: Record<string, unknown> | undefined;
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (url.endsWith(path) && init?.method === "PUT") {
      const data = JSON.parse(String(init.body));
      local = { ...data, id: "local", scope: "project", scope_id: "first",
        source: data.source.kind === "literal" ? { ...data.source, value: "[configured]" } : data.source };
    }
    if (url.endsWith(path + "/local") && init?.method === "DELETE") {
      local = undefined;
      return new Response(null, { status: 204 });
    }
    const body = url.endsWith(path) ? { bindings: local ? [local] : [] }
      : url.endsWith("/api/credential-bindings") ? { bindings: [global] } : {};
    return Response.json(body);
  });
  vi.stubGlobal("fetch", fetchMock);
  render(
    <MemoryRouter initialEntries={["/projects/first/credentials"]}>
      <Link to="/projects/second/credentials">Switch project</Link>
      <Routes>
        <Route path="/projects/:projectId/credentials" element={<ProjectCredentialBindingsPage />} />
      </Routes>
    </MemoryRouter>,
  );
  const user = userEvent.setup();
  expect(await screen.findByRole("link", { name: "Credentials" })).toHaveAttribute("aria-current", "page");
  expect(await screen.findByTestId("credential-row-global")).toHaveTextContent("Inherited");
  expect(screen.queryByRole("button", { name: "Delete example binding" })).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Override for this project" }));
  expect(screen.getByLabelText("Credential reference")).toHaveValue("example");
  expect(screen.getByLabelText("Secret value")).toHaveValue("");
  await user.type(screen.getByLabelText("Secret value"), "fake-project-value");
  await user.click(screen.getByRole("button", { name: "Create binding" }));
  expect(await screen.findByTestId("credential-row-local")).toHaveTextContent("Project binding");
  expect(screen.queryByText("fake-project-value")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Disable for this project" }));
  expect(await screen.findByTestId("credential-row-local")).toHaveTextContent("Disabled");
  await user.click(screen.getByRole("button", { name: "Delete example binding" }));
  await user.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Delete" }));
  expect(await screen.findByTestId("credential-row-global")).toHaveTextContent("Inherited");
  await user.click(screen.getByRole("button", { name: "Disable for this project" }));
  expect(await screen.findByTestId("credential-row-local")).toHaveTextContent("Disabled");
  await user.click(screen.getByRole("link", { name: "Switch project" }));
  expect(await screen.findByTestId("credential-row-global")).toHaveTextContent("Inherited");
  expect(screen.queryByTestId("credential-row-local")).not.toBeInTheDocument();
  const writes = fetchMock.mock.calls.filter(([, init]) => init?.method === "PUT" || init?.method === "DELETE");
  expect(writes.map(([url, init]) => [url, init?.method])).toEqual([
    [path, "PUT"], [path, "PUT"], [path + "/local", "DELETE"], [path, "PUT"],
  ]);
});
