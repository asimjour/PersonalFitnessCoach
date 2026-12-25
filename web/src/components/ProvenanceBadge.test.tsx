import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ProvenanceBadge, type Provenance } from "./ProvenanceBadge";

describe("ProvenanceBadge (W-6)", () => {
  it("renders server label verbatim without AI badge for human content", () => {
    const provenance: Provenance = {
      author: { id: "11111111-1111-4111-8111-111111111111", display_name: "Sara", kind: "human" },
      ai_involved: false,
      approved_by: null,
      edited_before_approval: false,
      label: "Sara",
    };
    render(<ProvenanceBadge provenance={provenance} />);
    expect(screen.getByText("Sara")).toBeInTheDocument();
    expect(screen.queryByText("AI")).not.toBeInTheDocument();
  });

  it("renders AI badge alongside verbatim server label when ai_involved is true", () => {
    const provenance: Provenance = {
      author: {
        id: "22222222-2222-4222-8222-222222222222",
        display_name: "Assistant",
        kind: "agent",
      },
      ai_involved: true,
      approved_by: { id: "11111111-1111-4111-8111-111111111111", display_name: "Sara" },
      edited_before_approval: true,
      label: "Drafted by AI, edited and approved by Sara",
    };
    render(<ProvenanceBadge provenance={provenance} />);
    expect(screen.getByText("AI")).toBeInTheDocument();
    expect(screen.getByText("Drafted by AI, edited and approved by Sara")).toBeInTheDocument();
  });
});
