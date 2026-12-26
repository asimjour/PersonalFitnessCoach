import { useEffect, useState } from "react";
import {
  CartesianGrid,
  Legend,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";
import { useExercisesQuery } from "../api/queries/exercises";
import { useLinkProgressQuery } from "../api/queries/history";
import { Empty } from "./Empty";
import { ErrorView } from "./ErrorView";
import { formatWeight, kgToDisplayNumber, type WeightUnit } from "../lib/units";
import ui from "../styles/ui.module.css";

interface ProgressViewProps {
  linkId: string;
  unit: WeightUnit;
}

export function ProgressView({ linkId, unit }: ProgressViewProps) {
  const exercisesQuery = useExercisesQuery("");
  const exercises = exercisesQuery.data?.items ?? [];
  const [exerciseId, setExerciseId] = useState("");

  useEffect(() => {
    if (!exerciseId && exercises[0]) {
      setExerciseId(exercises[0].id);
    }
  }, [exerciseId, exercises]);

  const progressQuery = useLinkProgressQuery(linkId, exerciseId, Boolean(exerciseId));

  if (exercisesQuery.isLoading) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading exercises…
      </p>
    );
  }
  if (exercisesQuery.error) {
    return (
      <ErrorView
        error={exercisesQuery.error}
        title="Could not load exercises"
        onRetry={() => void exercisesQuery.refetch()}
      />
    );
  }

  const chartData = (progressQuery.data?.days ?? []).map((d) => ({
    date: d.date,
    bestWeight: d.best_weight_kg !== null ? kgToDisplayNumber(d.best_weight_kg, unit) : null,
    estimated1RM:
      d.best_estimated_1rm_kg !== null ? kgToDisplayNumber(d.best_estimated_1rm_kg, unit) : null,
  }));

  return (
    <div className={ui.stack}>
      <div className={ui.field} style={{ maxWidth: "360px" }}>
        <label className={ui.label} htmlFor="progress-exercise">
          Exercise
        </label>
        <select
          id="progress-exercise"
          className={ui.select}
          value={exerciseId}
          onChange={(e) => setExerciseId(e.target.value)}
        >
          {exercises.map((ex) => (
            <option key={ex.id} value={ex.id}>
              {ex.name}
            </option>
          ))}
        </select>
      </div>

      {progressQuery.isLoading ? (
        <p className={ui.muted} aria-busy="true">
          Loading progress…
        </p>
      ) : progressQuery.error ? (
        <ErrorView
          error={progressQuery.error}
          title="Could not load progress"
          onRetry={() => void progressQuery.refetch()}
        />
      ) : !progressQuery.data || progressQuery.data.days.length === 0 ? (
        <Empty
          title="No logged sets for this exercise yet"
          description="Complete sessions containing this exercise to see strength trends and personal records."
        />
      ) : (
        <div className={ui.stack}>
          <section className={ui.card} aria-label="Strength chart">
            <h2 className={ui.sectionTitle}>Best weight &amp; estimated 1RM ({unit})</h2>
            <div style={{ width: "100%", height: "260px" }}>
              <ResponsiveContainer width="100%" height="100%">
                <LineChart data={chartData}>
                  <CartesianGrid strokeDasharray="3 3" />
                  <XAxis dataKey="date" />
                  <YAxis unit={` ${unit}`} />
                  <Tooltip />
                  <Legend />
                  <Line
                    type="monotone"
                    dataKey="bestWeight"
                    name={`Best weight (${unit})`}
                    stroke="#1d4ed8"
                    strokeWidth={2}
                  />
                  <Line
                    type="monotone"
                    dataKey="estimated1RM"
                    name={`Est. 1RM (${unit})`}
                    stroke="#7c3aed"
                    strokeWidth={2}
                  />
                </LineChart>
              </ResponsiveContainer>
            </div>
          </section>

          <section className={ui.card} aria-label="Personal records">
            <h2 className={ui.sectionTitle}>Personal records</h2>
            <div className={ui.grid2}>
              <div>
                <p className={ui.muted}>Heaviest weight</p>
                <strong>
                  {progressQuery.data.records.heaviest_weight
                    ? `${formatWeight(progressQuery.data.records.heaviest_weight.weight_kg, unit)} × ${progressQuery.data.records.heaviest_weight.reps} (${progressQuery.data.records.heaviest_weight.date})`
                    : "—"}
                </strong>
              </div>
              <div>
                <p className={ui.muted}>Best estimated 1RM</p>
                <strong>
                  {progressQuery.data.records.best_estimated_1rm
                    ? `${formatWeight(progressQuery.data.records.best_estimated_1rm.estimated_1rm_kg, unit)} (${progressQuery.data.records.best_estimated_1rm.date})`
                    : "—"}
                </strong>
              </div>
            </div>

            {progressQuery.data.records.most_reps_by_weight.length > 0 && (
              <div className={ui.tableWrap}>
                <table className={ui.table}>
                  <thead>
                    <tr>
                      <th>Weight</th>
                      <th>Most reps</th>
                      <th>Date</th>
                    </tr>
                  </thead>
                  <tbody>
                    {progressQuery.data.records.most_reps_by_weight.map((r) => (
                      <tr key={`${r.weight_kg}-${r.date}`}>
                        <td>{formatWeight(r.weight_kg, unit)}</td>
                        <td>{r.max_reps}</td>
                        <td>{r.date}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        </div>
      )}
    </div>
  );
}
