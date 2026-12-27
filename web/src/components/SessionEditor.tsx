import { useState, type FormEvent } from "react";
import { useCreateExerciseMutation, useExercisesQuery } from "../api/queries/exercises";
import type { CreateSessionRequest, PlanExerciseInput, Session } from "../api/queries/sessions";
import { ClientBriefSidePanel } from "./ClientBriefCard";
import briefStyles from "./ClientBriefCard.module.css";
import { ErrorView } from "./ErrorView";
import { ExerciseImage } from "./ExerciseImage";
import { WeightInput } from "./WeightInput";
import type { WeightUnit } from "../lib/units";
import ui from "../styles/ui.module.css";

interface ExerciseDraftRow {
  key: string;
  exercise_id: string;
  exercise_name: string;
  target_sets: number;
  target_reps: string;
  target_weight_kg: number | null;
  rest_seconds: number | null;
  notes: string;
}

interface SessionEditorProps {
  linkId?: string;
  unit: WeightUnit;
  initialSession?: Session | null;
  initialValues?: {
    title: string;
    notes: string;
    exercises: PlanExerciseInput[];
  } | null;
  isVisibleWarning?: boolean;
  submitLabel: string;
  submitting?: boolean;
  error?: unknown;
  onSubmit: (payload: CreateSessionRequest) => Promise<void> | void;
  onCancel?: () => void;
}

let rowCounter = 0;
function nextKey(): string {
  rowCounter += 1;
  return `row-${rowCounter}`;
}

export function SessionEditor({
  linkId,
  unit,
  initialSession,
  initialValues,
  isVisibleWarning = false,
  submitLabel,
  submitting = false,
  error,
  onSubmit,
  onCancel,
}: SessionEditorProps) {
  const [search, setSearch] = useState("");
  const exercisesQuery = useExercisesQuery(search);
  const createExercise = useCreateExerciseMutation();

  const [title, setTitle] = useState(initialSession?.title ?? initialValues?.title ?? "");
  const [notes, setNotes] = useState(initialSession?.notes ?? initialValues?.notes ?? "");
  const [rows, setRows] = useState<ExerciseDraftRow[]>(() => {
    if (initialSession) {
      return initialSession.exercises.map((ex) => ({
        key: nextKey(),
        exercise_id: ex.exercise.id,
        exercise_name: ex.exercise.name,
        target_sets: ex.target_sets,
        target_reps: ex.target_reps,
        target_weight_kg: ex.target_weight_kg,
        rest_seconds: ex.rest_seconds,
        notes: ex.notes,
      }));
    }
    if (initialValues) {
      return initialValues.exercises.map((ex) => ({
        key: nextKey(),
        exercise_id: ex.exercise_id,
        exercise_name: ex.exercise_id,
        target_sets: ex.target_sets,
        target_reps: ex.target_reps,
        target_weight_kg: ex.target_weight_kg ?? null,
        rest_seconds: ex.rest_seconds ?? null,
        notes: ex.notes ?? "",
      }));
    }
    return [];
  });

  const [selectedExerciseId, setSelectedExerciseId] = useState("");
  const [showNewExercise, setShowNewExercise] = useState(false);
  const [newExName, setNewExName] = useState("");
  const [newExMuscle, setNewExMuscle] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const available = exercisesQuery.data?.items ?? [];

  const handleAddSelected = () => {
    const idToAdd = selectedExerciseId || available[0]?.id;
    if (!idToAdd) {
      return;
    }
    const found = available.find((e) => e.id === idToAdd);
    if (!found) {
      return;
    }
    setRows((prev) => [
      ...prev,
      {
        key: nextKey(),
        exercise_id: found.id,
        exercise_name: found.name,
        target_sets: 3,
        target_reps: "8",
        target_weight_kg: null,
        rest_seconds: 90,
        notes: "",
      },
    ]);
  };

  const handleCreateOwnExercise = async () => {
    if (!newExName.trim()) {
      return;
    }
    const created = await createExercise.mutateAsync({
      name: newExName.trim(),
      muscle_group: newExMuscle.trim() || undefined,
    });
    setRows((prev) => [
      ...prev,
      {
        key: nextKey(),
        exercise_id: created.id,
        exercise_name: created.name,
        target_sets: 3,
        target_reps: "8",
        target_weight_kg: null,
        rest_seconds: 90,
        notes: "",
      },
    ]);
    setNewExName("");
    setNewExMuscle("");
    setShowNewExercise(false);
  };

  const moveRow = (index: number, delta: -1 | 1) => {
    setRows((prev) => {
      const next = [...prev];
      const target = index + delta;
      if (target < 0 || target >= next.length) {
        return prev;
      }
      const item = next[index];
      const swap = next[target];
      if (!item || !swap) {
        return prev;
      }
      next[index] = swap;
      next[target] = item;
      return next;
    });
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setValidationError(null);
    if (!title.trim()) {
      setValidationError("Session title is required.");
      return;
    }
    const payload: CreateSessionRequest = {
      title: title.trim(),
      notes: notes.trim(),
      exercises: rows.map((r) => ({
        exercise_id: r.exercise_id,
        target_sets: Math.max(1, r.target_sets),
        target_reps: r.target_reps.trim() || "8",
        target_weight_kg: r.target_weight_kg,
        rest_seconds: r.rest_seconds,
        notes: r.notes.trim(),
      })),
    };
    await onSubmit(payload);
  };

  const editorForm = (
    <form className={ui.card} onSubmit={(e) => void handleSubmit(e)}>
      {isVisibleWarning && (
        <div className={ui.bannerWarning} role="alert">
          Your client can see this session. Saving changes will notify them that it was updated.
        </div>
      )}

      <div className={ui.field}>
        <label className={ui.label} htmlFor="sess-title">
          Session title
        </label>
        <input
          id="sess-title"
          type="text"
          className={ui.input}
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          placeholder="e.g. Lower Body A"
          required
        />
      </div>

      <div className={ui.field}>
        <label className={ui.label} htmlFor="sess-notes">
          Session notes
        </label>
        <textarea
          id="sess-notes"
          className={ui.textarea}
          value={notes}
          onChange={(e) => setNotes(e.target.value)}
          placeholder="Optional warm-up or focus notes"
        />
      </div>

      <section className={ui.stackSm} aria-label="Add exercises">
        <div className={ui.rowBetween}>
          <strong style={{ fontSize: "var(--text-sm)" }}>Exercises</strong>
          <button
            type="button"
            className={ui.secondaryButton}
            onClick={() => setShowNewExercise((v) => !v)}
          >
            {showNewExercise ? "Close new exercise" : "Add own exercise"}
          </button>
        </div>

        {showNewExercise && (
          <div className={ui.card}>
            <div className={ui.grid2}>
              <div className={ui.field}>
                <label className={ui.label} htmlFor="inline-ex-name">
                  New exercise name
                </label>
                <input
                  id="inline-ex-name"
                  type="text"
                  className={ui.input}
                  value={newExName}
                  onChange={(e) => setNewExName(e.target.value)}
                />
              </div>
              <div className={ui.field}>
                <label className={ui.label} htmlFor="inline-ex-muscle">
                  Muscle group
                </label>
                <input
                  id="inline-ex-muscle"
                  type="text"
                  className={ui.input}
                  value={newExMuscle}
                  onChange={(e) => setNewExMuscle(e.target.value)}
                />
              </div>
            </div>
            <div>
              <button
                type="button"
                className={ui.secondaryButton}
                disabled={createExercise.isPending || !newExName.trim()}
                onClick={() => void handleCreateOwnExercise()}
              >
                {createExercise.isPending ? "Creating…" : "Create and add"}
              </button>
            </div>
          </div>
        )}

        <div className={ui.grid2}>
          <div className={ui.field}>
            <label className={ui.label} htmlFor="sess-ex-search">
              Search exercise library
            </label>
            <input
              id="sess-ex-search"
              type="search"
              className={ui.input}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Filter exercises…"
            />
          </div>

          <div className={ui.field}>
            <label className={ui.label} htmlFor="sess-ex-picker">
              Pick exercise
            </label>
            <div className={ui.row}>
              {(() => {
                const pickedEx = available.find(
                  (e) => e.id === (selectedExerciseId || available[0]?.id || ""),
                );
                return pickedEx ? (
                  <ExerciseImage
                    name={pickedEx.name}
                    muscleGroup={pickedEx.muscle_group}
                    imageUrl={pickedEx.image_url}
                    imageAuthor={pickedEx.image_author}
                    imageLicense={pickedEx.image_license}
                    imageLicenseUrl={pickedEx.image_license_url}
                    imageSourceUrl={pickedEx.image_source_url}
                    size="sm"
                  />
                ) : null;
              })()}
              <select
                id="sess-ex-picker"
                className={ui.select}
                style={{ flex: 1 }}
                value={selectedExerciseId || available[0]?.id || ""}
                onChange={(e) => setSelectedExerciseId(e.target.value)}
              >
                {available.map((ex) => (
                  <option key={ex.id} value={ex.id}>
                    {ex.name}
                  </option>
                ))}
              </select>
              <button
                type="button"
                className={ui.secondaryButton}
                disabled={available.length === 0}
                onClick={handleAddSelected}
              >
                Add exercise
              </button>
            </div>
          </div>
        </div>

        {rows.length > 0 && (
          <div className={ui.stackSm}>
            {rows.map((row, idx) => {
              const exMeta =
                available.find((e) => e.id === row.exercise_id) ??
                initialSession?.exercises.find((pe) => pe.exercise.id === row.exercise_id)
                  ?.exercise;
              const displayName = exMeta?.name ?? row.exercise_name;
              return (
                <div key={row.key} className={ui.card}>
                  <div className={ui.rowBetween}>
                    <div className={ui.row}>
                      <ExerciseImage
                        name={displayName}
                        muscleGroup={exMeta?.muscle_group}
                        imageUrl={exMeta?.image_url}
                        imageAuthor={exMeta?.image_author}
                        imageLicense={exMeta?.image_license}
                        imageLicenseUrl={exMeta?.image_license_url}
                        imageSourceUrl={exMeta?.image_source_url}
                        size="sm"
                      />
                      <strong>
                        {idx + 1}. {displayName}
                      </strong>
                    </div>
                    <div className={ui.row}>
                      <button
                        type="button"
                        className={ui.secondaryButton}
                        disabled={idx === 0}
                        aria-label={`Move exercise ${idx + 1} up`}
                        onClick={() => moveRow(idx, -1)}
                      >
                        Up
                      </button>
                      <button
                        type="button"
                        className={ui.secondaryButton}
                        disabled={idx === rows.length - 1}
                        aria-label={`Move exercise ${idx + 1} down`}
                        onClick={() => moveRow(idx, 1)}
                      >
                        Down
                      </button>
                      <button
                        type="button"
                        className={ui.dangerButton}
                        aria-label={`Remove exercise ${idx + 1}`}
                        onClick={() => setRows((prev) => prev.filter((r) => r.key !== row.key))}
                      >
                        Remove
                      </button>
                    </div>
                  </div>

                  <div className={ui.grid2}>
                    <div className={ui.field}>
                      <label className={ui.label} htmlFor={`${row.key}-sets`}>
                        Target sets
                      </label>
                      <input
                        id={`${row.key}-sets`}
                        type="number"
                        min={1}
                        className={ui.input}
                        value={row.target_sets}
                        onChange={(e) =>
                          setRows((prev) =>
                            prev.map((r) =>
                              r.key === row.key
                                ? { ...r, target_sets: Number.parseInt(e.target.value, 10) || 1 }
                                : r,
                            ),
                          )
                        }
                      />
                    </div>

                    <div className={ui.field}>
                      <label className={ui.label} htmlFor={`${row.key}-reps`}>
                        Target reps
                      </label>
                      <input
                        id={`${row.key}-reps`}
                        type="text"
                        className={ui.input}
                        value={row.target_reps}
                        onChange={(e) =>
                          setRows((prev) =>
                            prev.map((r) =>
                              r.key === row.key ? { ...r, target_reps: e.target.value } : r,
                            ),
                          )
                        }
                      />
                    </div>

                    <WeightInput
                      id={`${row.key}-weight`}
                      label="Target weight"
                      valueKg={row.target_weight_kg}
                      unit={unit}
                      onChangeKg={(nextKg) =>
                        setRows((prev) =>
                          prev.map((r) =>
                            r.key === row.key ? { ...r, target_weight_kg: nextKg } : r,
                          ),
                        )
                      }
                    />

                    <div className={ui.field}>
                      <label className={ui.label} htmlFor={`${row.key}-rest`}>
                        Rest (seconds)
                      </label>
                      <input
                        id={`${row.key}-rest`}
                        type="number"
                        min={0}
                        className={ui.input}
                        value={row.rest_seconds ?? ""}
                        onChange={(e) => {
                          const val = e.target.value.trim();
                          setRows((prev) =>
                            prev.map((r) =>
                              r.key === row.key
                                ? {
                                    ...r,
                                    rest_seconds: val === "" ? null : Number.parseInt(val, 10),
                                  }
                                : r,
                            ),
                          );
                        }}
                      />
                    </div>
                  </div>

                  <div className={ui.field}>
                    <label className={ui.label} htmlFor={`${row.key}-notes`}>
                      Exercise notes
                    </label>
                    <input
                      id={`${row.key}-notes`}
                      type="text"
                      className={ui.input}
                      value={row.notes}
                      onChange={(e) =>
                        setRows((prev) =>
                          prev.map((r) =>
                            r.key === row.key ? { ...r, notes: e.target.value } : r,
                          ),
                        )
                      }
                    />
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>

      {validationError && (
        <p className={ui.bannerWarning} role="alert">
          {validationError}
        </p>
      )}
      {error ? <ErrorView error={error} title="Could not save session" /> : null}

      <div className={ui.row}>
        <button type="submit" className={ui.primaryButton} disabled={submitting}>
          {submitting ? "Saving…" : submitLabel}
        </button>
        {onCancel && (
          <button type="button" className={ui.secondaryButton} onClick={onCancel}>
            Cancel
          </button>
        )}
      </div>
    </form>
  );

  if (!linkId) {
    return editorForm;
  }

  return (
    <div className={briefStyles.editorWithBrief}>
      {editorForm}
      <ClientBriefSidePanel linkId={linkId} />
    </div>
  );
}
