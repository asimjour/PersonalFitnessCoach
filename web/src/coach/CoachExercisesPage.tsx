import { useState, type FormEvent } from "react";
import { useCreateExerciseMutation, useExercisesQuery } from "../api/queries/exercises";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import ui from "../styles/ui.module.css";

export function CoachExercisesPage() {
  const [search, setSearch] = useState("");
  const exercisesQuery = useExercisesQuery(search);
  const createExercise = useCreateExerciseMutation();

  const [name, setName] = useState("");
  const [muscleGroup, setMuscleGroup] = useState("");
  const [equipment, setEquipment] = useState("");
  const [description, setDescription] = useState("");
  const [createdNotice, setCreatedNotice] = useState<string | null>(null);

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault();
    setCreatedNotice(null);
    const created = await createExercise.mutateAsync({
      name: name.trim(),
      muscle_group: muscleGroup.trim() || undefined,
      equipment: equipment.trim() || undefined,
      description: description.trim() || undefined,
    });
    setName("");
    setMuscleGroup("");
    setEquipment("");
    setDescription("");
    setCreatedNotice(`Added "${created.name}" to your library.`);
  };

  return (
    <div className={ui.stack}>
      <h1 className={ui.pageTitle}>Exercises</h1>

      <section className={ui.card} aria-labelledby="add-exercise-heading">
        <h2 id="add-exercise-heading" className={ui.sectionTitle}>
          Add own exercise
        </h2>
        <form className={ui.stack} onSubmit={(e) => void handleCreate(e)}>
          <div className={ui.grid2}>
            <div className={ui.field}>
              <label className={ui.label} htmlFor="ex-name">
                Exercise name
              </label>
              <input
                id="ex-name"
                type="text"
                className={ui.input}
                value={name}
                onChange={(e) => setName(e.target.value)}
                required
              />
            </div>

            <div className={ui.field}>
              <label className={ui.label} htmlFor="ex-muscle">
                Muscle group
              </label>
              <input
                id="ex-muscle"
                type="text"
                className={ui.input}
                value={muscleGroup}
                onChange={(e) => setMuscleGroup(e.target.value)}
                placeholder="e.g. legs"
              />
            </div>

            <div className={ui.field}>
              <label className={ui.label} htmlFor="ex-equipment">
                Equipment
              </label>
              <input
                id="ex-equipment"
                type="text"
                className={ui.input}
                value={equipment}
                onChange={(e) => setEquipment(e.target.value)}
                placeholder="e.g. barbell"
              />
            </div>
          </div>

          <div className={ui.field}>
            <label className={ui.label} htmlFor="ex-desc">
              Description
            </label>
            <textarea
              id="ex-desc"
              className={ui.textarea}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Optional coaching cues"
            />
          </div>

          {createExercise.error ? (
            <ErrorView error={createExercise.error} title="Could not add exercise" />
          ) : null}
          {createdNotice && (
            <p className={ui.bannerSuccess} role="status">
              {createdNotice}
            </p>
          )}

          <div>
            <button type="submit" className={ui.primaryButton} disabled={createExercise.isPending}>
              {createExercise.isPending ? "Adding…" : "Add exercise"}
            </button>
          </div>
        </form>
      </section>

      <section className={ui.stack} aria-labelledby="exercise-library-heading">
        <div className={ui.rowBetween}>
          <h2 id="exercise-library-heading" className={ui.sectionTitle}>
            Exercise library
          </h2>
          <div className={ui.field} style={{ minWidth: "240px" }}>
            <label className={ui.label} htmlFor="ex-search">
              Search exercises
            </label>
            <input
              id="ex-search"
              type="search"
              className={ui.input}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Filter by name…"
            />
          </div>
        </div>

        {exercisesQuery.isLoading ? (
          <p className={ui.muted} aria-busy="true">
            Loading exercises…
          </p>
        ) : exercisesQuery.error ? (
          <ErrorView
            error={exercisesQuery.error}
            title="Could not load exercises"
            onRetry={() => void exercisesQuery.refetch()}
          />
        ) : !exercisesQuery.data || exercisesQuery.data.items.length === 0 ? (
          <Empty
            title="No matching exercises"
            description="Try a different search term or add your own custom exercise above."
          />
        ) : (
          <div className={ui.tableWrap}>
            <table className={ui.table}>
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Muscle group</th>
                  <th>Equipment</th>
                  <th>Scope</th>
                </tr>
              </thead>
              <tbody>
                {exercisesQuery.data.items.map((ex) => (
                  <tr key={ex.id}>
                    <td>
                      <strong>{ex.name}</strong>
                      {ex.description && <div className={ui.muted}>{ex.description}</div>}
                    </td>
                    <td>{ex.muscle_group || "—"}</td>
                    <td>{ex.equipment || "—"}</td>
                    <td>
                      <span className={ui.badge}>{ex.owner_coach_id ? "Own" : "Shared"}</span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}
