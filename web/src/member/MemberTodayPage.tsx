import { Link } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { useMySessionsQuery } from "../api/queries/sessions";
import { useServerTimeQuery } from "../api/queries/time";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { ProvenanceBadge } from "../components/ProvenanceBadge";
import { formatRelativeTime } from "../lib/format";
import { isSessionUpdatedByCoach } from "../lib/storage";
import { ChooseCoachPage } from "./ChooseCoachPage";
import ui from "../styles/ui.module.css";

export function MemberTodayPage() {
  const { me } = useAuth();
  const hasLink = Boolean(me?.link);
  const sessionsQuery = useMySessionsQuery(hasLink);
  const timeQuery = useServerTimeQuery(hasLink);

  if (!me?.link) {
    return <ChooseCoachPage />;
  }

  const coach = me.link.coach;
  const serverNow = timeQuery.data ? new Date(timeQuery.data.now) : new Date();

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <h1 className={ui.pageTitle}>Today</h1>
        <span className={ui.muted}>
          Coach: <strong>{coach.display_name}</strong>
          {coach.kind === "agent" ? " (AI coach)" : ""}
        </span>
      </div>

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
