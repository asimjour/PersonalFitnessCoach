import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { useCoachProfileQuery } from "../api/queries/coaches";
import { usePickCoachMutation } from "../api/queries/me";
import { Avatar } from "../components/Avatar";
import { ErrorView } from "../components/ErrorView";
import ui from "../styles/ui.module.css";

export function MemberCoachProfilePage() {
  const { coachId = "" } = useParams<{ coachId: string }>();
  const { me } = useAuth();
  const navigate = useNavigate();
  const coachQuery = useCoachProfileQuery(coachId);
  const pickCoach = usePickCoachMutation();
  const [confirmSwitch, setConfirmSwitch] = useState(false);

  const isCurrent = me?.link?.coach.id === coachId;

  const handlePick = async () => {
    const hadLink = Boolean(me?.link);
    await pickCoach.mutateAsync({ coach_id: coachId });
    setConfirmSwitch(false);
    navigate(hadLink ? "/app" : "/app/about-me?onboarding=1", { replace: true });
  };

  if (coachQuery.isLoading) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading coach profile…
      </p>
    );
  }
  if (coachQuery.error) {
    return (
      <div className={ui.stack}>
        <Link to="/app/coaches" className={ui.muted}>
          ← Back to coaches
        </Link>
        <ErrorView
          error={coachQuery.error}
          title="Coach not available"
          onRetry={() => void coachQuery.refetch()}
        />
      </div>
    );
  }
  const coach = coachQuery.data;
  if (!coach) {
    return null;
  }

  return (
    <div className={ui.stack}>
      <Link to="/app/coaches" className={ui.muted}>
        ← Back to coaches
      </Link>

      <section className={ui.card}>
        <div className={ui.stack} style={{ alignItems: "center", textAlign: "center" }}>
          <Avatar id={coach.id} name={coach.display_name} photoUrl={coach.photo_url} size="xl" />
          <div className={ui.stackSm} style={{ alignItems: "center" }}>
            <h1 className={ui.pageTitle}>{coach.display_name}</h1>
            <div className={ui.row}>
              {coach.kind === "agent" && (
                <span className={`${ui.badge} ${ui.badgeAi}`}>AI coach</span>
              )}
              {isCurrent && <span className={`${ui.badge} ${ui.badgeSuccess}`}>Current coach</span>}
            </div>
            {coach.kind === "agent" && coach.supervisor_name && (
              <p className={ui.muted} style={{ margin: 0 }}>
                Supervised by <strong>{coach.supervisor_name}</strong>
              </p>
            )}
            <p className={ui.muted} style={{ margin: 0 }}>
              {coach.active_clients} / {coach.max_clients} active clients
            </p>
          </div>
        </div>

        {coach.bio && <p style={{ margin: 0 }}>{coach.bio}</p>}

        {coach.specialties.length > 0 && (
          <div className={ui.row}>
            {coach.specialties.map((s) => (
              <span key={s} className={ui.badge}>
                {s}
              </span>
            ))}
          </div>
        )}

        {confirmSwitch && me?.link && !isCurrent && (
          <div className={ui.bannerWarning} role="region" aria-label="Confirm coach switch">
            <div className={ui.stackSm}>
              <p style={{ margin: 0, fontWeight: 700 }}>
                Switch away from {me.link.coach.display_name}?
              </p>
              <div className={ui.row}>
                <button
                  type="button"
                  className={ui.primaryButton}
                  disabled={pickCoach.isPending}
                  onClick={() => void handlePick()}
                >
                  {pickCoach.isPending ? "Switching…" : "Confirm switch"}
                </button>
                <button
                  type="button"
                  className={ui.secondaryButton}
                  onClick={() => setConfirmSwitch(false)}
                >
                  Cancel
                </button>
              </div>
            </div>
          </div>
        )}

        {pickCoach.error ? (
          <ErrorView error={pickCoach.error} title="Could not pick coach" />
        ) : null}

        {!isCurrent && (
          <button
            type="button"
            className={ui.primaryButton}
            disabled={pickCoach.isPending}
            onClick={() => {
              if (me?.link) {
                setConfirmSwitch(true);
              } else {
                void handlePick();
              }
            }}
          >
            Pick {coach.display_name}
          </button>
        )}
      </section>
    </div>
  );
}
