import { useState } from "react";
import { useClientsQuery } from "../api/queries/clients";
import {
  useCopySessionMutation,
  useCreateSessionMutation,
  useDeleteSessionMutation,
  useLinkSessionsQuery,
  useReorderSessionsMutation,
  useUpdateSessionMutation,
  type CreateSessionRequest,
  type Session,
} from "../api/queries/sessions";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { ProvenanceBadge } from "../components/ProvenanceBadge";
import { SessionEditor } from "../components/SessionEditor";
import { CoachProposalsSection } from "./CoachProposalsSection";
import { formatDateTime } from "../lib/format";
import { formatWeight, type WeightUnit } from "../lib/units";
import ui from "../styles/ui.module.css";

interface CoachQueueTabProps {
  linkId: string;
  unit: WeightUnit;
  timezone: string;
  canManageProposals?: boolean;
  clientConsent?: boolean | null;
}

export function CoachQueueTab({
  linkId,
  unit,
  timezone,
  canManageProposals = false,
  clientConsent,
}: CoachQueueTabProps) {
  const sessionsQuery = useLinkSessionsQuery(linkId, "queued");
  const clientsQuery = useClientsQuery();
  const createMutation = useCreateSessionMutation(linkId);
  const updateMutation = useUpdateSessionMutation(linkId);
  const deleteMutation = useDeleteSessionMutation(linkId);
  const reorderMutation = useReorderSessionsMutation(linkId);
  const copyMutation = useCopySessionMutation();

  const [showCreate, setShowCreate] = useState(false);
  const [editing, setEditing] = useState<Session | null>(null);
  const [copyingSessionId, setCopyingSessionId] = useState<string | null>(null);
  const [copyTargetLinkId, setCopyTargetLinkId] = useState("");
  const [draggedId, setDraggedId] = useState<string | null>(null);
  const [copiedNotice, setCopiedNotice] = useState<string | null>(null);

  const sessions = sessionsQuery.data?.items ?? [];
  const clientLinks = clientsQuery.data?.items ?? [];

  const handleCreate = async (payload: CreateSessionRequest) => {
    await createMutation.mutateAsync(payload);
    setShowCreate(false);
  };

  const handleUpdate = async (payload: CreateSessionRequest) => {
    if (!editing) {
      return;
    }
    await updateMutation.mutateAsync({ sessionId: editing.id, body: payload });
    setEditing(null);
  };

  const handleMove = async (index: number, delta: -1 | 1) => {
    const target = index + delta;
    if (target < 0 || target >= sessions.length) {
      return;
    }
    const ids = sessions.map((s) => s.id);
    const cur = ids[index];
    const swap = ids[target];
    if (!cur || !swap) {
      return;
    }
    ids[index] = swap;
    ids[target] = cur;
    await reorderMutation.mutateAsync(ids);
  };

  const handleDropOn = async (targetId: string) => {
    if (!draggedId || draggedId === targetId) {
      setDraggedId(null);
      return;
    }
    const ids = sessions.map((s) => s.id);
    const fromIdx = ids.indexOf(draggedId);
    const toIdx = ids.indexOf(targetId);
    if (fromIdx < 0 || toIdx < 0) {
      setDraggedId(null);
      return;
    }
    ids.splice(fromIdx, 1);
    ids.splice(toIdx, 0, draggedId);
    setDraggedId(null);
    await reorderMutation.mutateAsync(ids);
  };

  const handleCopy = async (sessionId: string) => {
    const target = copyTargetLinkId || clientLinks[0]?.link_id || linkId;
    await copyMutation.mutateAsync({ sessionId, targetLinkId: target });
    setCopyingSessionId(null);
    setCopiedNotice("Session copied.");
  };

  return (
    <div className={ui.stack}>
      {canManageProposals && (
        <CoachProposalsSection
          linkId={linkId}
          unit={unit}
          timezone={timezone}
          clientConsent={clientConsent}
          onEditProposal={(proposal) => {
            setShowCreate(false);
            setEditing(proposal);
          }}
        />
      )}

      {editing && editing.status === "proposed" && (
        <SessionEditor
          key={editing.id}
          linkId={linkId}
          unit={unit}
          initialSession={editing}
          isVisibleWarning={false}
          submitLabel="Save proposal"
          submitting={updateMutation.isPending}
          error={updateMutation.error}
          onSubmit={handleUpdate}
          onCancel={() => setEditing(null)}
        />
      )}

      <div className={ui.rowBetween}>
        <h2 className={ui.sectionTitle}>Session queue ({sessions.length})</h2>
        <button
          type="button"
          className={ui.primaryButton}
          onClick={() => {
            setEditing(null);
            setShowCreate((v) => !v);
          }}
        >
          {showCreate ? "Close editor" : "New session"}
        </button>
      </div>

      {copiedNotice && (
        <p className={ui.bannerSuccess} role="status">
          {copiedNotice}
        </p>
      )}

      {showCreate && (
        <SessionEditor
          linkId={linkId}
          unit={unit}
          submitLabel="Create session"
          submitting={createMutation.isPending}
          error={createMutation.error}
          onSubmit={handleCreate}
          onCancel={() => setShowCreate(false)}
        />
      )}

      {editing && editing.status !== "proposed" && (
        <SessionEditor
          key={editing.id}
          linkId={linkId}
          unit={unit}
          initialSession={editing}
          isVisibleWarning={editing.visibility === "visible"}
          submitLabel="Save changes"
          submitting={updateMutation.isPending}
          error={updateMutation.error}
          onSubmit={handleUpdate}
          onCancel={() => setEditing(null)}
        />
      )}

      {sessionsQuery.isLoading ? (
        <p className={ui.muted} aria-busy="true">
          Loading queue…
        </p>
      ) : sessionsQuery.error ? (
        <ErrorView
          error={sessionsQuery.error}
          title="Could not load session queue"
          onRetry={() => void sessionsQuery.refetch()}
        />
      ) : sessions.length === 0 ? (
        <Empty
          title="Queue is empty"
          description="Create sessions above so your client can start training."
        />
      ) : (
        <div className={ui.stack}>
          {sessions.map((s, idx) => {
            const vis = s.visibility ?? "hidden";
            const visBadgeClass =
              vis === "visible"
                ? ui.badgeSuccess
                : vis === "scheduled"
                  ? ui.badgeWarning
                  : ui.badge;
            return (
              <article
                key={s.id}
                className={ui.card}
                draggable
                onDragStart={() => setDraggedId(s.id)}
                onDragOver={(e) => e.preventDefault()}
                onDrop={() => void handleDropOn(s.id)}
              >
                <div className={ui.rowBetween}>
                  <div className={ui.row}>
                    <strong>
                      #{s.position} {s.title}
                    </strong>
                    <span className={`${ui.badge} ${visBadgeClass}`}>
                      {vis === "scheduled" && s.visible_from
                        ? `scheduled (${formatDateTime(s.visible_from, timezone)})`
                        : vis}
                    </span>
                  </div>

                  <div className={ui.row}>
                    <button
                      type="button"
                      className={ui.secondaryButton}
                      disabled={idx === 0 || reorderMutation.isPending}
                      aria-label={`Move ${s.title} up`}
                      onClick={() => void handleMove(idx, -1)}
                    >
                      Up
                    </button>
                    <button
                      type="button"
                      className={ui.secondaryButton}
                      disabled={idx === sessions.length - 1 || reorderMutation.isPending}
                      aria-label={`Move ${s.title} down`}
                      onClick={() => void handleMove(idx, 1)}
                    >
                      Down
                    </button>
                    <button
                      type="button"
                      className={ui.secondaryButton}
                      aria-label={`Edit ${s.title}`}
                      onClick={() => {
                        setShowCreate(false);
                        setEditing(s);
                      }}
                    >
                      Edit
                    </button>
                    <button
                      type="button"
                      className={ui.secondaryButton}
                      aria-label={`Copy ${s.title}`}
                      onClick={() => {
                        setCopiedNotice(null);
                        setCopyingSessionId(copyingSessionId === s.id ? null : s.id);
                      }}
                    >
                      Copy
                    </button>
                    <button
                      type="button"
                      className={ui.dangerButton}
                      disabled={deleteMutation.isPending}
                      aria-label={`Delete ${s.title}`}
                      onClick={() => void deleteMutation.mutateAsync(s.id)}
                    >
                      Delete
                    </button>
                  </div>
                </div>

                <ProvenanceBadge provenance={s.provenance} />
                {s.notes && <p style={{ margin: 0 }}>{s.notes}</p>}

                {s.exercises.length > 0 && (
                  <ul style={{ margin: 0, paddingLeft: "1.25rem", fontSize: "var(--text-sm)" }}>
                    {s.exercises.map((ex) => (
                      <li key={ex.id}>
                        {ex.exercise.name}: {ex.target_sets} × {ex.target_reps}
                        {ex.target_weight_kg !== null
                          ? ` @ ${formatWeight(ex.target_weight_kg, unit)}`
                          : ""}
                      </li>
                    ))}
                  </ul>
                )}

                {copyingSessionId === s.id && (
                  <div className={ui.row}>
                    <label className="sr-only" htmlFor={`copy-target-${s.id}`}>
                      Target client
                    </label>
                    <select
                      id={`copy-target-${s.id}`}
                      className={ui.select}
                      style={{ maxWidth: "260px" }}
                      value={copyTargetLinkId || clientLinks[0]?.link_id || linkId}
                      onChange={(e) => setCopyTargetLinkId(e.target.value)}
                    >
                      {clientLinks.map((cl) => (
                        <option key={cl.link_id} value={cl.link_id}>
                          {cl.client.display_name}
                        </option>
                      ))}
                    </select>
                    <button
                      type="button"
                      className={ui.primaryButton}
                      disabled={copyMutation.isPending}
                      onClick={() => void handleCopy(s.id)}
                    >
                      Confirm copy
                    </button>
                  </div>
                )}
              </article>
            );
          })}
        </div>
      )}
    </div>
  );
}
