import { useEffect, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { useDeleteMyPhotoMutation, usePutMyPhotoMutation } from "../api/queries/images";
import { useUpdateMeMutation } from "../api/queries/me";
import { Avatar } from "../components/Avatar";
import { ErrorView } from "../components/ErrorView";
import { PhotoUploader } from "../components/PhotoUploader";
import { ProfileEditor } from "../components/ProfileEditor";
import { INTAKE_STEPS } from "./MemberAboutMePage";
import ui from "../styles/ui.module.css";

export function MePage() {
  const { me, signOut } = useAuth();
  const updateMe = useUpdateMeMutation();
  const putPhoto = usePutMyPhotoMutation();
  const deletePhoto = useDeleteMyPhotoMutation();

  const [displayName, setDisplayName] = useState(me?.actor.display_name ?? "");
  const [unitPref, setUnitPref] = useState<"kg" | "lb">(me?.actor.unit_pref ?? "kg");
  const [timezone, setTimezone] = useState(me?.actor.timezone ?? "UTC");
  const [aiConsent, setAiConsent] = useState(me?.actor.ai_planning_consent === true);
  const [saved, setSaved] = useState(false);
  const [consentNotice, setConsentNotice] = useState<string | null>(null);

  useEffect(() => {
    if (me) {
      setDisplayName(me.actor.display_name);
      setUnitPref(me.actor.unit_pref);
      setTimezone(me.actor.timezone);
      setAiConsent(me.actor.ai_planning_consent === true);
    }
  }, [me]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setSaved(false);
    await updateMe.mutateAsync({
      display_name: displayName.trim(),
      unit_pref: unitPref,
      timezone: timezone.trim() || "UTC",
    });
    setSaved(true);
  };

  return (
    <div className={ui.stack}>
      <h1 className={ui.pageTitle}>Me</h1>

      <section className={ui.card} aria-labelledby="my-coach-heading">
        <div className={ui.rowBetween}>
          <div className={ui.row}>
            {me?.link && (
              <Avatar
                id={me.link.coach.id}
                name={me.link.coach.display_name}
                photoUrl={me.link.coach.photo_url}
                size="md"
              />
            )}
            <div>
              <h2 id="my-coach-heading" className={ui.sectionTitle}>
                My coach
              </h2>
              {me?.link ? (
                <p className={ui.muted}>
                  <Link to={`/app/coaches/${me.link.coach.id}`}>
                    <strong>{me.link.coach.display_name}</strong>
                  </Link>
                  {me.link.coach.kind === "agent" && (
                    <>
                      {" "}
                      <span className={`${ui.badge} ${ui.badgeAi}`}>AI coach</span>
                    </>
                  )}
                </p>
              ) : (
                <p className={ui.muted}>You do not have an active coach yet.</p>
              )}
            </div>
          </div>
          <div className={ui.row}>
            {me?.link && (
              <Link to={`/app/coaches/${me.link.coach.id}`} className={ui.secondaryButton}>
                View coach profile
              </Link>
            )}
            <Link to="/app/coaches" className={ui.secondaryButton}>
              {me?.link ? "Change coach" : "Choose a coach"}
            </Link>
          </div>
        </div>
      </section>

      {me && (
        <section className={ui.card} aria-labelledby="my-photo-heading">
          <div className={ui.row}>
            <Avatar
              id={me.actor.id}
              name={me.actor.display_name || me.actor.email}
              photoUrl={me.actor.photo_url}
              size="lg"
            />
            <div>
              <h2 id="my-photo-heading" className={ui.sectionTitle}>
                Profile photo
              </h2>
              <p className={ui.muted} style={{ margin: 0 }}>
                Upload a custom square photo or use your Google photo.
              </p>
            </div>
          </div>
          <PhotoUploader
            label="Profile photo file"
            onUploaded={async (imageId) => {
              await putPhoto.mutateAsync(imageId);
            }}
            onResetGoogle={async () => {
              await deletePhoto.mutateAsync();
            }}
            resetting={deletePhoto.isPending}
          />
        </section>
      )}

      <section className={ui.card} aria-labelledby="account-prefs-heading">
        <h2 id="account-prefs-heading" className={ui.sectionTitle}>
          Account preferences
        </h2>
        <form className={ui.stack} onSubmit={(e) => void handleSubmit(e)}>
          <div className={ui.field}>
            <label className={ui.label} htmlFor="me-name">
              Display name
            </label>
            <input
              id="me-name"
              type="text"
              className={ui.input}
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
              required
            />
          </div>

          <div className={ui.grid2}>
            <div className={ui.field}>
              <label className={ui.label} htmlFor="me-unit">
                Weight unit
              </label>
              <select
                id="me-unit"
                className={ui.select}
                value={unitPref}
                onChange={(e) => setUnitPref(e.target.value as "kg" | "lb")}
              >
                <option value="kg">Kilograms (kg)</option>
                <option value="lb">Pounds (lb)</option>
              </select>
            </div>

            <div className={ui.field}>
              <label className={ui.label} htmlFor="me-tz">
                Timezone
              </label>
              <input
                id="me-tz"
                type="text"
                className={ui.input}
                value={timezone}
                onChange={(e) => setTimezone(e.target.value)}
                required
              />
            </div>
          </div>

          {updateMe.error ? (
            <ErrorView error={updateMe.error} title="Could not update preferences" />
          ) : null}
          {saved && (
            <p className={ui.bannerSuccess} role="status">
              Preferences saved.
            </p>
          )}

          <div className={ui.row}>
            <button type="submit" className={ui.primaryButton} disabled={updateMe.isPending}>
              {updateMe.isPending ? "Saving…" : "Save preferences"}
            </button>
            <button type="button" className={ui.secondaryButton} onClick={() => void signOut()}>
              Sign out
            </button>
          </div>
        </form>
      </section>

      <section className={ui.card} aria-labelledby="ai-planning-consent-heading">
        <h2 id="ai-planning-consent-heading" className={ui.sectionTitle}>
          AI-assisted planning
        </h2>
        <p className={ui.muted} style={{ margin: 0 }}>
          Choose whether your human coach can use AI (Google Gemini) to help draft your workout
          sessions from your profile and workout history. Your coach always reviews sessions before
          you see them.
        </p>
        <label className={ui.checkboxLabel}>
          <input
            id="me-ai-consent"
            type="checkbox"
            className={ui.checkbox}
            checked={aiConsent}
            disabled={updateMe.isPending}
            onChange={(e) => {
              const prev = aiConsent;
              const next = e.target.checked;
              setAiConsent(next);
              setConsentNotice(null);
              void updateMe
                .mutateAsync({ ai_planning_consent: next })
                .then(() => {
                  setConsentNotice(
                    next ? "AI-assisted planning allowed." : "AI-assisted planning turned off.",
                  );
                })
                .catch(() => {
                  setAiConsent(prev);
                });
            }}
          />
          Let my coach use AI (Google Gemini) to help draft my sessions
        </label>
        {consentNotice && (
          <p className={ui.bannerSuccess} role="status">
            {consentNotice}
          </p>
        )}
      </section>

      {me?.link && (
        <section className={ui.stack} aria-label="Training profile">
          <div className={ui.card}>
            <div className={ui.rowBetween}>
              <div>
                <h2 className={ui.sectionTitle}>About me</h2>
                <p className={ui.muted} style={{ margin: "var(--space-1) 0 0" }}>
                  Reopen the guided profile flow on any step.
                </p>
              </div>
              <Link to="/app/about-me" className={ui.primaryButton}>
                Edit my profile
              </Link>
            </div>
            <div className={ui.row}>
              {INTAKE_STEPS.map((step) => (
                <Link
                  key={step.key}
                  to={`/app/about-me?step=${step.key}`}
                  className={ui.secondaryButton}
                >
                  {step.title}
                </Link>
              ))}
            </div>
          </div>

          <ProfileEditor
            linkId={me.link.id}
            allowSummary={false}
            timezone={me.actor.timezone}
            submitLabel="Save training profile"
          />
        </section>
      )}

      <section className={ui.card} aria-labelledby="credits-heading">
        <div className={ui.rowBetween}>
          <div>
            <h2 id="credits-heading" className={ui.sectionTitle}>
              Image credits
            </h2>
            <p className={ui.muted} style={{ margin: "var(--space-1) 0 0" }}>
              Attributions and licences for shared exercise illustrations.
            </p>
          </div>
          <Link to="/app/credits" className={ui.secondaryButton}>
            View credits
          </Link>
        </div>
      </section>
    </div>
  );
}
