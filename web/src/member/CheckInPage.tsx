import { useRef, useState, type FormEvent } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { useSubmitCheckInMutation } from "../api/queries/sessions";
import { useAuth } from "../auth/AuthProvider";
import { ErrorView } from "../components/ErrorView";
import { newClientId } from "../lib/ids";
import ui from "../styles/ui.module.css";

/** Exact R-L4 pain body areas (docs/spec/04-domain-rules.md §4.7). */
export const PAIN_AREAS = [
  "neck",
  "shoulder_left",
  "shoulder_right",
  "upper_back",
  "lower_back",
  "chest",
  "elbow_left",
  "elbow_right",
  "wrist_left",
  "wrist_right",
  "hip_left",
  "hip_right",
  "knee_left",
  "knee_right",
  "ankle_left",
  "ankle_right",
  "other",
] as const;

export function CheckInPage() {
  const { logId = "" } = useParams<{ logId: string }>();
  const { me } = useAuth();
  const navigate = useNavigate();
  const submitMutation = useSubmitCheckInMutation(me?.link?.id);

  // Client-generated UUID reused across retries (W-M2).
  const checkInIdRef = useRef<string>(newClientId());

  const [effort, setEffort] = useState(7);
  const [feeling, setFeeling] = useState(4);
  const [pain, setPain] = useState(false);
  const [painAreas, setPainAreas] = useState<string[]>([]);
  const [note, setNote] = useState("");

  const toggleArea = (area: string) => {
    setPainAreas((prev) =>
      prev.includes(area) ? prev.filter((a) => a !== area) : [...prev, area],
    );
  };

  const canSubmit = !pain || painAreas.length > 0;

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!canSubmit) {
      return;
    }
    await submitMutation.mutateAsync({
      sessionLogId: logId,
      body: {
        id: checkInIdRef.current,
        effort,
        feeling,
        pain,
        pain_areas: pain ? painAreas : [],
        note: note.trim(),
      },
    });
    navigate("/app", { replace: true });
  };

  return (
    <div className={ui.stack}>
      <h1 className={ui.pageTitle}>Post-workout check-in</h1>
      <form className={ui.card} onSubmit={(e) => void handleSubmit(e)}>
        <div className={ui.field}>
          <label className={ui.label} htmlFor="ci-effort">
            Effort (1 easy – 10 maximal): {effort}
          </label>
          <input
            id="ci-effort"
            type="range"
            min={1}
            max={10}
            value={effort}
            onChange={(e) => setEffort(Number.parseInt(e.target.value, 10))}
          />
        </div>

        <div className={ui.field}>
          <label className={ui.label} htmlFor="ci-feeling">
            Overall feeling (1 rough – 5 great): {feeling}
          </label>
          <input
            id="ci-feeling"
            type="range"
            min={1}
            max={5}
            value={feeling}
            onChange={(e) => setFeeling(Number.parseInt(e.target.value, 10))}
          />
        </div>

        <fieldset style={{ border: "none", padding: 0, margin: 0 }}>
          <legend className={ui.label}>Any pain during this workout?</legend>
          <div className={ui.row} style={{ marginTop: "var(--space-2)" }}>
            <label className={ui.checkboxLabel}>
              <input
                type="radio"
                name="pain"
                checked={!pain}
                onChange={() => {
                  setPain(false);
                  setPainAreas([]);
                }}
              />
              No pain
            </label>
            <label className={ui.checkboxLabel}>
              <input type="radio" name="pain" checked={pain} onChange={() => setPain(true)} />
              Yes, pain
            </label>
          </div>
        </fieldset>

        {pain && (
          <fieldset style={{ border: "none", padding: 0, margin: 0 }}>
            <legend className={ui.label}>Select at least one body area</legend>
            <div className={ui.row} style={{ marginTop: "var(--space-2)" }}>
              {PAIN_AREAS.map((area) => {
                const selected = painAreas.includes(area);
                return (
                  <button
                    key={area}
                    type="button"
                    aria-pressed={selected}
                    className={selected ? ui.primaryButton : ui.secondaryButton}
                    onClick={() => toggleArea(area)}
                  >
                    {area}
                  </button>
                );
              })}
            </div>
          </fieldset>
        )}

        <div className={ui.field}>
          <label className={ui.label} htmlFor="ci-note">
            Note (optional)
          </label>
          <textarea
            id="ci-note"
            className={ui.textarea}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="Anything your coach should know"
          />
        </div>

        {submitMutation.error ? (
          <ErrorView error={submitMutation.error} title="Could not submit check-in" />
        ) : null}

        <div className={ui.row}>
          <button
            type="submit"
            className={ui.primaryButton}
            disabled={!canSubmit || submitMutation.isPending}
          >
            {submitMutation.isPending ? "Submitting…" : "Submit check-in"}
          </button>
          <button
            type="button"
            className={ui.secondaryButton}
            onClick={() => navigate("/app", { replace: true })}
          >
            Later
          </button>
        </div>
      </form>
    </div>
  );
}
