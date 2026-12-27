import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Avatar } from "./Avatar";

describe("Avatar (W-PH1)", () => {
  it("renders initials derived from name when photoUrl is empty", () => {
    const { container } = render(<Avatar id="actor-1" name="Sara Coach" photoUrl="" />);
    expect(container.textContent).toBe("SC");
  });

  it("renders img element when photoUrl is set", () => {
    render(<Avatar id="actor-1" name="Sara Coach" photoUrl="https://example.com/sara.jpg" />);
    const img = screen.getByRole("img", { name: "Sara Coach photo" });
    expect(img).toHaveAttribute("src", "https://example.com/sara.jpg");
  });
});
