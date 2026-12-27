import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ApiError } from "../api/client";
import { useSessionQuery, useSkipSessionMutation } from "../api/queries/sessions";
import { useAuth } from "../auth/AuthProvider";
import { ErrorView } from "../components/ErrorView";
import { ExerciseImage } from "../components/ExerciseImage";
import { ProvenanceBadge } from "../components/ProvenanceBadge";
import { markSessionOpenedByMember } from "../lib/storage";
import { formatWeight } from "../lib/units";
import ui from "../styles/ui.module.css";

export function MemberSessionPage() {
  const { sessionId = "" } = useParams<{ sessionId: string }>();
  const { me } = useAuth();
  const navigate = useNavigate();
  const sessionQuery = useSessionQuery(sessionId);
  const skipMutation = useSkipSessionMutation(me?.link?.id);

  const [showSkipForm, setShowSkipForm] = useState(false);
  const [skipReason, setSkipReason] = useState("");

  useEffect(() => {
    if (sessionQuery.data) {
      markSessionOpenedByMember(sessionQuery.data.id, new Date().toISOString());
    }
  }, [sessionQuery.data]);

  const unit = me?.actor.unit_pref ?? "kg";

  if (sessionQuery.isLoading) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading session…
      </p>
    );
  }

  if (sessionQuery.error) {
    if (sessionQuery.error instanceof ApiError && sessionQuery.error.status === 404) {
      return (
        <div className={ui.stack}>
          <div className={ui.bannerWarning} role="alert">
            This is no longer available.
          </div>
          <div>
            <Link to="/app" className={ui.secondaryButton}>
              Back to Today
            </Link>
          </div>
        </div>
      );
    }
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

  const handleSkip = async () => {
    await skipMutation.mutateAsync({ sessionId: session.id, reason: skipReason });
    navigate("/app", { replace: true });
  };

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <Link to="/app" className={ui.secondaryButton}>
          Back
        </Link>
        <span className={ui.badge}>{session.status}</span>
      </div>

      <h1 className={ui.pageTitle}>{session.title}</h1>
      <ProvenanceBadge provenance={session.provenance} />
      {session.notes && <p style={{ margin: 0 }}>{session.notes}</p>}

      <div className={ui.stack}>
        {session.exercises.map((ex, idx) => (
          <article key={ex.id} className={ui.card}>
            <div className={ui.row}>
              <ExerciseImage
                name={ex.exercise.name}
                muscleGroup={ex.exercise.muscle_group}
                imageUrl={ex.exercise.image_url}
                imageAuthor={ex.exercise.image_author}
                imageLicense={ex.exercise.image_license}
                imageLicenseUrl={ex.exercise.image_license_url}
                imageSourceUrl={ex.exercise.image_source_url}
                size="md"
              />
              <div className={ui.stackSm}>
                <strong>
                  {idx + 1}. {ex.exercise.name}
                </strong>
                <p className={ui.muted} style={{ margin: 0 }}>
                  {ex.target_sets} sets × {ex.target_reps} reps
                  {ex.target_weight_kg !== null
                    ? ` @ ${formatWeight(ex.target_weight_kg, unit)}`
                    : ""}
                  {ex.rest_seconds !== null ? ` · Rest ${ex.rest_seconds}s` : ""}
                </p>
                {ex.notes && <p style={{ margin: 0 }}>{ex.notes}</p>}
              </div>
            </div>
          </article>
        ))}
      </div>

      {session.status === "queued" && (
        <div className={ui.stack}>
          <div className={ui.row}>
            <Link to={`/app/sessions/${session.id}/log`} className={ui.primaryButton}>
              Start workout
            </Link>
            <button
              type="button"
              className={ui.secondaryButton}
              onClick={() => setShowSkipForm((v) => !v)}
            >
              Skip session
            </button>
          </div>

          {showSkipForm && (
            <section className={ui.card} aria-label="Skip session">
              <div className={ui.field}>
                <label className={ui.label} htmlFor="skip-reason">
                  Reason for skipping (optional)
                </label>
                <input
                  id="skip-reason"
                  type="text"
                  className={ui.input}
                  value={skipReason}
                  onChange={(e) => setSkipReason(e.target.value)}
                  placeholder="e.g. traveling, sore"
                />
              </div>
              {skipMutation.error ? (
                <ErrorView error={skipMutation.error} title="Could not skip session" />
              ) : null}
              <div className={ui.row}>
                <button
                  type="button"
                  className={ui.dangerButton}
                  disabled={skipMutation.isPending}
                  onClick={() => void handleSkip()}
                >
                  {skipMutation.isPending ? "Skipping…" : "Confirm skip"}
                </button>
                <button
                  type="button"
                  className={ui.secondaryButton}
                  onClick={() => setShowSkipForm(false)}
                >
                  Cancel
                </button>
              </div>
            </section>
          )}
        </div>
      )}
    </div>
  );
}
