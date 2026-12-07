import { beforeEach, describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import i18n from "@/lib/i18n";
import { WorkspaceTopbar } from "./WorkspaceTopbar";
import { ThemeProvider } from "./ThemeProvider";

describe("WorkspaceTopbar i18n", () => {
  beforeEach(async () => {
    localStorage.clear();
    await i18n.changeLanguage("en");
  });

  it("renders workspace chrome in Chinese after language selection", async () => {
    const user = userEvent.setup();
    render(
      <MemoryRouter initialEntries={["/"]}>
        <ThemeProvider><WorkspaceTopbar navigationOpen={false} onToggleNavigation={() => {}} menuButtonRef={{ current: null }} /></ThemeProvider>
      </MemoryRouter>,
    );

    await user.selectOptions(screen.getByLabelText("Language"), "zh-CN");

    expect(await screen.findByText("工作区")).toBeInTheDocument();
    expect(screen.getByText("项目")).toBeInTheDocument();
  });
});
