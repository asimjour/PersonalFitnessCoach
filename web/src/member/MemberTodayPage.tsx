import { Link } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { useUpdateMeMutation } from "../api/queries/me";
import { useLinkProfileQuery } from "../api/queries/profile";
import { useMySessionsQuery } from "../api/queries/sessions";
import { useServerTimeQuery } from "../api/queries/time";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { ExerciseImage } from "../components/ExerciseImage";
import { ProvenanceBadge } from "../components/ProvenanceBadge";
import { formatRelativeTime } from "../lib/format";
import { isSessionUpdatedByCoach } from "../lib/storage";
import { ChooseCoachPage } from "./ChooseCoachPage";
import ui from "../styles/ui.module.css";

export function MemberTodayPage() {
  const { me } = useAuth();
  const hasLink = Boolean(me?.link);
  const linkId = me?.link?.id ?? "";
  const sessionsQuery = useMySessionsQuery(hasLink);
  const timeQuery = useServerTimeQuery(hasLink);
  const profileQuery = useLinkProfileQuery(linkId, hasLink);
  const updateMeMutation = useUpdateMeMutation();

  if (!me?.link) {
    return <ChooseCoachPage />;
  }

  const coach = me.link.coach;
  const serverNow = timeQuery.data ? new Date(timeQuery.data.now) : new Date();
  const missingCount = profileQuery.data?.missing_fields.length ?? 0;
  const completedSteps = Math.max(0, 8 - missingCount);

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <h1 className={ui.pageTitle}>Today</h1>
        <span className={ui.muted}>
          Coach: <strong>{coach.display_name}</strong>
          {coach.kind === "agent" ? " (AI coach)" : ""}
        </span>
      </div>

      {profileQuery.data && missingCount > 0 && (
        <section className={ui.card} aria-label="Finish your profile">
          <div className={ui.rowBetween}>
            <div>
              <strong>Finish your profile ({completedSteps} of 8)</strong>
              <p className={ui.muted} style={{ margin: "var(--space-1) 0 0" }}>
                Share a few more details so your coach can tailor your sessions.
              </p>
            </div>
            <Link to="/app/about-me" className={ui.primaryButton}>
              Continue
            </Link>
          </div>
        </section>
      )}

      {profileQuery.data && missingCount === 0 && me.actor.ai_planning_consent == null && (
        <section className={ui.card} aria-labelledby="today-ai-consent-heading">
          <h2 id="today-ai-consent-heading" className={ui.sectionTitle}>
            AI-assisted planning
          </h2>
          <p style={{ margin: 0 }}>
            Let your coach use AI (Google Gemini) to help draft your sessions from these answers?
          </p>
          <p className={ui.muted} style={{ margin: 0 }}>
            You can change this anytime in Me.
          </p>
          {updateMeMutation.error ? (
            <ErrorView error={updateMeMutation.error} title="Could not save preference" />
          ) : null}
          <div className={ui.row}>
            <button
              type="button"
              className={ui.primaryButton}
              disabled={updateMeMutation.isPending}
              onClick={() => void updateMeMutation.mutateAsync({ ai_planning_consent: true })}
            >
              Yes
            </button>
            <button
              type="button"
              className={ui.secondaryButton}
              disabled={updateMeMutation.isPending}
              onClick={() => void updateMeMutation.mutateAsync({ ai_planning_consent: false })}
            >
              No
            </button>
          </div>
        </section>
      )}

      {sessionsQuery.data?.next_reveal_at && (
        <p className={ui.bannerSuccess} role="status">
          Next session appears{" "}
          {formatRelativeTime(sessionsQuery.data.next_reveal_at, serverNow, "en-US", "always")}
        </p>
      )}

      {sessionsQuery.isLoading ? (
        <p className={ui.muted} aria-busy="true">
          Loading your sessions…
        </p>
      ) : sessionsQuery.error ? (
        <ErrorView
          error={sessionsQuery.error}
          title="Could not load sessions"
          onRetry={() => void sessionsQuery.refetch()}
        />
      ) : !sessionsQuery.data || sessionsQuery.data.sessions.length === 0 ? (
        <Empty
          title="Your coach is preparing your sessions"
          description="Your upcoming workouts will appear here as soon as your coach adds them to your queue."
        />
      ) : (
        <div className={ui.stack}>
          {sessionsQuery.data.sessions.map((session) => {
            const updatedByCoach = isSessionUpdatedByCoach(session.id);
            return (
              <article key={session.id} className={ui.card}>
                <div className={ui.rowBetween}>
                  <div>
                    <div className={ui.row}>
                      <strong>{session.title}</strong>
                      {updatedByCoach && (
                        <span className={`${ui.badge} ${ui.badgeWarning}`}>
                          Updated by your coach
                        </span>
                      )}
                    </div>
                    <p className={ui.muted}>
                      {session.exercises.length}{" "}
                      {session.exercises.length === 1 ? "exercise" : "exercises"}
                    </p>
                  </div>
                  <Link
                    to={`/app/sessions/${session.id}`}
                    className={ui.primaryButton}
                    aria-label={`Open ${session.title}`}
                  >
                    Open
                  </Link>
                </div>

                {session.exercises.length > 0 && (
                  <div className={ui.row} style={{ flexWrap: "wrap" }}>
                    {session.exercises.slice(0, 4).map((pe) => (
                      <ExerciseImage
                        key={pe.id}
                        name={pe.exercise.name}
                        muscleGroup={pe.exercise.muscle_group}
                        imageUrl={pe.exercise.image_url}
                        imageAuthor={pe.exercise.image_author}
                        imageLicense={pe.exercise.image_license}
                        imageLicenseUrl={pe.exercise.image_license_url}
                        imageSourceUrl={pe.exercise.image_source_url}
                        size="sm"
                      />
                    ))}
                  </div>
                )}

                {session.notes && <p style={{ margin: 0 }}>{session.notes}</p>}
                <ProvenanceBadge provenance={session.provenance} />
              </article>
            );
          })}
        </div>
      )}
    </div>
  );
}
