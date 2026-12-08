import { describe, it, expect } from "vitest";
import { render } from "@testing-library/react";
import { Logo, LogoWordmark } from "./Logo";

describe("Logo", () => {
  it("renders the white pixel panda SVG with primary-themed code glyph", () => {
    const { getByRole } = render(<Logo />);
    const svg = getByRole("img", { name: /cyberpenda/i });
    expect(svg.tagName.toLowerCase()).toBe("svg");
    expect(svg).toHaveAttribute("viewBox", "0 0 27 27");
    expect(svg.querySelector('path[fill="#FFFFFF"]')).not.toBeNull();
    expect(svg.querySelector('path[fill="hsl(var(--primary))"]')).not.toBeNull();
    expect(svg.querySelector('path[fill="#8A38F2"]')).not.toBeNull();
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

describe("LogoWordmark", () => {
  it("renders the pixel-art wordmark SVG as decorative currentColor artwork", () => {
    const { container } = render(<LogoWordmark className="h-[19px]" />);
    const svg = container.querySelector("svg");
    expect(svg).not.toBeNull();
    expect(svg).toHaveAttribute("aria-hidden", "true");
    expect(svg).toHaveAttribute("viewBox", "0 0 70 11");
    expect(svg?.querySelector('path[fill="currentColor"]')).not.toBeNull();
  });
});
