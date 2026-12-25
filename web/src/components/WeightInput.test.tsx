import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { WeightInput } from "./WeightInput";

describe("WeightInput (W-M3)", () => {
  it("displays kg value converted to lb and emits kg on change", async () => {
    const user = userEvent.setup();
    const onChangeKg = vi.fn();

    render(<WeightInput label="Barbell weight" valueKg={100} unit="lb" onChangeKg={onChangeKg} />);

    const input = screen.getByLabelText("Barbell weight");
    expect(input).toHaveValue(220.5);

    await user.clear(input);
    await user.type(input, "225");

    const lastCall = onChangeKg.mock.calls.at(-1)?.[0] as number;
    expect(lastCall).toBeCloseTo(102.058, 3);
  });
});
