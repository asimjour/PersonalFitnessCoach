import { useEffect, useState, type FormEvent } from "react";
import { ApiError } from "../api/client";
import {
  useLinkProfileQuery,
  useLinkProfileVersionsQuery,
  usePatchLinkProfileMutation,
  type PatchProfileRequest,
  type ProfileVersion,
} from "../api/queries/profile";
import { ErrorView } from "./ErrorView";
import { ProvenanceBadge } from "./ProvenanceBadge";
import { formatDateTime } from "../lib/format";
import ui from "../styles/ui.module.css";

interface ProfileEditorProps {
  linkId: string;
  allowSummary: boolean;
  showVersions?: boolean;
  timezone?: string;
  initialOverride?: Partial<PatchProfileRequest> | null;
  submitLabel?: string;
  onCustomSubmit?: (payload: PatchProfileRequest) => Promise<void>;
}

export function ProfileEditor({
  linkId,
  allowSummary,
  showVersions = false,
  timezone = "UTC",
  initialOverride = null,
  submitLabel = "Save profile",
  onCustomSubmit,
}: ProfileEditorProps) {
  const profileQuery = useLinkProfileQuery(linkId);
  const versionsQuery = useLinkProfileVersionsQuery(linkId, showVersions);
  const patchMutation = usePatchLinkProfileMutation(linkId);

  const [baseVersion, setBaseVersion] = useState<number>(0);
  const [goals, setGoals] = useState("");
  const [injuries, setInjuries] = useState("");
  const [equipment, setEquipment] = useState("");
  const [schedule, setSchedule] = useState("");
  const [preferences, setPreferences] = useState("");
  const [summary, setSummary] = useState("");
  const [initialized, setInitialized] = useState(false);

  const [savedNotice, setSavedNotice] = useState(false);
  const [conflictLatest, setConflictLatest] = useState<ProfileVersion | null>(null);

  useEffect(() => {
    if (profileQuery.data && !initialized) {
      const p = profileQuery.data;
      setBaseVersion(p.version);
      setGoals(initialOverride?.goals ?? p.goals);
      setInjuries(initialOverride?.injuries ?? p.injuries);
      setEquipment(initialOverride?.equipment ?? p.equipment);
      setSchedule(initialOverride?.schedule ?? p.schedule);
      setPreferences(initialOverride?.preferences ?? p.preferences);
      setSummary(initialOverride?.summary ?? p.summary);
      setInitialized(true);
    }
  }, [profileQuery.data, initialized, initialOverride]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setSavedNotice(false);
    setConflictLatest(null);

    const payload: PatchProfileRequest = {
      base_version: baseVersion,
      goals,
      injuries,
      equipment,
      schedule,
      preferences,
      ...(allowSummary ? { summary } : {}),
    };

    try {
      if (onCustomSubmit) {
        await onCustomSubmit(payload);
      } else {
        const res = await patchMutation.mutateAsync(payload);
        if ("version" in res) {
          setBaseVersion(res.version);
        }
      }
      setSavedNotice(true);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        const refreshed = await profileQuery.refetch();
        if (refreshed.data) {
          setConflictLatest(refreshed.data);
        }
      }
    }
  };

  const handleReapply = () => {
    if (!conflictLatest) {
      return;
    }
    setBaseVersion(conflictLatest.version);
    setConflictLatest(null);
  };

  const handleUseLatest = () => {
    if (!conflictLatest) {
      return;
    }
    setBaseVersion(conflictLatest.version);
    setGoals(conflictLatest.goals);
    setInjuries(conflictLatest.injuries);
    setEquipment(conflictLatest.equipment);
    setSchedule(conflictLatest.schedule);
    setPreferences(conflictLatest.preferences);
    setSummary(conflictLatest.summary);
    setConflictLatest(null);
  };

  if (profileQuery.isLoading) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading client profile…
      </p>
    );
  }
  if (profileQuery.error) {
    return (
      <ErrorView
        error={profileQuery.error}
        title="Could not load client profile"
        onRetry={() => void profileQuery.refetch()}
      />
    );
  }

  return (
    <div className={ui.stack}>
      {conflictLatest && (
        <section className={ui.bannerWarning} role="alert">
          <div className={ui.stackSm}>
            <p style={{ margin: 0, fontWeight: 700 }}>
              Profile updated elsewhere (now version {conflictLatest.version}).
            </p>
            <p style={{ margin: 0 }}>
              Latest goals: {conflictLatest.goals || "—"} | Injuries:{" "}
              {conflictLatest.injuries || "—"} | Equipment: {conflictLatest.equipment || "—"}
            </p>
            <div className={ui.row}>
              <button type="button" className={ui.primaryButton} onClick={handleReapply}>
                Reapply my edits onto v{conflictLatest.version}
              </button>
              <button type="button" className={ui.secondaryButton} onClick={handleUseLatest}>
                Discard mine and load v{conflictLatest.version}
              </button>
            </div>
          </div>
        </section>
      )}

      <form className={ui.card} onSubmit={(e) => void handleSubmit(e)}>
        <div className={ui.rowBetween}>
          <strong>Training profile (version {baseVersion})</strong>
          {profileQuery.data && profileQuery.data.version > 0 && (
            <ProvenanceBadge provenance={profileQuery.data.provenance} />
          )}
        </div>

        <div className={ui.field}>
          <label className={ui.label} htmlFor={`prof-goals-${linkId}`}>
            Goals
          </label>
          <textarea
            id={`prof-goals-${linkId}`}
            className={ui.textarea}
            value={goals}
            onChange={(e) => setGoals(e.target.value)}
          />
        </div>

        <div className={ui.field}>
          <label className={ui.label} htmlFor={`prof-injuries-${linkId}`}>
            Injuries &amp; limitations
          </label>
          <textarea
            id={`prof-injuries-${linkId}`}
            className={ui.textarea}
            value={injuries}
            onChange={(e) => setInjuries(e.target.value)}
          />
        </div>

        <div className={ui.grid2}>
          <div className={ui.field}>
            <label className={ui.label} htmlFor={`prof-equipment-${linkId}`}>
              Equipment
            </label>
            <input
              id={`prof-equipment-${linkId}`}
              type="text"
              className={ui.input}
              value={equipment}
              onChange={(e) => setEquipment(e.target.value)}
            />
          </div>

          <div className={ui.field}>
            <label className={ui.label} htmlFor={`prof-schedule-${linkId}`}>
              Schedule
            </label>
            <input
              id={`prof-schedule-${linkId}`}
              type="text"
              className={ui.input}
              value={schedule}
              onChange={(e) => setSchedule(e.target.value)}
            />
          </div>
        </div>

        <div className={ui.field}>
          <label className={ui.label} htmlFor={`prof-preferences-${linkId}`}>
            Preferences
          </label>
          <input
            id={`prof-preferences-${linkId}`}
            type="text"
            className={ui.input}
            value={preferences}
            onChange={(e) => setPreferences(e.target.value)}
          />
        </div>

        {allowSummary && (
          <div className={ui.field}>
            <label className={ui.label} htmlFor={`prof-summary-${linkId}`}>
              Coach summary
            </label>
            <textarea
              id={`prof-summary-${linkId}`}
              className={ui.textarea}
              value={summary}
              onChange={(e) => setSummary(e.target.value)}
            />
          </div>
        )}

        {patchMutation.error && !conflictLatest ? (
          <ErrorView error={patchMutation.error} title="Could not save profile" />
        ) : null}
        {savedNotice && (
          <p className={ui.bannerSuccess} role="status">
            Training profile saved (version {baseVersion}).
          </p>
        )}

        <div>
          <button type="submit" className={ui.primaryButton} disabled={patchMutation.isPending}>
            {patchMutation.isPending ? "Saving…" : submitLabel}
          </button>
        </div>
      </form>

      {showVersions && versionsQuery.data && versionsQuery.data.items.length > 0 && (
        <section className={ui.card} aria-labelledby="profile-versions-heading">
          <h2 id="profile-versions-heading" className={ui.sectionTitle}>
            Version history
          </h2>
          <div className={ui.stackSm}>
            {versionsQuery.data.items.map((v) => (
              <div
                key={v.version}
                style={{ borderTop: "1px solid var(--color-border)", paddingTop: "var(--space-2)" }}
              >
                <div className={ui.rowBetween}>
                  <strong>Version {v.version}</strong>
                  <span className={ui.muted}>{formatDateTime(v.created_at, timezone)}</span>
                </div>
                <ProvenanceBadge provenance={v.provenance} />
                {v.goals && <p className={ui.muted}>Goals: {v.goals}</p>}
                {v.summary && <p className={ui.muted}>Summary: {v.summary}</p>}
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
