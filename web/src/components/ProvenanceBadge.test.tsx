import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ProvenanceBadge, type Provenance } from "./ProvenanceBadge";

describe("ProvenanceBadge (W-6, R-P3)", () => {
  const cases: Array<{ name: string; provenance: Provenance; expectAI: boolean }> = [
    {
      name: "human author",
      provenance: {
        author: { id: "u-1", display_name: "Sara", kind: "human" },
        ai_involved: false,
        approved_by: null,
        edited_before_approval: false,
        label: "Sara",
      },
      expectAI: false,
    },
    {
      name: "AI coach",
      provenance: {
        author: { id: "a-1", display_name: "Max", kind: "agent" },
        ai_involved: true,
        approved_by: null,
        edited_before_approval: false,
        label: "Max (AI coach)",
      },
      expectAI: true,
    },
    {
      name: "approved AI draft",
      provenance: {
        author: { id: "a-2", display_name: "Helper", kind: "agent" },
        ai_involved: true,
        approved_by: { id: "u-1", display_name: "Sara" },
        edited_before_approval: false,
        label: "Drafted by AI, approved by Sara",
      },
      expectAI: true,
    },
    {
      name: "edited and approved AI draft",
      provenance: {
        author: { id: "a-2", display_name: "Helper", kind: "agent" },
        ai_involved: true,
        approved_by: { id: "u-1", display_name: "Sara" },
        edited_before_approval: true,
        label: "Drafted by AI, edited and approved by Sara",
      },
      expectAI: true,
    },
    {
      name: "system message",
      provenance: {
        author: null,
        ai_involved: false,
        approved_by: null,
        edited_before_approval: false,
        label: "Spotter",
      },
      expectAI: false,
    },
  ];

  for (const tc of cases) {
    it(`renders R-P3 label verbatim for ${tc.name}: "${tc.provenance.label}"`, () => {
      render(<ProvenanceBadge provenance={tc.provenance} />);
      expect(screen.getByText(tc.provenance.label)).toBeInTheDocument();
      if (tc.expectAI) {
        expect(screen.getByLabelText("AI involved")).toBeInTheDocument();
      } else {
        expect(screen.queryByLabelText("AI involved")).not.toBeInTheDocument();
      }
    });
  }
});
