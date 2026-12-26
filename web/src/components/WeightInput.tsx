import { useEffect, useId, useState } from "react";
import { displayToKg, formatWeightValue, type WeightUnit } from "../lib/units";
import styles from "./WeightInput.module.css";

interface WeightInputProps {
  label: string;
  /** Weight value in kg (API canonical unit, W-M3), or null when empty. */
  valueKg: number | null;
  unit: WeightUnit;
  onChangeKg: (nextKg: number | null) => void;
  id?: string;
  disabled?: boolean;
  placeholder?: string;
}

/**
 * Controlled weight input that displays/accepts values in the user's preferred
 * unit (kg or lb) while emitting canonical kg values (W-M3).
 */
export function WeightInput({
  label,
  valueKg,
  unit,
  onChangeKg,
  id,
  disabled = false,
  placeholder = "0",
}: WeightInputProps) {
  const autoId = useId();
  const inputId = id ?? autoId;

  const [text, setText] = useState<string>(() =>
    valueKg === null ? "" : formatWeightValue(valueKg, unit),
  );

  useEffect(() => {
    const formatted = valueKg === null ? "" : formatWeightValue(valueKg, unit);
    setText((prev) => {
      if (prev === "" && valueKg === null) {
        return prev;
      }
      const parsed = Number(prev);
      if (prev !== "" && !Number.isNaN(parsed) && valueKg !== null) {
        const expected = displayToKg(parsed, unit);
        if (Math.abs(expected - valueKg) < 0.002) {
          return prev;
        }
      }
      return formatted;
    });
  }, [valueKg, unit]);

  const handleChange = (raw: string) => {
    setText(raw);
    const trimmed = raw.trim();
    if (trimmed === "") {
      onChangeKg(null);
      return;
    }
    const num = Number(trimmed);
    if (!Number.isNaN(num) && Number.isFinite(num) && num >= 0) {
      onChangeKg(displayToKg(num, unit));
    }
  };

  return (
    <div className={styles.field}>
      <label className={styles.label} htmlFor={inputId}>
        {label}
      </label>
      <div className={styles.inputRow}>
        <input
          id={inputId}
          type="number"
          inputMode="decimal"
          min="0"
          step="0.5"
          disabled={disabled}
          placeholder={placeholder}
          value={text}
          onChange={(e) => handleChange(e.target.value)}
          className={styles.input}
        />
        <span className={styles.unit} aria-hidden="true">
          {unit}
        </span>
      </div>
    </div>
  );
}
