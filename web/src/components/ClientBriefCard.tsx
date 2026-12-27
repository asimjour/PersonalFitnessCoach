import { useMemo, useState } from "react";
import {
  useLinkProfileQuery,
  useProfileOptionsQuery,
  type LabeledOption,
  type ProfileVersion,
} from "../api/queries/profile";
import { ErrorView } from "./ErrorView";
import ui from "../styles/ui.module.css";
import styles from "./ClientBriefCard.module.css";

function labelMap(options?: LabeledOption[]): Map<string, string> {
  const m = new Map<string, string>();
  if (options) {
    for (const o of options) {
      m.set(o.value, o.label);
    }
  }
  return m;
}

function formatRoutineSummary(p: ProfileVersion): string {
  const parts: string[] = [];
  if (p.days_per_week !== null) {
    parts.push(`${p.days_per_week} ${p.days_per_week === 1 ? "day" : "days"}/week`);
  }
  if (p.session_minutes !== null) {
    parts.push(`${p.session_minutes} min/session`);
  }
  if (p.current_routine) {
    parts.push(p.current_routine);
  }
  return parts.join(" · ");
}

export function ClientBriefCard({ linkId }: { linkId: string }) {
  const profileQuery = useLinkProfileQuery(linkId);
  const optionsQuery = useProfileOptionsQuery();

  const expLabels = useMemo(
    () => labelMap(optionsQuery.data?.experience_levels),
    [optionsQuery.data?.experience_levels],
  );
  const focusLabels = useMemo(
    () => labelMap(optionsQuery.data?.training_focuses),
    [optionsQuery.data?.training_focuses],
  );
  const injuryLabels = useMemo(
    () => labelMap(optionsQuery.data?.injury_areas),
    [optionsQuery.data?.injury_areas],
  );

  if (profileQuery.isLoading) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading client brief…
      </p>
    );
  }
  if (profileQuery.error) {
    return (
      <ErrorView
        error={profileQuery.error}
        title="Could not load client brief"
        onRetry={() => void profileQuery.refetch()}
      />
    );
  }
  const p = profileQuery.data;
  if (!p) {
    return null;
  }

  const routineSummary = formatRoutineSummary(p);
  const hasInjuryHighlight = p.injury_areas.length > 0 || p.injuries.length > 0;

  return (
    <section className={styles.briefCard} aria-labelledby={`client-brief-heading-${linkId}`}>
      <div className={ui.rowBetween}>
        <h2 id={`client-brief-heading-${linkId}`} className={ui.sectionTitle}>
          Client brief
        </h2>
        {p.missing_fields.length > 0 ? (
          <span className={`${ui.badge} ${ui.badgeWarning}`}>
            {8 - p.missing_fields.length} of 8 complete
          </span>
        ) : (
          <span className={`${ui.badge} ${ui.badgeSuccess}`}>Complete</span>
        )}
      </div>

      {hasInjuryHighlight && (
        <div className={styles.injuriesHighlight} aria-label="Client injuries">
          <span className={styles.fieldTitle}>Injuries &amp; areas to watch</span>
          {p.injury_areas.length > 0 && (
            <div className={ui.row}>
              {p.injury_areas.map((area) => (
                <span key={area} className={`${ui.badge} ${ui.badgeDanger}`}>
                  {injuryLabels.get(area) ?? area}
                </span>
              ))}
            </div>
          )}
          {p.injuries && <p className={styles.fieldValue}>{p.injuries}</p>}
        </div>
      )}

      {p.about && (
        <div className={styles.fieldBlock}>
          <span className={styles.fieldTitle}>About</span>
          <p className={styles.fieldValue}>{p.about}</p>
        </div>
      )}

      <div className={styles.grid}>
        <div className={styles.fieldBlock}>
          <span className={styles.fieldTitle}>Experience</span>
          <p className={styles.fieldValue}>
            {p.experience_level
              ? (expLabels.get(p.experience_level) ?? p.experience_level)
              : "Not specified"}
          </p>
        </div>

        <div className={styles.fieldBlock}>
          <span className={styles.fieldTitle}>Focus</span>
          {p.training_focus.length > 0 ? (
            <div className={ui.row}>
              {p.training_focus.map((f) => (
                <span key={f} className={ui.badge}>
                  {focusLabels.get(f) ?? f}
                </span>
              ))}
            </div>
          ) : (
            <p className={ui.muted}>Not specified</p>
          )}
        </div>

        <div className={styles.fieldBlock}>
          <span className={styles.fieldTitle}>Goals</span>
          <p className={styles.fieldValue}>{p.goals || "Not specified"}</p>
        </div>

        <div className={styles.fieldBlock}>
          <span className={styles.fieldTitle}>Current routine</span>
          <p className={styles.fieldValue}>{routineSummary || "Not specified"}</p>
        </div>

        <div className={styles.fieldBlock}>
          <span className={styles.fieldTitle}>Equipment</span>
          <p className={styles.fieldValue}>{p.equipment || "Not specified"}</p>
        </div>

        <div className={styles.fieldBlock}>
          <span className={styles.fieldTitle}>Schedule &amp; preferences</span>
          <p className={styles.fieldValue}>
            {[p.schedule, p.preferences].filter(Boolean).join(" · ") || "Not specified"}
          </p>
        </div>
      </div>

      {!hasInjuryHighlight && (
        <div className={styles.fieldBlock}>
          <span className={styles.fieldTitle}>Injuries</span>
          <p className={ui.muted}>None reported</p>
        </div>
      )}

      {p.summary && (
        <div className={styles.fieldBlock}>
          <span className={styles.fieldTitle}>Coach summary</span>
          <p className={styles.fieldValue}>{p.summary}</p>
        </div>
      )}
    </section>
  );
}

/**
 * Collapsible side panel for the coach Session editor (W-C3).
 * Injury areas stay pinned and visible at the top even when the rest of the brief is collapsed.
 */
export function ClientBriefSidePanel({ linkId }: { linkId: string }) {
  const [expanded, setExpanded] = useState(true);
  const profileQuery = useLinkProfileQuery(linkId);
  const optionsQuery = useProfileOptionsQuery();

  const expLabels = useMemo(
    () => labelMap(optionsQuery.data?.experience_levels),
    [optionsQuery.data?.experience_levels],
  );
  const focusLabels = useMemo(
    () => labelMap(optionsQuery.data?.training_focuses),
    [optionsQuery.data?.training_focuses],
  );
  const injuryLabels = useMemo(
    () => labelMap(optionsQuery.data?.injury_areas),
    [optionsQuery.data?.injury_areas],
  );

  const p = profileQuery.data;

  return (
    <aside className={styles.sidePanel} aria-label="Client brief panel">
      <div className={styles.sidePanelHeader}>
        <strong style={{ fontSize: "var(--text-sm)" }}>Client brief</strong>
        <button
          type="button"
          className={ui.secondaryButton}
          aria-expanded={expanded}
          onClick={() => setExpanded((v) => !v)}
        >
          {expanded ? "Hide brief" : "Show brief"}
        </button>
      </div>

      {/* Injury areas are ALWAYS visible at the top of the panel (W-C3). */}
      <div className={styles.injuriesHighlight} data-testid="session-editor-injuries">
        <span className={styles.fieldTitle}>Injury areas</span>
        {profileQuery.isLoading ? (
          <span className={ui.muted}>Loading…</span>
        ) : p && p.injury_areas.length > 0 ? (
          <div className={ui.row}>
            {p.injury_areas.map((area) => (
              <span key={area} className={`${ui.badge} ${ui.badgeDanger}`}>
                {injuryLabels.get(area) ?? area}
              </span>
            ))}
          </div>
        ) : (
          <span className={ui.muted}>No injury areas flagged</span>
        )}
        {p?.injuries && <p className={styles.fieldValue}>{p.injuries}</p>}
      </div>

      {expanded && p && (
        <div className={ui.stackSm}>
          {p.about && (
            <div className={styles.fieldBlock}>
              <span className={styles.fieldTitle}>About</span>
              <p className={styles.fieldValue}>{p.about}</p>
            </div>
          )}
          <div className={styles.fieldBlock}>
            <span className={styles.fieldTitle}>Experience</span>
            <p className={styles.fieldValue}>
              {p.experience_level ? (expLabels.get(p.experience_level) ?? p.experience_level) : "—"}
            </p>
          </div>
          {p.training_focus.length > 0 && (
            <div className={styles.fieldBlock}>
              <span className={styles.fieldTitle}>Focus</span>
              <div className={ui.row}>
                {p.training_focus.map((f) => (
                  <span key={f} className={ui.badge}>
                    {focusLabels.get(f) ?? f}
                  </span>
                ))}
              </div>
            </div>
          )}
          {p.goals && (
            <div className={styles.fieldBlock}>
              <span className={styles.fieldTitle}>Goals</span>
              <p className={styles.fieldValue}>{p.goals}</p>
            </div>
          )}
          {formatRoutineSummary(p) && (
            <div className={styles.fieldBlock}>
              <span className={styles.fieldTitle}>Routine</span>
              <p className={styles.fieldValue}>{formatRoutineSummary(p)}</p>
            </div>
          )}
          {p.equipment && (
            <div className={styles.fieldBlock}>
              <span className={styles.fieldTitle}>Equipment</span>
              <p className={styles.fieldValue}>{p.equipment}</p>
            </div>
          )}
          {(p.schedule || p.preferences) && (
            <div className={styles.fieldBlock}>
              <span className={styles.fieldTitle}>Schedule &amp; preferences</span>
              <p className={styles.fieldValue}>
                {[p.schedule, p.preferences].filter(Boolean).join(" · ")}
              </p>
            </div>
          )}
        </div>
      )}
    </aside>
  );
}
