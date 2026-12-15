import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { renderPage, stubTaskDetailApi } from "./TaskDetailPage.testSupport";

afterEach(() => {
  vi.restoreAllMocks();
});

it("clears a stale DSH effort in both the composer and the queued message", async () => {
  const { fetchMock } = stubTaskDetailApi({
    runtime_controls: {
      runtime_provider: "dsh", resume_available: true, queue_steer_available: true,
      turn_selection: { model_provider_id: "mimo", model: "mimo-v2-flash", reasoning_effort: "max" },
    },
  });
  const user = userEvent.setup();
  renderPage();
  await screen.findByRole("option", { name: "mimo-v2-flash" });
  const select = screen.getByRole<HTMLSelectElement>("combobox", { name: "Continuation reasoning effort" });
  expect(Array.from(select.options, (option) => option.value)).toEqual([""]);
  await user.type(screen.getByPlaceholderText("Focus on admin.example.com next…"), "Hello");
  await user.click(screen.getByRole("button", { name: /Resume and send/ }));
  await waitFor(() => {
    const call = fetchMock.mock.calls.find(([url]) => String(url).endsWith("/steer/queue"));
    expect(JSON.parse(String(call?.[1]?.body))).toMatchObject({ reasoning_effort: "" });
  });
});
