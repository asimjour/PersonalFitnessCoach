import { useEffect, useState, type FormEvent } from "react";
import { useAuth } from "../auth/AuthProvider";
import { useUpdateCoachProfileMutation } from "../api/queries/coaches";
import { useDeleteMyPhotoMutation, usePutMyPhotoMutation } from "../api/queries/images";
import { useUpdateMeMutation } from "../api/queries/me";
import { Avatar } from "../components/Avatar";
import { ErrorView } from "../components/ErrorView";
import { PhotoUploader } from "../components/PhotoUploader";
import ui from "../styles/ui.module.css";

export function CoachProfilePage() {
  const { me } = useAuth();
  const updateMe = useUpdateMeMutation();
  const updateProfile = useUpdateCoachProfileMutation();
  const putPhoto = usePutMyPhotoMutation();
  const deletePhoto = useDeleteMyPhotoMutation();

  const [displayName, setDisplayName] = useState(me?.actor.display_name ?? "");
  const [unitPref, setUnitPref] = useState<"kg" | "lb">(me?.actor.unit_pref ?? "kg");
  const [timezone, setTimezone] = useState(me?.actor.timezone ?? "UTC");

  const [bio, setBio] = useState(me?.coach_profile?.bio ?? "");
  const [specialtiesText, setSpecialtiesText] = useState(
    (me?.coach_profile?.specialties ?? []).join(", "),
  );
  const [acceptingClients, setAcceptingClients] = useState(
    me?.coach_profile?.accepting_clients ?? true,
  );
  const [maxClients, setMaxClients] = useState(String(me?.coach_profile?.max_clients ?? 20));
  const [aiInstructions, setAiInstructions] = useState(
    me?.coach_profile?.ai_instructions || me?.coach_profile?.default_ai_instructions || "",
  );
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    if (me) {
      setDisplayName(me.actor.display_name);
      setUnitPref(me.actor.unit_pref);
      setTimezone(me.actor.timezone);
      if (me.coach_profile) {
        setBio(me.coach_profile.bio);
        setSpecialtiesText(me.coach_profile.specialties.join(", "));
        setAcceptingClients(me.coach_profile.accepting_clients);
        setMaxClients(String(me.coach_profile.max_clients));
        setAiInstructions(
          me.coach_profile.ai_instructions || me.coach_profile.default_ai_instructions || "",
        );
      }
    }
  }, [me]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setSaved(false);
    const specialties = specialtiesText
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    const parsedMax = Number.parseInt(maxClients, 10);

    await Promise.all([
      updateMe.mutateAsync({
        display_name: displayName.trim(),
        unit_pref: unitPref,
        timezone: timezone.trim() || "UTC",
      }),
      updateProfile.mutateAsync({
        bio: bio.trim(),
        specialties,
        accepting_clients: acceptingClients,
        max_clients: Number.isNaN(parsedMax) ? 20 : parsedMax,
        ai_instructions: aiInstructions.trim(),
      }),
    ]);
    setSaved(true);
  };

  const saving = updateMe.isPending || updateProfile.isPending;
  const error = updateMe.error ?? updateProfile.error;

  return (
    <div className={ui.stack}>
      <h1 className={ui.pageTitle}>Coach profile</h1>

      {me && (
        <section className={ui.card} aria-labelledby="coach-photo-heading">
          <div className={ui.row}>
            <Avatar
              id={me.actor.id}
              name={me.actor.display_name || me.actor.email}
              photoUrl={me.actor.photo_url}
              size="lg"
            />
            <div>
              <h2 id="coach-photo-heading" className={ui.sectionTitle}>
                Coach photo
              </h2>
              <p className={ui.muted} style={{ margin: 0 }}>
                Shown to members on coach cards, your profile page, and in chat.
              </p>
            </div>
          </div>
          <PhotoUploader
            label="Coach photo file"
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

      <form className={ui.card} onSubmit={(e) => void handleSubmit(e)}>
        <div className={ui.grid2}>
          <div className={ui.field}>
            <label className={ui.label} htmlFor="coach-name">
              Display name
            </label>
            <input
              id="coach-name"
              type="text"
              className={ui.input}
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
              required
            />
          </div>

          <div className={ui.field}>
            <label className={ui.label} htmlFor="coach-unit">
              Weight unit
            </label>
            <select
              id="coach-unit"
              className={ui.select}
              value={unitPref}
              onChange={(e) => setUnitPref(e.target.value as "kg" | "lb")}
            >
              <option value="kg">Kilograms (kg)</option>
              <option value="lb">Pounds (lb)</option>
            </select>
          </div>

          <div className={ui.field}>
            <label className={ui.label} htmlFor="coach-tz">
              Timezone
            </label>
            <input
              id="coach-tz"
              type="text"
              className={ui.input}
              value={timezone}
              onChange={(e) => setTimezone(e.target.value)}
              required
            />
          </div>

          <div className={ui.field}>
            <label className={ui.label} htmlFor="coach-max-clients">
              Max clients
            </label>
            <input
              id="coach-max-clients"
              type="number"
              min={0}
              className={ui.input}
              value={maxClients}
              onChange={(e) => setMaxClients(e.target.value)}
              required
            />
          </div>
        </div>

        <div className={ui.field}>
          <label className={ui.label} htmlFor="coach-bio">
            Bio
          </label>
          <textarea
            id="coach-bio"
            className={ui.textarea}
            value={bio}
            onChange={(e) => setBio(e.target.value)}
            placeholder="Describe your coaching background and style"
          />
        </div>

        <div className={ui.field}>
          <label className={ui.label} htmlFor="coach-specialties">
            Specialties (comma-separated)
          </label>
          <input
            id="coach-specialties"
            type="text"
            className={ui.input}
            value={specialtiesText}
            onChange={(e) => setSpecialtiesText(e.target.value)}
            placeholder="e.g. strength, powerlifting, mobility"
          />
        </div>

        <div className={ui.field}>
          <div className={ui.rowBetween}>
            <label className={ui.label} htmlFor="coach-ai-instructions">
              AI instructions
            </label>
            {me?.coach_profile?.default_ai_instructions && (
              <button
                type="button"
                className={ui.secondaryButton}
                onClick={() => setAiInstructions(me.coach_profile?.default_ai_instructions ?? "")}
              >
                Reset to default template
              </button>
            )}
          </div>
          <textarea
            id="coach-ai-instructions"
            className={ui.textarea}
            rows={6}
            maxLength={4000}
            value={aiInstructions}
            onChange={(e) => setAiInstructions(e.target.value)}
            placeholder="Standing instructions for AI session proposals across all your clients"
          />
          <p className={ui.muted} style={{ margin: 0, fontSize: "var(--text-sm)" }}>
            Guides AI session proposals for your clients. Prefilled with the default template when
            empty. Never shown to members.
          </p>
        </div>

        <label className={ui.checkboxLabel}>
          <input
            type="checkbox"
            className={ui.checkbox}
            checked={acceptingClients}
            onChange={(e) => setAcceptingClients(e.target.checked)}
          />
          Accepting new clients in the coach directory
        </label>

        {error ? <ErrorView error={error} title="Could not save profile" /> : null}
        {saved && (
          <p className={ui.bannerSuccess} role="status">
            Profile saved.
          </p>
        )}

        <div>
          <button type="submit" className={ui.primaryButton} disabled={saving}>
            {saving ? "Saving…" : "Save profile"}
          </button>
        </div>
      </form>
    </div>
  );
}
