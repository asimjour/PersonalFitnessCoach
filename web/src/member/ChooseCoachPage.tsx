import { useState, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { useCoachesQuery, type CoachCard } from "../api/queries/coaches";
import { usePickCoachMutation, useUpdateMeMutation } from "../api/queries/me";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import ui from "../styles/ui.module.css";

function detectBrowserTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

export function ChooseCoachPage() {
  const { me } = useAuth();
  const navigate = useNavigate();
  const coachesQuery = useCoachesQuery();
  const updateMe = useUpdateMeMutation();
  const pickCoach = usePickCoachMutation();

  const isFirstSignIn = !me?.link;
  const initialTz =
    me?.actor.timezone && me.actor.timezone !== "UTC" ? me.actor.timezone : detectBrowserTimezone();

  const [displayName, setDisplayName] = useState(me?.actor.display_name ?? "");
  const [unitPref, setUnitPref] = useState<"kg" | "lb">(me?.actor.unit_pref ?? "kg");
  const [timezone, setTimezone] = useState(initialTz);
  const [profileSaved, setProfileSaved] = useState(false);

  // R-M4 switch confirmation state when member already has an active coach
  const [pendingAction, setPendingAction] = useState<
    { kind: "pick"; coach: CoachCard } | { kind: "auto" } | null
  >(null);

  const saveProfileIfChanged = async () => {
    if (!me) {
      return;
    }
    const cleanName = displayName.trim();
    const cleanTz = timezone.trim() || "UTC";
    const changed =
      (cleanName && cleanName !== me.actor.display_name) ||
      unitPref !== me.actor.unit_pref ||
      cleanTz !== me.actor.timezone;
    if (changed) {
      await updateMe.mutateAsync({
        display_name: cleanName || me.actor.display_name,
        unit_pref: unitPref,
        timezone: cleanTz,
      });
      setProfileSaved(true);
    }
  };

  const handleSaveProfile = async (e: FormEvent) => {
    e.preventDefault();
    setProfileSaved(false);
    await updateMe.mutateAsync({
      display_name: displayName.trim() || me?.actor.display_name,
      unit_pref: unitPref,
      timezone: timezone.trim() || "UTC",
    });
    setProfileSaved(true);
  };

  const executeLinkAction = async (
    action: { kind: "pick"; coach: CoachCard } | { kind: "auto" },
  ) => {
    if (isFirstSignIn) {
      await saveProfileIfChanged();
    }
    if (action.kind === "auto") {
      await pickCoach.mutateAsync({ auto: true });
    } else {
      await pickCoach.mutateAsync({ coach_id: action.coach.id });
    }
    setPendingAction(null);
    navigate(isFirstSignIn ? "/app/about-me?onboarding=1" : "/app", { replace: true });
  };

  const requestLinkAction = (action: { kind: "pick"; coach: CoachCard } | { kind: "auto" }) => {
    if (me?.link) {
      setPendingAction(action);
      return;
    }
    void executeLinkAction(action);
  };

  return (
    <div className={ui.stack}>
      <h1 className={ui.pageTitle}>{isFirstSignIn ? "Welcome to Spotter" : "Choose a coach"}</h1>

      {isFirstSignIn && (
        <section className={ui.card} aria-labelledby="onboarding-heading">
          <h2 id="onboarding-heading" className={ui.sectionTitle}>
            Confirm your details
          </h2>
          <p className={ui.muted}>
            Set your display name, preferred weight unit, and timezone before picking a coach.
          </p>
          <form className={ui.stack} onSubmit={(e) => void handleSaveProfile(e)}>
            <div className={ui.field}>
              <label className={ui.label} htmlFor="onboard-name">
                Display name
              </label>
              <input
                id="onboard-name"
                type="text"
                className={ui.input}
                value={displayName}
                onChange={(e) => setDisplayName(e.target.value)}
                required
              />
            </div>

            <div className={ui.grid2}>
              <div className={ui.field}>
                <label className={ui.label} htmlFor="onboard-unit">
                  Weight unit
                </label>
                <select
                  id="onboard-unit"
                  className={ui.select}
                  value={unitPref}
                  onChange={(e) => setUnitPref(e.target.value as "kg" | "lb")}
                >
                  <option value="kg">Kilograms (kg)</option>
                  <option value="lb">Pounds (lb)</option>
                </select>
              </div>

              <div className={ui.field}>
                <label className={ui.label} htmlFor="onboard-tz">
                  Timezone
                </label>
                <input
                  id="onboard-tz"
                  type="text"
                  className={ui.input}
                  value={timezone}
                  onChange={(e) => setTimezone(e.target.value)}
                  required
                />
              </div>
            </div>

            {updateMe.error ? (
              <ErrorView error={updateMe.error} title="Could not save details" />
            ) : null}
            {profileSaved && (
              <p className={ui.bannerSuccess} role="status">
                Details saved.
              </p>
            )}

            <div>
              <button type="submit" className={ui.secondaryButton} disabled={updateMe.isPending}>
                {updateMe.isPending ? "Saving…" : "Save details"}
              </button>
            </div>
          </form>
        </section>
      )}

      {pendingAction && me?.link && (
        <section className={ui.bannerWarning} role="region" aria-label="Confirm coach switch">
          <div className={ui.stackSm}>
            <p style={{ margin: 0, fontWeight: 700 }}>
              Switch away from {me.link.coach.display_name}?
            </p>
            <p style={{ margin: 0 }}>
              Your current coaching link will end, and your history will remain read-only.
            </p>
            <div className={ui.row}>
              <button
                type="button"
                className={ui.primaryButton}
                disabled={pickCoach.isPending}
                onClick={() => void executeLinkAction(pendingAction)}
              >
                {pickCoach.isPending ? "Switching…" : "Confirm switch"}
              </button>
              <button
                type="button"
                className={ui.secondaryButton}
                disabled={pickCoach.isPending}
                onClick={() => setPendingAction(null)}
              >
                Cancel
              </button>
            </div>
          </div>
        </section>
      )}

      {pickCoach.error ? (
        <ErrorView error={pickCoach.error} title="Could not assign coach" />
      ) : null}

      <section className={ui.stack} aria-labelledby="choose-coach-heading">
        <div className={ui.rowBetween}>
          <h2 id="choose-coach-heading" className={ui.sectionTitle}>
            Available coaches
          </h2>
          <button
            type="button"
            className={ui.secondaryButton}
            disabled={
              pickCoach.isPending || coachesQuery.isLoading || !coachesQuery.data?.items.length
            }
            onClick={() => requestLinkAction({ kind: "auto" })}
          >
            Assign me a coach
          </button>
        </div>

        {coachesQuery.isLoading ? (
          <p className={ui.muted} aria-busy="true">
            Loading coaches…
          </p>
        ) : coachesQuery.error ? (
          <ErrorView
            error={coachesQuery.error}
            title="Could not load coaches"
            onRetry={() => void coachesQuery.refetch()}
          />
        ) : !coachesQuery.data || coachesQuery.data.items.length === 0 ? (
          <Empty
            title="No coaches available right now"
            description="Ask your coach for an invitation link or check back shortly."
          />
        ) : (
          <div className={ui.stack}>
            {coachesQuery.data.items.map((coach) => {
              const isCurrent = me?.link?.coach.id === coach.id;
              return (
                <article key={coach.id} className={ui.card}>
                  <div className={ui.rowBetween}>
                    <div className={ui.row}>
                      {coach.photo_url ? (
                        <img
                          src={coach.photo_url}
                          alt=""
                          className={ui.avatar}
                          width={44}
                          height={44}
                        />
                      ) : (
                        <span className={ui.avatar} aria-hidden="true">
                          {(coach.display_name[0] ?? "C").toUpperCase()}
                        </span>
                      )}
                      <div>
                        <div className={ui.row}>
                          <strong>{coach.display_name}</strong>
                          {coach.kind === "agent" && (
                            <span className={`${ui.badge} ${ui.badgeAi}`}>AI coach</span>
                          )}
                          {isCurrent && (
                            <span className={`${ui.badge} ${ui.badgeSuccess}`}>Current coach</span>
                          )}
                        </div>
                        <p className={ui.muted}>
                          {coach.active_clients} / {coach.max_clients} active clients
                        </p>
                      </div>
                    </div>

                    <button
                      type="button"
                      className={ui.primaryButton}
                      disabled={pickCoach.isPending || isCurrent}
                      aria-label={`Pick ${coach.display_name}`}
                      onClick={() => requestLinkAction({ kind: "pick", coach })}
                    >
                      {isCurrent ? "Current" : "Pick"}
                    </button>
                  </div>

                  {coach.bio && <p style={{ margin: 0 }}>{coach.bio}</p>}

                  {coach.specialties.length > 0 && (
                    <div className={ui.row}>
                      {coach.specialties.map((spec) => (
                        <span key={spec} className={ui.badge}>
                          {spec}
                        </span>
                      ))}
                    </div>
                  )}
                </article>
              );
            })}
          </div>
        )}
      </section>
    </div>
  );
}
