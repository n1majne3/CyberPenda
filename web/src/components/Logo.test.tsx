import { describe, it, expect } from "vitest";
import { render } from "@testing-library/react";
import { Logo } from "./Logo";

describe("Logo", () => {
  it("renders the CyberPenda SVG mark using the primary theme color", () => {
    const { getByRole } = render(<Logo />);
    const svg = getByRole("img", { name: /cyberpenda/i });
    expect(svg.tagName.toLowerCase()).toBe("svg");
    expect(svg).toHaveAttribute("viewBox", "0 0 27 27");
    expect(svg.querySelector('path[fill="hsl(var(--primary))"]')).not.toBeNull();
  });

  it("respects a custom size", () => {
    const { getByRole } = render(<Logo className="h-8 w-8" />);
    expect(getByRole("img", { name: /cyberpenda/i })).toHaveClass("h-8", "w-8");
  });

  it("renders without crashing with a bordered variant", () => {
    const { container, getByRole } = render(<Logo bordered />);
    expect(container.firstChild).not.toBeNull();
    expect(getByRole("img", { name: /cyberpenda/i })).toBeInTheDocument();
  });

  it("applies the entrance spin class when spin is enabled", () => {
    const { getByRole } = render(<Logo spin />);
    expect(getByRole("img", { name: /cyberpenda/i })).toHaveClass("logo-entrance-spin");
  });
});
