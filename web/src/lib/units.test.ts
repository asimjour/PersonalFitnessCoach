import { describe, expect, it } from "vitest";
import { displayToKg, formatWeight, formatWeightValue, kgToDisplayNumber } from "./units";

describe("units (W-M3)", () => {
  it("formats kg with 1 decimal and drops trailing .0", () => {
    expect(formatWeightValue(100, "kg")).toBe("100");
    expect(formatWeightValue(102.5, "kg")).toBe("102.5");
    expect(formatWeight(80, "kg")).toBe("80 kg");
  });

  it("converts kg to lb using 1 kg = 2.20462 lb", () => {
    expect(kgToDisplayNumber(100, "lb")).toBe(220.5);
    expect(formatWeight(100, "lb")).toBe("220.5 lb");
    expect(formatWeightValue(0, "lb")).toBe("0");
  });

  it("converts user lb input back to kg accurately", () => {
    const kg = displayToKg(225, "lb");
    expect(kg).toBeCloseTo(102.058, 3);
    expect(formatWeightValue(kg, "lb")).toBe("225");
  });

  it("passes kg input through cleanly", () => {
    expect(displayToKg(62.5, "kg")).toBe(62.5);
  });
});
