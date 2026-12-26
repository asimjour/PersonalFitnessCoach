import { useState } from "react";
import { Link } from "react-router-dom";
import { ApiError } from "../api/client";
import { useClientsQuery } from "../api/queries/clients";
import {
  useApproveDraftMutation,
  useDraftsQuery,
  useRejectDraftMutation,
  type Draft,
} from "../api/queries/drafts";
import type { PlanExerciseInput } from "../api/queries/sessions";
import { useAuth } from "../auth/AuthProvider";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { SessionEditor } from "../components/SessionEditor";
import { formatDateTime, formatVideoTimestamp } from "../lib/format";
import { formatWeight, type WeightUnit } from "../lib/units";
import ui from "../styles/ui.module.css";

const DRAFT_KIND_LABELS: Record<Draft["kind"], string> = {
  session_create: "New session",
  session_update: "Session update",
  profile_update: "Profile update",
  message: "Chat message",
  video_comment: "Video comment",
};

function readString(obj: Record<string, unknown>, key: string): string {
  const val = obj[key];
  return typeof val === "string" ? val : "";
}

function readNumberOrNull(obj: Record<string, unknown>, key: string): number | null {
  const val = obj[key];
  return typeof val === "number" && Number.isFinite(val) ? val : null;
}

function readExercises(obj: Record<string, unknown>): PlanExerciseInput[] {
  const raw = obj.exercises;
  if (!Array.isArray(raw)) {
    return [];
  }
  return raw
    .filter((item): item is Record<string, unknown> => Boolean(item && typeof item === "object"))
    .map((item) => ({
      exercise_id: readString(item, "exercise_id"),
      target_sets: Number(item.target_sets ?? 3),
      target_reps: readString(item, "target_reps") || "8",
      target_weight_kg: readNumberOrNull(item, "target_weight_kg"),
      rest_seconds: readNumberOrNull(item, "rest_seconds"),
      notes: readString(item, "notes") || undefined,
    }));
}

function DraftPreview({ draft, unit }: { draft: Draft; unit: WeightUnit }) {
  const payload = draft.payload ?? {};

  switch (draft.kind) {
    case "message":
      return (
        <div className={ui.stackSm}>
          <p style={{ margin: 0, whiteSpace: "pre-wrap" }}>{readString(payload, "body")}</p>
        </div>
      );
    case "video_comment": {
      const ts = readNumberOrNull(payload, "timestamp_ms");
      return (
        <div className={ui.stackSm}>
          <div className={ui.row}>
            {ts !== null && <span className={ui.badge}>At {formatVideoTimestamp(ts)}</span>}
            {draft.target_id && (
              <Link to={`/coach/videos/${draft.target_id}`} className={ui.muted}>
                View video thread
              </Link>
            )}
          </div>
          <p style={{ margin: 0, whiteSpace: "pre-wrap" }}>{readString(payload, "body")}</p>
        </div>
      );
    }
    case "session_create":
    case "session_update": {
      const title = readString(payload, "title");
      const notes = readString(payload, "notes");
      const exercises = readExercises(payload);
      return (
        <div className={ui.stackSm}>
          {title && <strong>{title}</strong>}
          {notes && <p className={ui.muted}>{notes}</p>}
          {exercises.length > 0 && (
            <ul style={{ margin: 0, paddingLeft: "1.2rem" }}>
              {exercises.map((ex, idx) => (
                <li key={`${ex.exercise_id}-${idx}`}>
                  {ex.target_sets} × {ex.target_reps}
                  {ex.target_weight_kg != null
                    ? ` @ ${formatWeight(ex.target_weight_kg, unit)}`
                    : ""}
                  {ex.notes ? ` — ${ex.notes}` : ""}
                </li>
              ))}
            </ul>
          )}
        </div>
      );
    }
    case "profile_update": {
      const fields = ["goals", "injuries", "equipment", "schedule", "preferences", "summary"]
        .map((key) => ({ key, val: readString(payload, key) }))
        .filter((f) => f.val.length > 0);
      return (
        <div className={ui.stackSm}>
          {fields.length === 0 ? (
            <p className={ui.muted}>Profile update (no fields changed)</p>
          ) : (
            fields.map((f) => (
              <p key={f.key} style={{ margin: 0 }}>
                <strong>{f.key}:</strong> {f.val}
              </p>
            ))
          )}
        </div>
      );
    }
  }
}

interface DraftEditFormProps {
  draft: Draft;
  unit: WeightUnit;
  submitting: boolean;
  error: unknown;
  onSaveAndApprove: (editedPayload: Record<string, unknown>) => Promise<void>;
  onCancel: () => void;
}

function DraftEditForm({
  draft,
  unit,
  submitting,
  error,
  onSaveAndApprove,
  onCancel,
}: DraftEditFormProps) {
  const payload = draft.payload ?? {};
  const [body, setBody] = useState(() => readString(payload, "body"));
  const [profileFields, setProfileFields] = useState(() => ({
    goals: readString(payload, "goals"),
    injuries: readString(payload, "injuries"),
    equipment: readString(payload, "equipment"),
    schedule: readString(payload, "schedule"),
    preferences: readString(payload, "preferences"),
    summary: readString(payload, "summary"),
  }));

  if (draft.kind === "session_create" || draft.kind === "session_update") {
    return (
      <SessionEditor
        unit={unit}
        initialValues={{
          title: readString(payload, "title"),
          notes: readString(payload, "notes"),
          exercises: readExercises(payload),
        }}
        submitLabel="Save and approve"
        submitting={submitting}
        error={error}
        onCancel={onCancel}
        onSubmit={async (sessionPayload) => {
          await onSaveAndApprove(sessionPayload as unknown as Record<string, unknown>);
        }}
      />
    );
  }

  if (draft.kind === "profile_update") {
    return (
      <form
        className={ui.stackSm}
        onSubmit={(e) => {
          e.preventDefault();
          const baseVersion = readNumberOrNull(payload, "base_version");
          const edited: Record<string, unknown> = {
            ...(baseVersion !== null ? { base_version: baseVersion } : {}),
            ...profileFields,
          };
          void onSaveAndApprove(edited);
        }}
      >
        {(["goals", "injuries", "equipment", "schedule", "preferences", "summary"] as const).map(
          (field) => (
            <div key={field} className={ui.field}>
              <label className={ui.label} htmlFor={`draft-${draft.id}-${field}`}>
                {field[0]?.toUpperCase()}
                {field.slice(1)}
              </label>
              <textarea
                id={`draft-${draft.id}-${field}`}
                className={ui.textarea}
                value={profileFields[field]}
                onChange={(e) => setProfileFields((prev) => ({ ...prev, [field]: e.target.value }))}
              />
            </div>
          ),
        )}
        {error ? <ErrorView error={error} title="Could not approve draft" /> : null}
        <div className={ui.row}>
          <button type="submit" className={ui.primaryButton} disabled={submitting}>
            {submitting ? "Approving…" : "Save and approve"}
          </button>
          <button type="button" className={ui.secondaryButton} onClick={onCancel}>
            Cancel
          </button>
        </div>
      </form>
    );
  }

  // message or video_comment
  return (
    <form
      className={ui.stackSm}
      onSubmit={(e) => {
        e.preventDefault();
        const trimmed = body.trim();
        if (!trimmed) {
          return;
        }
        const edited: Record<string, unknown> = { body: trimmed };
        if (draft.kind === "video_comment") {
          const vidId = readString(payload, "video_id");
          const ts = readNumberOrNull(payload, "timestamp_ms");
          if (vidId) {
            edited.video_id = vidId;
          }
          if (ts !== null) {
            edited.timestamp_ms = ts;
          }
        }
        void onSaveAndApprove(edited);
      }}
    >
      <div className={ui.field}>
        <label className={ui.label} htmlFor={`draft-body-${draft.id}`}>
          {draft.kind === "video_comment" ? "Edit comment" : "Edit message"}
        </label>
        <textarea
          id={`draft-body-${draft.id}`}
          className={ui.textarea}
          value={body}
          onChange={(e) => setBody(e.target.value)}
          required
        />
      </div>
      {error ? <ErrorView error={error} title="Could not approve draft" /> : null}
      <div className={ui.row}>
        <button
          type="submit"
          className={ui.primaryButton}
          disabled={submitting || body.trim().length === 0}
        >
          {submitting ? "Approving…" : "Save and approve"}
        </button>
        <button type="button" className={ui.secondaryButton} onClick={onCancel}>
          Cancel
        </button>
      </div>
    </form>
  );
}

export function CoachDraftsPage() {
  const { me } = useAuth();
  const unit = me?.actor.unit_pref ?? "kg";
  const timezone = me?.actor.timezone ?? "UTC";

  const draftsQuery = useDraftsQuery("pending");
  const clientsQuery = useClientsQuery();
  const approveDraft = useApproveDraftMutation();
  const rejectDraft = useRejectDraftMutation();

  const [editingId, setEditingId] = useState<string | null>(null);
  const [rejectReasons, setRejectReasons] = useState<Record<string, string>>({});
  const [conflictIds, setConflictIds] = useState<Record<string, boolean>>({});
  const [draftErrors, setDraftErrors] = useState<Record<string, unknown>>({});

  const clientByLink = new Map((clientsQuery.data?.items ?? []).map((c) => [c.link_id, c]));

  const handleApprove = async (draft: Draft, editedPayload?: Record<string, unknown>) => {
    setDraftErrors((prev) => ({ ...prev, [draft.id]: undefined }));
    try {
      await approveDraft.mutateAsync({
        draftId: draft.id,
        payload: editedPayload,
      });
      if (editingId === draft.id) {
        setEditingId(null);
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        // R-D4: target no longer accepts write; draft remains pending so coach can reject it.
        setConflictIds((prev) => ({ ...prev, [draft.id]: true }));
      } else {
        setDraftErrors((prev) => ({ ...prev, [draft.id]: err }));
      }
    }
  };

  const handleReject = async (draft: Draft) => {
    setDraftErrors((prev) => ({ ...prev, [draft.id]: undefined }));
    try {
      await rejectDraft.mutateAsync({
        draftId: draft.id,
        reason: (rejectReasons[draft.id] ?? "").trim() || undefined,
      });
      if (editingId === draft.id) {
        setEditingId(null);
      }
    } catch (err) {
      setDraftErrors((prev) => ({ ...prev, [draft.id]: err }));
    }
  };

  const items = draftsQuery.data?.items ?? [];

  // Group pending drafts by link_id (client).
  const groups = new Map<string, Draft[]>();
  for (const draft of items) {
    const list = groups.get(draft.link_id) ?? [];
    list.push(draft);
    groups.set(draft.link_id, list);
  }

  return (
    <div className={ui.stack}>
      <div>
        <h1 className={ui.pageTitle}>Drafts</h1>
        <p className={ui.muted}>
          Review pending AI assistant drafts before anything is published to your clients.
        </p>
      </div>

      {draftsQuery.isLoading && (
        <p className={ui.muted} aria-busy="true">
          Loading pending drafts…
        </p>
      )}
      {draftsQuery.error && (
        <ErrorView
          error={draftsQuery.error}
          title="Could not load drafts"
          onRetry={() => void draftsQuery.refetch()}
        />
      )}

      {draftsQuery.data && items.length === 0 && (
        <Empty
          title="No pending drafts"
          description="When an AI assistant drafts a session, profile edit, message, or video comment, it will wait here for your approval."
        />
      )}

      {Array.from(groups.entries()).map(([linkId, groupDrafts]) => {
        const clientSummary = clientByLink.get(linkId);
        const clientName = clientSummary?.client.display_name ?? "Client";
        // W-C1: only the human coach of the link decides drafts (never supervisor of an AI coach).
        const canDecide = !clientSummary || clientSummary.coach.id === me?.actor.id;

        return (
          <section key={linkId} className={ui.stack}>
            <div className={ui.rowBetween}>
              <h2 className={ui.sectionTitle}>{clientName}</h2>
              <Link to={`/coach/clients/${linkId}`} className={ui.muted}>
                Open client
              </Link>
            </div>

            {groupDrafts.map((draft) => {
              const isEditing = editingId === draft.id;
              const isConflict = Boolean(conflictIds[draft.id]);
              const err = draftErrors[draft.id];
              const reason = rejectReasons[draft.id] ?? "";

              return (
                <article key={draft.id} className={ui.card}>
                  <div className={ui.rowBetween}>
                    <div className={ui.row}>
                      <span className={`${ui.badge} ${ui.badgeAi}`}>
                        {DRAFT_KIND_LABELS[draft.kind]}
                      </span>
                      <span className={ui.muted}>
                        Drafted {formatDateTime(draft.created_at, timezone)}
                      </span>
                    </div>
                  </div>

                  {draft.rationale && (
                    <p className={ui.muted}>
                      <strong>Rationale:</strong> {draft.rationale}
                    </p>
                  )}

                  {isConflict && (
                    <div className={ui.bannerWarning} role="alert">
                      This can no longer be applied; reject it.
                    </div>
                  )}

                  {isEditing ? (
                    <DraftEditForm
                      draft={draft}
                      unit={unit}
                      submitting={approveDraft.isPending}
                      error={err}
                      onSaveAndApprove={(edited) => handleApprove(draft, edited)}
                      onCancel={() => setEditingId(null)}
                    />
                  ) : (
                    <>
                      <DraftPreview draft={draft} unit={unit} />
                      {err ? <ErrorView error={err} title="Draft action failed" /> : null}
                      {canDecide && (
                        <div className={ui.stackSm}>
                          <div className={ui.row}>
                            <button
                              type="button"
                              className={ui.primaryButton}
                              disabled={approveDraft.isPending || rejectDraft.isPending}
                              onClick={() => void handleApprove(draft)}
                            >
                              Approve
                            </button>
                            <button
                              type="button"
                              className={ui.secondaryButton}
                              disabled={approveDraft.isPending || rejectDraft.isPending}
                              onClick={() => setEditingId(draft.id)}
                            >
                              Edit and approve
                            </button>
                          </div>
                          <div className={ui.row}>
                            <label className={ui.label} htmlFor={`reject-reason-${draft.id}`}>
                              Reject reason (optional)
                            </label>
                            <input
                              id={`reject-reason-${draft.id}`}
                              type="text"
                              className={ui.input}
                              style={{ maxWidth: 320 }}
                              value={reason}
                              onChange={(e) =>
                                setRejectReasons((prev) => ({
                                  ...prev,
                                  [draft.id]: e.target.value,
                                }))
                              }
                              placeholder="Optional reason…"
                            />
                            <button
                              type="button"
                              className={ui.dangerButton}
                              disabled={approveDraft.isPending || rejectDraft.isPending}
                              onClick={() => void handleReject(draft)}
                            >
                              Reject
                            </button>
                          </div>
                        </div>
                      )}
                    </>
                  )}
                </article>
              );
            })}
          </section>
        );
      })}
    </div>
  );
}
