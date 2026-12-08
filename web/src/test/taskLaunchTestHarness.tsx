import { render, screen, waitFor } from "@testing-library/react";
import { StrictMode } from "react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { expect } from "vitest";
import { TaskLaunchPage } from "@/pages/TaskLaunchPage";

export const codexPlugin = {
  schema_version: 1,
  id: "codex",
  name: "Codex",
  binary: { default: "codex" },
  capabilities: { sandbox: true, host: true, mcp_config: true, streaming_transcript: true, resume: true },
  model_provider: {
    requirement: "required",
    supported_protocols: ["openai_responses"],
    protocol_preference: ["openai_responses"],
  },
  profile_schema: { fields: [] },
  config_projection: { primitive: "codex_home" },
  launch: { args: ["codex"] },
  transcript: { parser: "codex_json" },
};

export const mimoProvider = {
  id: "mimo",
  name: "MiMo",
  base_url: "https://api.example.test/v1",
  protocols: ["openai_responses"],
  api_key_env: "MIMO_API_KEY",
  catalog: { manual: ["mimo-v2.5-pro"], default_model: "mimo-v2.5-pro" },
};

export const piPlugin = {
  ...codexPlugin,
  id: "pi",
  name: "Pi",
  model_provider: {
    requirement: "required",
    supported_protocols: ["anthropic_messages"],
    protocol_preference: ["anthropic_messages"],
  },
};

export const anthropicProvider = {
  id: "anthropic",
  name: "Anthropic",
  base_url: "https://api.anthropic.com",
  protocols: ["anthropic_messages"],
  api_key_env: "ANTHROPIC_API_KEY",
  catalog: { default_model: "claude-sonnet-4" },
};

export const piPreset = {
  id: "pi-preset",
  name: "Pi Default Preset",
  provider: "pi",
  fields: { model_provider_id: "anthropic" },
  created_at: "",
  updated_at: "",
};

export const codexPreset = {
  id: "codex-preset",
  name: "Codex MCP Preset",
  provider: "codex",
  fields: { model_provider_id: "mimo", model_override: "mimo-v2.5-pro" },
  created_at: "",
  updated_at: "",
};

export const legacyCodexPreset = {
  id: "legacy-preset",
  name: "Legacy Codex Preset",
  provider: "codex",
  fields: {
    model: "gpt-5",
    endpoint: "https://legacy.example.test/v1",
    default_runner: "sandbox",
  },
  created_at: "",
  updated_at: "",
};

export const autoResolvedProfile = {
  id: "resolved-profile",
  name: "Codex · MiMo",
  provider: "codex",
  kind: "launch_resolve",
  fields: { model_provider_id: "mimo", model_override: "mimo-v2.5-pro" },
  created_at: "",
  updated_at: "",
};

export function renderPage(path = "/projects/project-1/tasks/new") {
  return render(
    <StrictMode>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/projects/:projectId/tasks/new" element={<TaskLaunchPage />} />
          <Route path="/projects/:projectId/tasks/:taskId" element={<div>Task detail</div>} />
        </Routes>
      </MemoryRouter>
    </StrictMode>,
  );
}

export async function waitForPentestTaskType() {
  const field = await screen.findByLabelText("Task type");
  await waitFor(() => expect(field).toHaveTextContent("Pentest"));
}
