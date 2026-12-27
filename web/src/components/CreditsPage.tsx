import { Link } from "react-router-dom";
import { useExercisesQuery } from "../api/queries/exercises";
import { Empty } from "./Empty";
import { ErrorView } from "./ErrorView";
import { ExerciseImage } from "./ExerciseImage";
import ui from "../styles/ui.module.css";

interface CreditsPageProps {
  backTo: string;
  backLabel: string;
}

export function CreditsPage({ backTo, backLabel }: CreditsPageProps) {
  const exercisesQuery = useExercisesQuery("");

  const credited = (exercisesQuery.data?.items ?? []).filter(
    (ex) => !ex.owner_coach_id && ex.image_url && ex.image_author && ex.image_license,
  );

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <Link to={backTo} className={ui.secondaryButton}>
          {backLabel}
        </Link>
      </div>

      <div>
        <h1 className={ui.pageTitle}>Exercise image credits</h1>
        <p className={ui.muted} style={{ margin: "var(--space-1) 0 0" }}>
          Shared exercise illustrations are sourced from the open-source{" "}
          <a href="https://wger.de/" target="_blank" rel="noreferrer">
            wger
          </a>{" "}
          exercise database under Creative Commons licences. Exercises without a wger image use
          original Spotter muscle-group pictograms.
        </p>
      </div>

      {exercisesQuery.isLoading ? (
        <p className={ui.muted} aria-busy="true">
          Loading credits…
        </p>
      ) : exercisesQuery.error ? (
        <ErrorView
          error={exercisesQuery.error}
          title="Could not load exercise credits"
          onRetry={() => void exercisesQuery.refetch()}
        />
      ) : credited.length === 0 ? (
        <Empty
          title="No attributed images"
          description="Shared exercise image attributions will appear here."
        />
      ) : (
        <div className={ui.stack}>
          {credited.map((ex) => (
            <article key={ex.id} className={ui.card}>
              <div className={ui.row}>
                <ExerciseImage
                  name={ex.name}
                  muscleGroup={ex.muscle_group}
                  imageUrl={ex.image_url}
                  imageAuthor={ex.image_author}
                  imageLicense={ex.image_license}
                  imageLicenseUrl={ex.image_license_url}
                  imageSourceUrl={ex.image_source_url}
                  size="sm"
                />
                <div className={ui.stackSm}>
                  <strong>{ex.name}</strong>
                  <p className={ui.muted} style={{ margin: 0, fontSize: "var(--text-sm)" }}>
                    Photo: {ex.image_author},{" "}
                    <a href={ex.image_license_url} target="_blank" rel="noreferrer">
                      {ex.image_license}
                    </a>
                    , via{" "}
                    <a href={ex.image_source_url} target="_blank" rel="noreferrer">
                      wger
                    </a>
                  </p>
                </div>
              </div>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}
