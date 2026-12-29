import { useEffect, useState, type FormEvent } from "react";
import {
  useLinkAIInstructionsQuery,
  useUpdateLinkAIInstructionsMutation,
} from "../api/queries/links";
import {
  useAcceptProposalMutation,
  useDeleteSessionMutation,
  useLinkSessionsQuery,
  useProposeSessionMutation,
  useRegenerateProposalMutation,
  type Session,
} from "../api/queries/sessions";
import { ErrorView } from "../components/ErrorView";
import { ExerciseImage } from "../components/ExerciseImage";
import { formatDateTime } from "../lib/format";
import { formatWeight, type WeightUnit } from "../lib/units";
import ui from "../styles/ui.module.css";

interface AIContextShape {
  profile?: {
    about?: string;
    experience_level?: string;
    training_focus?: string[];
    goals?: string;
    injuries?: string;
    injury_areas?: string[];
    current_routine?: string;
    days_per_week?: number | null;
    session_minutes?: number | null;
    equipment?: string;
    schedule?: string;
    preferences?: string;
    summary?: string;
  };
  coach_instructions?: string;
  client_instructions?: string;
  recent_history?: Array<{
    status?: string;
    title?: string;
    days_ago?: number;
    exercises?: Array<{ name?: string; sets?: unknown[] }>;
    check_in?: {
      effort?: number;
      feeling?: number;
      pain?: boolean;
      pain_areas?: string[];
      note?: string;
    } | null;
  }>;
  queued_sessions?: Array<{ title?: string; exercises?: string[] }>;
  exercise_library?: Array<{ id?: string; name?: string }>;
  note?: string;
}

interface CoachProposalsSectionProps {
  linkId: string;
  unit: WeightUnit;
  timezone: string;
  clientConsent: boolean | null | undefined;
  onEditProposal: (proposal: Session) => void;
}

export function CoachProposalsSection({
  linkId,
  unit,
  timezone,
  clientConsent,
  onEditProposal,
}: CoachProposalsSectionProps) {
  const proposalsQuery = useLinkSessionsQuery(linkId, "proposed");
  const aiInstructionsQuery = useLinkAIInstructionsQuery(linkId);
  const saveInstructionsMutation = useUpdateLinkAIInstructionsMutation(linkId);
  const proposeMutation = useProposeSessionMutation(linkId);
  const regenerateMutation = useRegenerateProposalMutation(linkId);
  const acceptMutation = useAcceptProposalMutation(linkId);
  const discardMutation = useDeleteSessionMutation(linkId);

  const [instructionsText, setInstructionsText] = useState("");
  const [instructionsSaved, setInstructionsSaved] = useState(false);

  const [showProposeForm, setShowProposeForm] = useState(false);
  const [proposeNote, setProposeNote] = useState("");
  const [regeneratingId, setRegeneratingId] = useState<string | null>(null);
  const [regenerateNote, setRegenerateNote] = useState("");
  const [actionNotice, setActionNotice] = useState<string | null>(null);

  useEffect(() => {
    if (aiInstructionsQuery.data) {
      setInstructionsText(aiInstructionsQuery.data.text);
    }
  }, [aiInstructionsQuery.data]);

  const proposals = proposalsQuery.data?.items ?? [];
  const hasConsent = clientConsent === true;

  const handleSaveInstructions = async (e: FormEvent) => {
    e.preventDefault();
    setInstructionsSaved(false);
    await saveInstructionsMutation.mutateAsync(instructionsText.trim());
    setInstructionsSaved(true);
  };

  const handlePropose = async (e: FormEvent) => {
    e.preventDefault();
    setActionNotice(null);
    await proposeMutation.mutateAsync(proposeNote);
    setProposeNote("");
    setShowProposeForm(false);
  };

  const handleRegenerate = async (e: FormEvent, sessionId: string) => {
    e.preventDefault();
    setActionNotice(null);
    await regenerateMutation.mutateAsync({ sessionId, note: regenerateNote });
    setRegenerateNote("");
    setRegeneratingId(null);
    setActionNotice("Proposal regenerated.");
  };

  const handleAccept = async (proposal: Session) => {
    setActionNotice(null);
    await acceptMutation.mutateAsync({ sessionId: proposal.id });
    setActionNotice(`Added "${proposal.title}" to the queue.`);
  };

  const handleDiscard = async (proposal: Session) => {
    setActionNotice(null);
    await discardMutation.mutateAsync(proposal.id);
    setActionNotice(`Discarded "${proposal.title}".`);
  };

  return (
    <div className={ui.stack}>
      <section className={ui.card} aria-labelledby="client-ai-instructions-heading">
        <h2 id="client-ai-instructions-heading" className={ui.sectionTitle}>
          AI instructions for this client
        </h2>
        <p className={ui.muted} style={{ margin: 0 }}>
          Client-specific guidance included when drafting AI proposals for this link. Never shown to
          the client.
        </p>

        {aiInstructionsQuery.isLoading ? (
          <p className={ui.muted} aria-busy="true">
            Loading client AI instructions…
          </p>
        ) : aiInstructionsQuery.error ? (
          <ErrorView
            error={aiInstructionsQuery.error}
            title="Could not load client AI instructions"
            onRetry={() => void aiInstructionsQuery.refetch()}
          />
        ) : (
          <form className={ui.stackSm} onSubmit={(e) => void handleSaveInstructions(e)}>
            <div className={ui.field}>
              <label className={ui.label} htmlFor="client-ai-instructions">
                Client AI instructions
              </label>
              <textarea
                id="client-ai-instructions"
                className={ui.textarea}
                rows={3}
                maxLength={4000}
                value={instructionsText}
                onChange={(e) => {
                  setInstructionsText(e.target.value);
                  setInstructionsSaved(false);
                }}
                placeholder="e.g. Keep sessions under 45 minutes; avoid heavy axial loading until knee settles."
              />
            </div>

            {aiInstructionsQuery.data?.updated_at && (
              <p className={ui.muted} style={{ margin: 0, fontSize: "var(--text-sm)" }}>
                Last updated{" "}
                {aiInstructionsQuery.data.updated_by_name
                  ? `by ${aiInstructionsQuery.data.updated_by_name} `
                  : ""}
                on {formatDateTime(aiInstructionsQuery.data.updated_at, timezone)}
              </p>
            )}

            {saveInstructionsMutation.error ? (
              <ErrorView
                error={saveInstructionsMutation.error}
                title="Could not save client AI instructions"
              />
            ) : null}
            {instructionsSaved && (
              <p className={ui.bannerSuccess} role="status">
                Client AI instructions saved.
              </p>
            )}

            <div>
              <button
                type="submit"
                className={ui.secondaryButton}
                disabled={saveInstructionsMutation.isPending}
              >
                {saveInstructionsMutation.isPending ? "Saving…" : "Save instructions"}
              </button>
            </div>
          </form>
        )}
      </section>

      <section className={ui.stack} aria-labelledby="proposals-heading">
        <div className={ui.rowBetween}>
          <h2 id="proposals-heading" className={ui.sectionTitle}>
            Proposals ({proposals.length})
          </h2>
          <button
            type="button"
            className={ui.primaryButton}
            disabled={!hasConsent || proposeMutation.isPending}
            onClick={() => {
              setActionNotice(null);
              proposeMutation.reset();
              setShowProposeForm((v) => !v);
            }}
          >
            {showProposeForm ? "Cancel proposal" : "Propose a session"}
          </button>
        </div>

        {!hasConsent && (
          <p className={ui.muted} role="status" style={{ margin: 0 }}>
            This client hasn&apos;t allowed AI-assisted planning.
          </p>
        )}

        {actionNotice && (
          <p className={ui.bannerSuccess} role="status">
            {actionNotice}
          </p>
        )}

        {showProposeForm && hasConsent && (
          <form className={ui.card} onSubmit={(e) => void handlePropose(e)}>
            <div className={ui.field}>
              <label className={ui.label} htmlFor="proposal-note">
                Optional note for this proposal
              </label>
              <input
                id="proposal-note"
                type="text"
                className={ui.input}
                maxLength={1000}
                value={proposeNote}
                onChange={(e) => setProposeNote(e.target.value)}
                placeholder="e.g. Upper body today, 45 minutes"
                disabled={proposeMutation.isPending}
              />
            </div>

            {proposeMutation.isPending && (
              <p className={ui.muted} role="status" aria-busy="true" style={{ margin: 0 }}>
                Generating session proposal… this can take up to 40 seconds.
              </p>
            )}

            {proposeMutation.error ? (
              <ErrorView error={proposeMutation.error} title="Could not generate proposal" />
            ) : null}

            <div className={ui.row}>
              <button
                type="submit"
                className={ui.primaryButton}
                disabled={proposeMutation.isPending}
              >
                {proposeMutation.isPending ? "Generating…" : "Generate proposal"}
              </button>
              <button
                type="button"
                className={ui.secondaryButton}
                disabled={proposeMutation.isPending}
                onClick={() => {
                  setShowProposeForm(false);
                  setProposeNote("");
                }}
              >
                Cancel
              </button>
            </div>
          </form>
        )}

        {acceptMutation.error ? (
          <ErrorView error={acceptMutation.error} title="Could not add proposal to queue" />
        ) : null}
        {discardMutation.error ? (
          <ErrorView error={discardMutation.error} title="Could not discard proposal" />
        ) : null}
        {regenerateMutation.error ? (
          <ErrorView error={regenerateMutation.error} title="Could not regenerate proposal" />
        ) : null}

        {proposalsQuery.isLoading ? (
          <p className={ui.muted} aria-busy="true">
            Loading proposals…
          </p>
        ) : proposalsQuery.error ? (
          <ErrorView
            error={proposalsQuery.error}
            title="Could not load proposals"
            onRetry={() => void proposalsQuery.refetch()}
          />
        ) : proposals.length === 0 ? (
          <p className={ui.muted} style={{ margin: 0 }}>
            No open proposals.
          </p>
        ) : (
          <div className={ui.stack}>
            {proposals.map((p) => {
              const isRegeneratingThis =
                regenerateMutation.isPending && regenerateMutation.variables?.sessionId === p.id;
              return (
                <article key={p.id} className={ui.card} data-testid={`proposal-card-${p.id}`}>
                  <div className={ui.rowBetween}>
                    <div className={ui.row}>
                      <strong>{p.title}</strong>
                      <span className={`${ui.badge} ${ui.badgeAi}`}>AI</span>
                      {p.provenance.edited_before_approval && (
                        <span className={ui.badge}>Edited</span>
                      )}
                    </div>
                    <div className={ui.row}>
                      <button
                        type="button"
                        className={ui.secondaryButton}
                        aria-label={`Edit proposal ${p.title}`}
                        onClick={() => onEditProposal(p)}
                      >
                        Edit
                      </button>
                      <button
                        type="button"
                        className={ui.secondaryButton}
                        aria-label={`Regenerate ${p.title}`}
                        disabled={regenerateMutation.isPending}
                        onClick={() => {
                          setRegeneratingId(regeneratingId === p.id ? null : p.id);
                          setRegenerateNote("");
                        }}
                      >
                        Regenerate
                      </button>
                      <button
                        type="button"
                        className={ui.primaryButton}
                        aria-label={`Add to queue: ${p.title}`}
                        disabled={acceptMutation.isPending || isRegeneratingThis}
                        onClick={() => void handleAccept(p)}
                      >
                        Add to queue
                      </button>
                      <button
                        type="button"
                        className={ui.dangerButton}
                        aria-label={`Discard ${p.title}`}
                        disabled={discardMutation.isPending || isRegeneratingThis}
                        onClick={() => void handleDiscard(p)}
                      >
                        Discard
                      </button>
                    </div>
                  </div>

                  <p className={ui.muted} style={{ margin: 0, fontSize: "var(--text-sm)" }}>
                    Add to queue moves this session into the client&apos;s queue; queue rules decide
                    when they see it.
                  </p>

                  {p.ai_rationale && (
                    <div className={ui.stackSm}>
                      <strong style={{ fontSize: "var(--text-sm)" }}>Rationale (coach only)</strong>
                      <p style={{ margin: 0, fontSize: "var(--text-sm)" }}>{p.ai_rationale}</p>
                    </div>
                  )}

                  {p.notes && (
                    <p style={{ margin: 0, fontSize: "var(--text-sm)" }}>
                      <strong>Client notes:</strong> {p.notes}
                    </p>
                  )}

                  {p.exercises.length > 0 && (
                    <ul
                      style={{
                        margin: 0,
                        paddingLeft: 0,
                        listStyle: "none",
                        display: "grid",
                        gap: "var(--space-2)",
                      }}
                    >
                      {p.exercises.map((ex) => (
                        <li key={ex.id} className={ui.row}>
                          <ExerciseImage
                            name={ex.exercise.name}
                            muscleGroup={ex.exercise.muscle_group}
                            imageUrl={ex.exercise.image_url}
                            imageAuthor={ex.exercise.image_author}
                            imageLicense={ex.exercise.image_license}
                            imageLicenseUrl={ex.exercise.image_license_url}
                            imageSourceUrl={ex.exercise.image_source_url}
                            size="sm"
                          />
                          <div style={{ fontSize: "var(--text-sm)" }}>
                            <strong>{ex.exercise.name}</strong>: {ex.target_sets} × {ex.target_reps}
                            {ex.target_weight_kg !== null
                              ? ` @ ${formatWeight(ex.target_weight_kg, unit)}`
                              : ""}
                            {ex.rest_seconds !== null ? ` · ${ex.rest_seconds}s rest` : ""}
                            {ex.notes ? ` — ${ex.notes}` : ""}
                          </div>
                        </li>
                      ))}
                    </ul>
                  )}

                  {regeneratingId === p.id && (
                    <form
                      className={ui.stackSm}
                      onSubmit={(e) => void handleRegenerate(e, p.id)}
                      style={{
                        paddingTop: "var(--space-2)",
                        borderTop: "1px solid var(--border)",
                      }}
                    >
                      <div className={ui.field}>
                        <label className={ui.label} htmlFor={`regen-note-${p.id}`}>
                          Note for regenerated proposal (optional)
                        </label>
                        <input
                          id={`regen-note-${p.id}`}
                          type="text"
                          className={ui.input}
                          maxLength={1000}
                          value={regenerateNote}
                          onChange={(e) => setRegenerateNote(e.target.value)}
                          placeholder="e.g. Swap squats for split squats"
                          disabled={isRegeneratingThis}
                        />
                      </div>
                      {isRegeneratingThis && (
                        <p
                          className={ui.muted}
                          role="status"
                          aria-busy="true"
                          style={{ margin: 0 }}
                        >
                          Regenerating proposal… this can take up to 40 seconds.
                        </p>
                      )}
                      <div className={ui.row}>
                        <button
                          type="submit"
                          className={ui.primaryButton}
                          disabled={isRegeneratingThis}
                        >
                          {isRegeneratingThis ? "Regenerating…" : "Confirm regenerate"}
                        </button>
                        <button
                          type="button"
                          className={ui.secondaryButton}
                          disabled={isRegeneratingThis}
                          onClick={() => {
                            setRegeneratingId(null);
                            setRegenerateNote("");
                          }}
                        >
                          Cancel
                        </button>
                      </div>
                    </form>
                  )}

                  {p.status === "proposed" && p.ai_context && (
                    <details>
                      <summary style={{ cursor: "pointer", fontSize: "var(--text-sm)" }}>
                        View what was sent
                      </summary>
                      <FormattedAIContext context={p.ai_context as AIContextShape} />
                    </details>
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

function FormattedAIContext({ context }: { context: AIContextShape }) {
  const prof = context.profile;
  const history = context.recent_history ?? [];
  const queued = context.queued_sessions ?? [];
  const libCount = context.exercise_library?.length ?? 0;

  return (
    <div
      className={ui.stackSm}
      style={{
        marginTop: "var(--space-2)",
        padding: "var(--space-3)",
        background: "var(--surface-muted)",
        borderRadius: "var(--radius-sm)",
        fontSize: "var(--text-sm)",
      }}
    >
      {prof && (
        <div>
          <strong>Client profile (no name or email sent):</strong>
          <ul style={{ margin: "var(--space-1) 0 0", paddingLeft: "1.25rem" }}>
            {prof.about && <li>About: {prof.about}</li>}
            {prof.experience_level && <li>Experience: {prof.experience_level}</li>}
            {prof.training_focus && prof.training_focus.length > 0 && (
              <li>Focus: {prof.training_focus.join(", ")}</li>
            )}
            {prof.goals && <li>Goals: {prof.goals}</li>}
            {prof.injury_areas && prof.injury_areas.length > 0 && (
              <li>Injury areas: {prof.injury_areas.join(", ")}</li>
            )}
            {prof.injuries && <li>Injury details: {prof.injuries}</li>}
            {prof.days_per_week != null && <li>Days/week: {prof.days_per_week}</li>}
            {prof.session_minutes != null && <li>Session minutes: {prof.session_minutes}</li>}
            {prof.current_routine && <li>Current routine: {prof.current_routine}</li>}
            {prof.equipment && <li>Equipment: {prof.equipment}</li>}
            {prof.schedule && <li>Schedule: {prof.schedule}</li>}
            {prof.preferences && <li>Preferences: {prof.preferences}</li>}
            {prof.summary && <li>Coach summary: {prof.summary}</li>}
          </ul>
        </div>
      )}

      {context.coach_instructions && (
        <div>
          <strong>Coach standing instructions:</strong>
          <p style={{ margin: "var(--space-1) 0 0", whiteSpace: "pre-wrap" }}>
            {context.coach_instructions}
          </p>
        </div>
      )}

      {context.client_instructions && (
        <div>
          <strong>Client-specific instructions:</strong>
          <p style={{ margin: "var(--space-1) 0 0", whiteSpace: "pre-wrap" }}>
            {context.client_instructions}
          </p>
        </div>
      )}

      {context.note && (
        <div>
          <strong>One-off coach note:</strong> {context.note}
        </div>
      )}

      <div>
        <strong>Recent history:</strong>{" "}
        {history.length === 0
          ? "None in the past 90 days"
          : history.map((h) => `${h.title ?? "Session"} (${h.status ?? "done"})`).join(", ")}
      </div>

      <div>
        <strong>Already queued:</strong>{" "}
        {queued.length === 0 ? "None" : queued.map((q) => q.title ?? "Session").join(", ")}
      </div>

      <div>
        <strong>Exercise library sent:</strong> {libCount} exercises
      </div>
    </div>
  );
}
