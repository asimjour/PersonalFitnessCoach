import { useEffect, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { useUpdateMeMutation } from "../api/queries/me";
import {
  useLinkProfileQuery,
  usePatchLinkProfileMutation,
  useProfileOptionsQuery,
  type PatchProfileRequest,
} from "../api/queries/profile";
import { ErrorView } from "../components/ErrorView";
import ui from "../styles/ui.module.css";
import styles from "./MemberAboutMePage.module.css";

export const INTAKE_STEPS = [
  { key: "about", title: "About you" },
  { key: "experience_level", title: "Experience level" },
  { key: "training_focus", title: "Training focus" },
  { key: "goals", title: "Goals" },
  { key: "injuries", title: "Injuries & limitations" },
  { key: "current_routine", title: "Current routine" },
  { key: "equipment", title: "Equipment" },
  { key: "schedule", title: "Schedule & preferences" },
] as const;

export type IntakeStepKey = (typeof INTAKE_STEPS)[number]["key"];

export function MemberAboutMePage() {
  const { me } = useAuth();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const linkId = me?.link?.id ?? "";

  const profileQuery = useLinkProfileQuery(linkId, Boolean(linkId));
  const optionsQuery = useProfileOptionsQuery(Boolean(linkId));
  const patchMutation = usePatchLinkProfileMutation(linkId);
  const updateMeMutation = useUpdateMeMutation();

  const [stepIndex, setStepIndex] = useState(0);
  const [showConsentStep, setShowConsentStep] = useState(false);
  const [initialized, setInitialized] = useState(false);
  const [baseVersion, setBaseVersion] = useState(0);

  // Step fields
  const [about, setAbout] = useState("");
  const [experienceLevel, setExperienceLevel] = useState<
    "" | "beginner" | "intermediate" | "advanced"
  >("");
  const [trainingFocus, setTrainingFocus] = useState<string[]>([]);
  const [goals, setGoals] = useState("");
  const [injuryAreas, setInjuryAreas] = useState<string[]>([]);
  const [injuries, setInjuries] = useState("");
  const [daysPerWeek, setDaysPerWeek] = useState<string>("");
  const [sessionMinutes, setSessionMinutes] = useState<string>("");
  const [currentRoutine, setCurrentRoutine] = useState("");
  const [equipment, setEquipment] = useState("");
  const [schedule, setSchedule] = useState("");
  const [preferences, setPreferences] = useState("");
  const [localError, setLocalError] = useState<string | null>(null);

  useEffect(() => {
    if (profileQuery.data && !initialized) {
      const p = profileQuery.data;
      setBaseVersion(p.version);
      setAbout(p.about);
      setExperienceLevel(p.experience_level);
      setTrainingFocus(p.training_focus);
      setGoals(p.goals);
      setInjuryAreas(p.injury_areas);
      setInjuries(p.injuries);
      setDaysPerWeek(p.days_per_week !== null ? String(p.days_per_week) : "");
      setSessionMinutes(p.session_minutes !== null ? String(p.session_minutes) : "");
      setCurrentRoutine(p.current_routine);
      setEquipment(p.equipment);
      setSchedule(p.schedule);
      setPreferences(p.preferences);

      const requestedStep = searchParams.get("step");
      if (requestedStep) {
        const idx = INTAKE_STEPS.findIndex((s) => s.key === requestedStep);
        setStepIndex(idx >= 0 ? idx : 0);
      } else if (p.missing_fields.length > 0) {
        const firstMissing = p.missing_fields[0];
        const idx = INTAKE_STEPS.findIndex((s) => s.key === firstMissing);
        setStepIndex(idx >= 0 ? idx : 0);
      } else {
        setStepIndex(0);
      }
      setInitialized(true);
    }
  }, [profileQuery.data, initialized, searchParams]);

  if (!linkId) {
    return (
      <div className={ui.stack}>
        <h1 className={ui.pageTitle}>About you</h1>
        <p className={ui.muted}>Pick a coach first to fill out your training profile.</p>
        <button type="button" className={ui.primaryButton} onClick={() => navigate("/app/coaches")}>
          Choose a coach
        </button>
      </div>
    );
  }

  if (profileQuery.isLoading || optionsQuery.isLoading || !initialized) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading your profile…
      </p>
    );
  }

  if (profileQuery.error) {
    return (
      <ErrorView
        error={profileQuery.error}
        title="Could not load profile"
        onRetry={() => void profileQuery.refetch()}
      />
    );
  }
  if (optionsQuery.error) {
    return (
      <ErrorView
        error={optionsQuery.error}
        title="Could not load profile options"
        onRetry={() => void optionsQuery.refetch()}
      />
    );
  }

  const options = optionsQuery.data!;
  const currentStep = INTAKE_STEPS[stepIndex] ?? INTAKE_STEPS[0];
  const progressPct = Math.round(((stepIndex + 1) / INTAKE_STEPS.length) * 100);

  const toggleChip = (value: string, list: string[], setter: (next: string[]) => void) => {
    if (list.includes(value)) {
      setter(list.filter((item) => item !== value));
    } else {
      setter([...list, value]);
    }
  };

  const buildStepPayload = (): PatchProfileRequest | null => {
    setLocalError(null);
    switch (currentStep.key) {
      case "about":
        return { base_version: baseVersion, about };
      case "experience_level":
        return { base_version: baseVersion, experience_level: experienceLevel };
      case "training_focus":
        return { base_version: baseVersion, training_focus: trainingFocus };
      case "goals":
        return { base_version: baseVersion, goals };
      case "injuries":
        return { base_version: baseVersion, injury_areas: injuryAreas, injuries };
      case "current_routine": {
        let parsedDays: number | null = null;
        if (daysPerWeek.trim() !== "") {
          const n = Number(daysPerWeek);
          if (!Number.isInteger(n) || n < 0 || n > 7) {
            setLocalError("Days per week must be a whole number between 0 and 7.");
            return null;
          }
          parsedDays = n;
        }
        let parsedMins: number | null = null;
        if (sessionMinutes.trim() !== "") {
          const n = Number(sessionMinutes);
          if (!Number.isInteger(n) || n < 10 || n > 240) {
            setLocalError("Session length must be a whole number between 10 and 240 minutes.");
            return null;
          }
          parsedMins = n;
        }
        return {
          base_version: baseVersion,
          days_per_week: parsedDays,
          session_minutes: parsedMins,
          current_routine: currentRoutine,
        };
      }
      case "equipment":
        return { base_version: baseVersion, equipment };
      case "schedule":
        return { base_version: baseVersion, schedule, preferences };
    }
  };

  const finishOrAskConsent = () => {
    if (me?.actor.ai_planning_consent == null) {
      setShowConsentStep(true);
    } else {
      navigate("/app", { replace: true });
    }
  };

  const handleNext = async () => {
    const payload = buildStepPayload();
    if (!payload) {
      return;
    }
    try {
      const updated = await patchMutation.mutateAsync(payload);
      if ("version" in updated) {
        setBaseVersion(updated.version);
      }
      if (stepIndex < INTAKE_STEPS.length - 1) {
        setStepIndex((i) => i + 1);
      } else {
        finishOrAskConsent();
      }
    } catch {
      // Displayed via ErrorView below
    }
  };

  const handleSkip = () => {
    setLocalError(null);
    if (stepIndex < INTAKE_STEPS.length - 1) {
      setStepIndex((i) => i + 1);
    } else {
      finishOrAskConsent();
    }
  };

  const handleConsentChoice = async (allow: boolean) => {
    try {
      await updateMeMutation.mutateAsync({ ai_planning_consent: allow });
      navigate("/app", { replace: true });
    } catch {
      // Displayed via ErrorView below
    }
  };

  if (showConsentStep) {
    return (
      <div className={ui.stack}>
        <div className={ui.rowBetween}>
          <h1 className={ui.pageTitle}>About you</h1>
          <button
            type="button"
            className={ui.secondaryButton}
            onClick={() => navigate("/app", { replace: true })}
          >
            Later
          </button>
        </div>

        <section className={ui.card} aria-labelledby="ai-consent-heading">
          <h2 id="ai-consent-heading" className={ui.sectionTitle}>
            AI-assisted planning
          </h2>
          <p style={{ margin: 0 }}>
            Let your coach use AI (Google Gemini) to help draft your sessions from these answers?
          </p>
          <p className={ui.muted} style={{ margin: 0 }}>
            Your coach always reviews and approves every session before you see it. You can change
            this anytime in Me.
          </p>

          {updateMeMutation.error ? (
            <ErrorView error={updateMeMutation.error} title="Could not save preference" />
          ) : null}

          <div className={ui.row}>
            <button
              type="button"
              className={ui.primaryButton}
              disabled={updateMeMutation.isPending}
              onClick={() => void handleConsentChoice(true)}
            >
              Yes
            </button>
            <button
              type="button"
              className={ui.secondaryButton}
              disabled={updateMeMutation.isPending}
              onClick={() => void handleConsentChoice(false)}
            >
              No
            </button>
          </div>
        </section>
      </div>
    );
  }

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <h1 className={ui.pageTitle}>About you</h1>
        <button
          type="button"
          className={ui.secondaryButton}
          onClick={() => navigate("/app", { replace: true })}
        >
          Later
        </button>
      </div>

      {stepIndex === 0 && (
        <p className={ui.muted} style={{ margin: 0 }}>
          Your coach will see these answers so they can build the right plan for you.
        </p>
      )}

      <div className={ui.stackSm}>
        <div className={ui.rowBetween}>
          <span className={ui.muted}>
            Step {stepIndex + 1} of {INTAKE_STEPS.length}: <strong>{currentStep.title}</strong>
          </span>
          <span className={ui.muted}>{progressPct}%</span>
        </div>
        <div
          className={styles.progressTrack}
          role="progressbar"
          aria-label="Profile progress"
          aria-valuenow={stepIndex + 1}
          aria-valuemin={1}
          aria-valuemax={INTAKE_STEPS.length}
        >
          <div className={styles.progressFill} style={{ width: `${progressPct}%` }} />
        </div>
      </div>

      <section className={ui.card} aria-labelledby="intake-step-heading">
        <h2 id="intake-step-heading" className={ui.sectionTitle}>
          {currentStep.title}
        </h2>

        {currentStep.key === "about" && (
          <div className={ui.stackSm}>
            <p className={ui.muted}>Tell your coach a bit about yourself. For example:</p>
            <ul className={styles.prompts}>
              <li>Your training background and what brought you here</li>
              <li>Daily activity level (desk job, on your feet, active sport)</li>
              <li>Anything you want your coach to keep in mind</li>
            </ul>
            <div className={ui.field}>
              <label className={ui.label} htmlFor="intake-about">
                Tell us about yourself
              </label>
              <textarea
                id="intake-about"
                className={ui.textarea}
                rows={4}
                value={about}
                onChange={(e) => setAbout(e.target.value)}
                placeholder="Share a quick intro for your coach…"
              />
            </div>
          </div>
        )}

        {currentStep.key === "experience_level" && (
          <div className={ui.stackSm}>
            <p className={ui.muted}>Which best describes your training experience?</p>
            <div
              className={styles.chipGroup}
              role="radiogroup"
              aria-label="Experience level choices"
            >
              {options.experience_levels.map((opt) => {
                const selected = experienceLevel === opt.value;
                return (
                  <button
                    key={opt.value}
                    type="button"
                    role="radio"
                    aria-checked={selected}
                    className={`${styles.chip} ${selected ? styles.chipSelected : ""}`}
                    onClick={() =>
                      setExperienceLevel(opt.value as "beginner" | "intermediate" | "advanced")
                    }
                  >
                    {opt.label}
                  </button>
                );
              })}
            </div>
          </div>
        )}

        {currentStep.key === "training_focus" && (
          <div className={ui.stackSm}>
            <p className={ui.muted}>Select all areas you want to focus on.</p>
            <div className={styles.chipGroup} role="group" aria-label="Training focus choices">
              {options.training_focuses.map((opt) => {
                const selected = trainingFocus.includes(opt.value);
                return (
                  <button
                    key={opt.value}
                    type="button"
                    aria-pressed={selected}
                    className={`${styles.chip} ${selected ? styles.chipSelected : ""}`}
                    onClick={() => toggleChip(opt.value, trainingFocus, setTrainingFocus)}
                  >
                    {opt.label}
                  </button>
                );
              })}
            </div>
          </div>
        )}

        {currentStep.key === "goals" && (
          <div className={ui.field}>
            <label className={ui.label} htmlFor="intake-goals">
              What are your main goals?
            </label>
            <textarea
              id="intake-goals"
              className={ui.textarea}
              rows={4}
              value={goals}
              onChange={(e) => setGoals(e.target.value)}
              placeholder="e.g. Build strength, do 5 pull-ups, stay pain-free…"
            />
          </div>
        )}

        {currentStep.key === "injuries" && (
          <div className={ui.stack}>
            <div className={ui.stackSm}>
              <div className={ui.rowBetween}>
                <span className={ui.label}>Any painful or sensitive areas?</span>
                <button
                  type="button"
                  className={ui.secondaryButton}
                  onClick={() => {
                    setInjuryAreas([]);
                    setInjuries("None");
                  }}
                >
                  No current injuries
                </button>
              </div>
              <div className={styles.chipGroup} role="group" aria-label="Injury area choices">
                {options.injury_areas.map((opt) => {
                  const selected = injuryAreas.includes(opt.value);
                  return (
                    <button
                      key={opt.value}
                      type="button"
                      aria-pressed={selected}
                      className={`${styles.chip} ${selected ? styles.chipSelected : ""}`}
                      onClick={() => toggleChip(opt.value, injuryAreas, setInjuryAreas)}
                    >
                      {opt.label}
                    </button>
                  );
                })}
              </div>
            </div>

            <div className={ui.field}>
              <label className={ui.label} htmlFor="intake-injuries-details">
                Injury details (optional)
              </label>
              <textarea
                id="intake-injuries-details"
                className={ui.textarea}
                rows={3}
                value={injuries}
                onChange={(e) => setInjuries(e.target.value)}
                placeholder="Describe any past injuries, surgeries, or movements to avoid…"
              />
            </div>
          </div>
        )}

        {currentStep.key === "current_routine" && (
          <div className={ui.stack}>
            <div className={ui.grid2}>
              <div className={ui.field}>
                <label className={ui.label} htmlFor="intake-days">
                  Days per week (0–7)
                </label>
                <input
                  id="intake-days"
                  type="number"
                  min={0}
                  max={7}
                  step={1}
                  className={ui.input}
                  value={daysPerWeek}
                  onChange={(e) => setDaysPerWeek(e.target.value)}
                  placeholder="e.g. 3"
                />
              </div>

              <div className={ui.field}>
                <label className={ui.label} htmlFor="intake-minutes">
                  Session length in minutes (10–240)
                </label>
                <input
                  id="intake-minutes"
                  type="number"
                  min={10}
                  max={240}
                  step={5}
                  className={ui.input}
                  value={sessionMinutes}
                  onChange={(e) => setSessionMinutes(e.target.value)}
                  placeholder="e.g. 45"
                />
              </div>
            </div>

            <div className={ui.field}>
              <label className={ui.label} htmlFor="intake-routine">
                What do you do right now?
              </label>
              <textarea
                id="intake-routine"
                className={ui.textarea}
                rows={3}
                value={currentRoutine}
                onChange={(e) => setCurrentRoutine(e.target.value)}
                placeholder="e.g. Run twice a week and do light dumbbells at home…"
              />
            </div>
          </div>
        )}

        {currentStep.key === "equipment" && (
          <div className={ui.field}>
            <label className={ui.label} htmlFor="intake-equipment">
              What equipment do you have access to?
            </label>
            <textarea
              id="intake-equipment"
              className={ui.textarea}
              rows={3}
              value={equipment}
              onChange={(e) => setEquipment(e.target.value)}
              placeholder="e.g. Commercial gym, adjustable dumbbells and pull-up bar at home…"
            />
          </div>
        )}

        {currentStep.key === "schedule" && (
          <div className={ui.stack}>
            <div className={ui.field}>
              <label className={ui.label} htmlFor="intake-schedule">
                Preferred training schedule
              </label>
              <input
                id="intake-schedule"
                type="text"
                className={ui.input}
                value={schedule}
                onChange={(e) => setSchedule(e.target.value)}
                placeholder="e.g. Mon / Wed / Fri before work"
              />
            </div>

            <div className={ui.field}>
              <label className={ui.label} htmlFor="intake-preferences">
                Training preferences
              </label>
              <textarea
                id="intake-preferences"
                className={ui.textarea}
                rows={3}
                value={preferences}
                onChange={(e) => setPreferences(e.target.value)}
                placeholder="Exercises you enjoy or dislike, coaching style preferences…"
              />
            </div>
          </div>
        )}

        {localError && (
          <p className={ui.errorText} role="alert">
            {localError}
          </p>
        )}
        {patchMutation.error ? (
          <ErrorView error={patchMutation.error} title="Could not save step" />
        ) : null}

        <div className={styles.actions}>
          <button
            type="button"
            className={ui.secondaryButton}
            disabled={stepIndex === 0 || patchMutation.isPending}
            onClick={() => {
              setLocalError(null);
              setStepIndex((i) => Math.max(0, i - 1));
            }}
          >
            Back
          </button>

          <div className={ui.row}>
            <button
              type="button"
              className={ui.secondaryButton}
              disabled={patchMutation.isPending}
              onClick={handleSkip}
            >
              Skip
            </button>
            <button
              type="button"
              className={ui.primaryButton}
              disabled={patchMutation.isPending}
              onClick={() => void handleNext()}
            >
              {patchMutation.isPending
                ? "Saving…"
                : stepIndex === INTAKE_STEPS.length - 1
                  ? "Finish"
                  : "Next"}
            </button>
          </div>
        </div>
      </section>
    </div>
  );
}
