import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ApiError } from "../api/client";
import {
  useLogSessionMutation,
  useSessionQuery,
  type LogSessionRequest,
  type Session,
} from "../api/queries/sessions";
import { fetchServerTime } from "../api/queries/time";
import { useAuth } from "../auth/AuthProvider";
import { ErrorView } from "../components/ErrorView";
import { ExerciseImage } from "../components/ExerciseImage";
import { WeightInput } from "../components/WeightInput";
import { newClientId } from "../lib/ids";
import { clearWorkoutDraft, getWorkoutDraft, setWorkoutDraft } from "../lib/storage";
import ui from "../styles/ui.module.css";

interface DraftSetRow {
  id: string;
  exercise_id: string;
  exercise_name: string;
  set_number: number;
  reps: number | null;
  weight_kg: number | null;
  rpe: number | null;
  done: boolean;
}

interface StoredWorkoutDraft {
  logId: string;
  startedAt: string | null;
  completedAt: string | null;
  notes: string;
  sets: DraftSetRow[];
}

function buildInitialDraft(session: Session): StoredWorkoutDraft {
  const sets: DraftSetRow[] = [];
  for (const ex of session.exercises) {
    const defaultReps = Number.parseInt(ex.target_reps, 10);
    const count = Math.max(1, ex.target_sets);
    for (let i = 1; i <= count; i += 1) {
      sets.push({
        id: newClientId(),
        exercise_id: ex.exercise.id,
        exercise_name: ex.exercise.name,
        set_number: i,
        reps: Number.isNaN(defaultReps) ? 8 : defaultReps,
        weight_kg: ex.target_weight_kg,
        rpe: null,
        done: false,
      });
    }
  }
  return {
    logId: newClientId(),
    startedAt: null,
    completedAt: null,
    notes: "",
    sets,
  };
}

export function WorkoutLoggerPage() {
  const { sessionId = "" } = useParams<{ sessionId: string }>();
  const { me } = useAuth();
  const navigate = useNavigate();
  const sessionQuery = useSessionQuery(sessionId);
  const logMutation = useLogSessionMutation(me?.link?.id);

  const unit = me?.actor.unit_pref ?? "kg";
  const [draft, setDraft] = useState<StoredWorkoutDraft | null>(null);
  const [sendFailed, setSendFailed] = useState(false);
  const [conflictError, setConflictError] = useState<ApiError | null>(null);
  const [restSecondsLeft, setRestSecondsLeft] = useState<number>(0);

  useEffect(() => {
    if (!sessionQuery.data || draft !== null) {
      return;
    }
    const existing = getWorkoutDraft<StoredWorkoutDraft>(sessionId);
    if (existing && existing.logId && Array.isArray(existing.sets)) {
      setDraft(existing);
    } else {
      const initial = buildInitialDraft(sessionQuery.data);
      setWorkoutDraft(sessionId, initial);
      setDraft(initial);
    }
  }, [sessionQuery.data, sessionId, draft]);

  // Persist every edit immediately to localStorage (W-M1).
  useEffect(() => {
    if (draft && sessionId) {
      setWorkoutDraft(sessionId, draft);
    }
  }, [draft, sessionId]);

  // Optional browser-only rest timer.
  useEffect(() => {
    if (restSecondsLeft <= 0) {
      return;
    }
    const id = window.setInterval(() => {
      setRestSecondsLeft((prev) => (prev <= 1 ? 0 : prev - 1));
    }, 1000);
    return () => window.clearInterval(id);
  }, [restSecondsLeft]);

  if (sessionQuery.isLoading || !draft) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading workout logger…
      </p>
    );
  }
  if (sessionQuery.error) {
    return (
      <ErrorView
        error={sessionQuery.error}
        title="Could not load session"
        onRetry={() => void sessionQuery.refetch()}
      />
    );
  }
  const session = sessionQuery.data;
  if (!session) {
    return null;
  }

  const updateSet = (setId: string, patch: Partial<DraftSetRow>) => {
    setDraft((prev) =>
      prev
        ? {
            ...prev,
            sets: prev.sets.map((s) => (s.id === setId ? { ...s, ...patch } : s)),
          }
        : prev,
    );
  };

  const handleFinish = async () => {
    setSendFailed(false);
    setConflictError(null);

    let completedAt = draft.completedAt;
    if (!completedAt) {
      try {
        const srvTime = await fetchServerTime();
        completedAt = srvTime.now;
      } catch {
        // Fallback when offline/network-blocked so retry still sends the exact same payload
        completedAt = new Date().toISOString();
      }
      setDraft((prev) => (prev ? { ...prev, completedAt } : prev));
    }

    const doneSets = draft.sets.filter((s) => s.done);
    const setsToSend = doneSets.length > 0 ? doneSets : draft.sets;

    const payload: LogSessionRequest = {
      id: draft.logId,
      completed_at: completedAt,
      notes: draft.notes.trim(),
      sets: setsToSend.map((s) => ({
        id: s.id,
        exercise_id: s.exercise_id,
        set_number: s.set_number,
        reps: s.reps,
        weight_kg: s.weight_kg,
        rpe: s.rpe,
      })),
    };

    try {
      const result = await logMutation.mutateAsync({ sessionId: session.id, body: payload });
      clearWorkoutDraft(session.id);
      navigate(`/app/check-in/${result.id}`, { replace: true });
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setConflictError(err);
      } else {
        setSendFailed(true);
      }
    }
  };

  // Group draft sets by exercise order from session
  const grouped = session.exercises.map((ex) => ({
    planExercise: ex,
    sets: draft.sets.filter((s) => s.exercise_id === ex.exercise.id),
  }));

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <Link to={`/app/sessions/${session.id}`} className={ui.secondaryButton}>
          Back
        </Link>
        <div className={ui.row}>
          {restSecondsLeft > 0 ? (
            <span className={`${ui.badge} ${ui.badgeSuccess}`} role="status">
              Rest: {restSecondsLeft}s
            </span>
          ) : (
            <button
              type="button"
              className={ui.secondaryButton}
              onClick={() => setRestSecondsLeft(90)}
            >
              Start 90s rest timer
            </button>
          )}
        </div>
      </div>

      <h1 className={ui.pageTitle}>Log: {session.title}</h1>

      {grouped.map(({ planExercise, sets }) => (
        <section key={planExercise.id} className={ui.card}>
          <div className={ui.row}>
            <ExerciseImage
              name={planExercise.exercise.name}
              muscleGroup={planExercise.exercise.muscle_group}
              imageUrl={planExercise.exercise.image_url}
              imageAuthor={planExercise.exercise.image_author}
              imageLicense={planExercise.exercise.image_license}
              imageLicenseUrl={planExercise.exercise.image_license_url}
              imageSourceUrl={planExercise.exercise.image_source_url}
              size="lg"
            />
            <div className={ui.stackSm}>
              <strong>{planExercise.exercise.name}</strong>
              <p className={ui.muted} style={{ margin: 0 }}>
                Target: {planExercise.target_sets} × {planExercise.target_reps}
              </p>
              {planExercise.notes && <p style={{ margin: 0 }}>{planExercise.notes}</p>}
            </div>
          </div>
          <div className={ui.stackSm}>
            {sets.map((s) => (
              <div
                key={s.id}
                style={{
                  borderTop: "1px solid var(--color-border)",
                  paddingTop: "var(--space-2)",
                  display: "flex",
                  flexDirection: "column",
                  gap: "var(--space-2)",
                }}
              >
                <div className={ui.rowBetween}>
                  <strong>Set {s.set_number}</strong>
                  <label className={ui.checkboxLabel}>
                    <input
                      type="checkbox"
                      className={ui.checkbox}
                      checked={s.done}
                      onChange={(e) => updateSet(s.id, { done: e.target.checked })}
                    />
                    Done
                  </label>
                </div>

                <div className={ui.grid2}>
                  <div className={ui.field}>
                    <label className={ui.label} htmlFor={`reps-${s.id}`}>
                      Reps (Set {s.set_number})
                    </label>
                    <input
                      id={`reps-${s.id}`}
                      type="number"
                      min={0}
                      className={ui.input}
                      value={s.reps ?? ""}
                      onChange={(e) => {
                        const v = e.target.value.trim();
                        updateSet(s.id, { reps: v === "" ? null : Number.parseInt(v, 10) });
                      }}
                    />
                  </div>

                  <WeightInput
                    id={`weight-${s.id}`}
                    label={`Weight (Set ${s.set_number})`}
                    valueKg={s.weight_kg}
                    unit={unit}
                    onChangeKg={(nextKg) => updateSet(s.id, { weight_kg: nextKg })}
                  />

                  <div className={ui.field}>
                    <label className={ui.label} htmlFor={`rpe-${s.id}`}>
                      RPE (optional, Set {s.set_number})
                    </label>
                    <input
                      id={`rpe-${s.id}`}
                      type="number"
                      min={1}
                      max={10}
                      step={0.5}
                      className={ui.input}
                      value={s.rpe ?? ""}
                      onChange={(e) => {
                        const v = e.target.value.trim();
                        updateSet(s.id, { rpe: v === "" ? null : Number.parseFloat(v) });
                      }}
                    />
                  </div>
                </div>
              </div>
            ))}
          </div>
        </section>
      ))}

      <div className={ui.field}>
        <label className={ui.label} htmlFor="workout-notes">
          Workout notes (optional)
        </label>
        <textarea
          id="workout-notes"
          className={ui.textarea}
          value={draft.notes}
          onChange={(e) => setDraft((prev) => (prev ? { ...prev, notes: e.target.value } : prev))}
        />
      </div>

      {sendFailed && (
        <section className={ui.bannerWarning} role="alert">
          <div className={ui.stackSm}>
            <strong>Not sent yet</strong>
            <p style={{ margin: 0 }}>
              Your workout is saved on this device. Check your connection and retry to send the same
              log safely.
            </p>
            <div>
              <button
                type="button"
                className={ui.primaryButton}
                disabled={logMutation.isPending}
                onClick={() => void handleFinish()}
              >
                {logMutation.isPending ? "Retrying…" : "Retry"}
              </button>
            </div>
          </div>
        </section>
      )}

      {conflictError && (
        <ErrorView
          error={conflictError}
          title="Could not submit workout"
          onReload={() => window.location.reload()}
        />
      )}

      <div>
        <button
          type="button"
          className={ui.primaryButton}
          disabled={logMutation.isPending}
          onClick={() => void handleFinish()}
        >
          {logMutation.isPending ? "Finishing…" : "Finish workout"}
        </button>
      </div>
    </div>
  );
}
