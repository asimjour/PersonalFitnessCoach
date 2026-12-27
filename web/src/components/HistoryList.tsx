import { Link } from "react-router-dom";
import { useLinkHistoryQuery } from "../api/queries/history";
import { useServerTimeQuery } from "../api/queries/time";
import { Empty } from "./Empty";
import { ErrorView } from "./ErrorView";
import { ExerciseImage } from "./ExerciseImage";
import { ProvenanceBadge } from "./ProvenanceBadge";
import { formatDateTime } from "../lib/format";
import { formatWeight, type WeightUnit } from "../lib/units";
import ui from "../styles/ui.module.css";

const SEVEN_DAYS_MS = 7 * 24 * 60 * 60 * 1000;

interface HistoryListProps {
  linkId: string;
  unit: WeightUnit;
  timezone: string;
  allowCheckInLink?: boolean;
}

export function HistoryList({
  linkId,
  unit,
  timezone,
  allowCheckInLink = false,
}: HistoryListProps) {
  const historyQuery = useLinkHistoryQuery(linkId);
  const timeQuery = useServerTimeQuery(allowCheckInLink);

  if (historyQuery.isLoading) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading workout history…
      </p>
    );
  }
  if (historyQuery.error) {
    return (
      <ErrorView
        error={historyQuery.error}
        title="Could not load history"
        onRetry={() => void historyQuery.refetch()}
      />
    );
  }
  if (!historyQuery.data || historyQuery.data.items.length === 0) {
    return (
      <Empty
        title="No workout history yet"
        description="Completed and skipped sessions will appear here, newest first."
      />
    );
  }

  const nowMs = timeQuery.data ? new Date(timeQuery.data.now).getTime() : Date.now();

  return (
    <div className={ui.stack}>
      {historyQuery.data.items.map((entry) => {
        const exNameMap = new Map(
          entry.session.exercises.map((pe) => [pe.exercise.id, pe.exercise.name]),
        );
        const log = entry.log as typeof entry.log | null;
        const completedAt = log?.completed_at ?? entry.session.completed_at;
        const canAddCheckIn =
          allowCheckInLink &&
          entry.session.status === "completed" &&
          log &&
          !entry.check_in &&
          nowMs - new Date(log.completed_at).getTime() <= SEVEN_DAYS_MS;

        return (
          <article key={entry.session.id} className={ui.card}>
            <div className={ui.rowBetween}>
              <div>
                <strong>{entry.session.title}</strong>
                {completedAt && <p className={ui.muted}>{formatDateTime(completedAt, timezone)}</p>}
              </div>
              <span
                className={`${ui.badge} ${
                  entry.session.status === "completed" ? ui.badgeSuccess : ui.badgeWarning
                }`}
              >
                {entry.session.status}
              </span>
            </div>

            <ProvenanceBadge provenance={entry.session.provenance} />

            {entry.session.exercises.length > 0 && (
              <div className={ui.row} style={{ flexWrap: "wrap" }}>
                {entry.session.exercises.map((pe) => (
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

            {entry.sets.length > 0 && (
              <ul style={{ margin: 0, paddingLeft: "1.25rem", fontSize: "var(--text-sm)" }}>
                {entry.sets.map((s) => (
                  <li key={s.id}>
                    {exNameMap.get(s.exercise_id) ?? "Exercise"} — Set {s.set_number}:{" "}
                    {s.reps !== null ? `${s.reps} reps` : "—"}
                    {s.weight_kg !== null ? ` @ ${formatWeight(s.weight_kg, unit)}` : ""}
                    {s.rpe !== null ? ` (RPE ${s.rpe})` : ""}
                  </li>
                ))}
              </ul>
            )}

            {entry.check_in ? (
              <div className={ui.row}>
                <span className={ui.badge}>Effort {entry.check_in.effort}/10</span>
                <span className={ui.badge}>Feeling {entry.check_in.feeling}/5</span>
                {entry.check_in.pain && (
                  <span className={`${ui.badge} ${ui.badgeDanger}`}>
                    Pain: {entry.check_in.pain_areas.join(", ")}
                  </span>
                )}
                {entry.check_in.note && <span className={ui.muted}>{entry.check_in.note}</span>}
              </div>
            ) : canAddCheckIn && log ? (
              <div>
                <Link to={`/app/check-in/${log.id}`} className={ui.secondaryButton}>
                  Add check-in
                </Link>
              </div>
            ) : null}
          </article>
        );
      })}
    </div>
  );
}
