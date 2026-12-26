export type WeightUnit = "kg" | "lb";

/** W-M3 conversion factor: 1 kg = 2.20462 lb. */
export const LB_PER_KG = 2.20462;

/** Convert a weight in kg to the user's preferred unit, rounded to 1 decimal place. */
export function kgToDisplayNumber(kg: number, unit: WeightUnit): number {
  const raw = unit === "lb" ? kg * LB_PER_KG : kg;
  const rounded = Math.round(raw * 10) / 10;
  return Object.is(rounded, -0) ? 0 : rounded;
}

/** Format a weight in kg as a display string (1 decimal, trailing ".0" dropped, W-M3). */
export function formatWeightValue(kg: number, unit: WeightUnit): string {
  const value = kgToDisplayNumber(kg, unit);
  const fixed = value.toFixed(1);
  return fixed.endsWith(".0") ? fixed.slice(0, -2) : fixed;
}

/** Format a weight in kg with unit suffix (e.g. "100 kg", "220.5 lb"). */
export function formatWeight(kg: number, unit: WeightUnit): string {
  return `${formatWeightValue(kg, unit)} ${unit}`;
}

/** Convert a user-entered weight in `unit` to kg for the API (rounded to 3 decimal places). */
export function displayToKg(value: number, unit: WeightUnit): number {
  const kg = unit === "lb" ? value / LB_PER_KG : value;
  const rounded = Math.round(kg * 1000) / 1000;
  return Object.is(rounded, -0) ? 0 : rounded;
}
