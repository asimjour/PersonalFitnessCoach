import { useState } from "react";
import { Link } from "react-router-dom";
import { useClientsQuery } from "../api/queries/clients";
import {
  useEscalationsQuery,
  useUpdateEscalationMutation,
  type Escalation,
  type EscalationStatus,
} from "../api/queries/escalations";
import { useAuth } from "../auth/AuthProvider";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { formatDateTime } from "../lib/format";
import ui from "../styles/ui.module.css";

const FILTERS: Array<{ label: string; value: "active" | EscalationStatus }> = [
  { label: "Active (open & acknowledged)", value: "active" },
  { label: "Open", value: "open" },
  { label: "Acknowledged", value: "acknowledged" },
  { label: "Resolved", value: "resolved" },
];

export function CoachEscalationsPage() {
  const { me } = useAuth();
  const timezone = me?.actor.timezone ?? "UTC";
  const [filter, setFilter] = useState<"active" | EscalationStatus>("active");
  const [resolutionNotes, setResolutionNotes] = useState<Record<string, string>>({});
  const [actionError, setActionError] = useState<unknown>(null);

  const queryStatus: EscalationStatus | undefined = filter === "active" ? undefined : filter;
  const escalationsQuery = useEscalationsQuery(queryStatus);
  const clientsQuery = useClientsQuery();
  const updateEscalation = useUpdateEscalationMutation();

  const clientByLink = new Map((clientsQuery.data?.items ?? []).map((c) => [c.link_id, c]));

  const visibleItems = (escalationsQuery.data?.items ?? []).filter((e) =>
    filter === "active" ? e.status === "open" || e.status === "acknowledged" : true,
  );

  const handleAcknowledge = async (esc: Escalation) => {
    setActionError(null);
    try {
      await updateEscalation.mutateAsync({
        escalationId: esc.id,
        body: { status: "acknowledged" },
      });
    } catch (err) {
      setActionError(err);
    }
  };

  const handleResolve = async (esc: Escalation, event: React.FormEvent) => {
    event.preventDefault();
    const note = (resolutionNotes[esc.id] ?? "").trim();
    if (!note) {
      return;
    }
    setActionError(null);
    try {
      await updateEscalation.mutateAsync({
        escalationId: esc.id,
        body: { status: "resolved", resolution_note: note },
      });
    } catch (err) {
      setActionError(err);
    }
  };

  return (
    <div className={ui.stack}>
      <div>
        <h1 className={ui.pageTitle}>Escalations</h1>
        <p className={ui.muted}>
          Pain alerts, meeting requests for supervised AI coaches, and explicit coach escalations.
        </p>
      </div>

      <div className={ui.row} role="group" aria-label="Filter escalations by status">
        {FILTERS.map((f) => {
          const active = filter === f.value;
          return (
            <button
              key={f.value}
              type="button"
              className={active ? ui.primaryButton : ui.secondaryButton}
              aria-pressed={active}
              onClick={() => setFilter(f.value)}
            >
              {f.label}
            </button>
          );
        })}
      </div>

      {actionError ? <ErrorView error={actionError} title="Could not update escalation" /> : null}

      {escalationsQuery.isLoading && (
        <p className={ui.muted} aria-busy="true">
          Loading escalations…
        </p>
      )}
      {escalationsQuery.error && (
        <ErrorView
          error={escalationsQuery.error}
          title="Could not load escalations"
          onRetry={() => void escalationsQuery.refetch()}
        />
      )}

      {escalationsQuery.data && visibleItems.length === 0 && (
        <Empty
          title="No escalations"
          description={
            filter === "active"
              ? "No open or acknowledged escalations need attention right now."
              : `No ${filter} escalations.`
          }
        />
      )}

      {visibleItems.length > 0 && (
        <div className={ui.stack}>
          {visibleItems.map((esc) => {
            const clientSummary = clientByLink.get(esc.link_id);
            const clientName = clientSummary?.client.display_name ?? "Client";
            const isAssignee =
              Boolean(me?.actor.id && esc.assignee_id === me.actor.id) ||
              me?.actor.role === "admin";
            const targetTab =
              esc.reason === "meeting" ? "meetings" : esc.reason === "pain" ? "history" : "chat";
            const noteVal = resolutionNotes[esc.id] ?? "";

            return (
              <article key={esc.id} className={ui.card}>
                <div className={ui.rowBetween}>
                  <div className={ui.row}>
                    <span className={`${ui.badge} ${ui.badgeDanger}`}>{esc.reason}</span>
                    <span
                      className={`${ui.badge} ${
                        esc.status === "open"
                          ? ui.badgeWarning
                          : esc.status === "resolved"
                            ? ui.badgeSuccess
                            : ui.badgeAi
                      }`}
                    >
                      {esc.status}
                    </span>
                    <strong>{clientName}</strong>
                    {clientSummary && clientSummary.coach.kind === "agent" && (
                      <span className={`${ui.badge} ${ui.badgeAi}`}>
                        {clientSummary.coach.display_name} (AI coach)
                      </span>
                    )}
                  </div>
                  <span className={ui.muted}>{formatDateTime(esc.created_at, timezone)}</span>
                </div>

                <p style={{ margin: 0 }}>{esc.note}</p>

                {esc.status === "resolved" && esc.resolution_note && (
                  <p className={ui.bannerSuccess} style={{ margin: 0 }}>
                    Resolution: {esc.resolution_note}
                  </p>
                )}

                <div className={ui.row}>
                  <Link
                    to={`/coach/clients/${esc.link_id}?tab=${targetTab}`}
                    className={ui.secondaryButton}
                  >
                    {esc.reason === "meeting"
                      ? "Open meetings"
                      : esc.reason === "pain"
                        ? "View check-in history"
                        : "Open client"}
                  </Link>
                  {isAssignee && esc.status === "open" && (
                    <button
                      type="button"
                      className={ui.secondaryButton}
                      disabled={updateEscalation.isPending}
                      onClick={() => void handleAcknowledge(esc)}
                    >
                      Acknowledge
                    </button>
                  )}
                </div>

                {isAssignee && esc.status !== "resolved" && (
                  <form
                    className={ui.stackSm}
                    aria-label="Resolve escalation"
                    onSubmit={(e) => void handleResolve(esc, e)}
                  >
                    <div className={ui.field}>
                      <label className={ui.label} htmlFor={`esc-resolve-${esc.id}`}>
                        Resolution note (required)
                      </label>
                      <input
                        id={`esc-resolve-${esc.id}`}
                        type="text"
                        className={ui.input}
                        value={noteVal}
                        onChange={(e) =>
                          setResolutionNotes((prev) => ({
                            ...prev,
                            [esc.id]: e.target.value,
                          }))
                        }
                        placeholder="Describe how this was handled…"
                        required
                      />
                    </div>
                    <div className={ui.row}>
                      <button
                        type="submit"
                        className={ui.primaryButton}
                        disabled={updateEscalation.isPending || noteVal.trim().length === 0}
                      >
                        Resolve
                      </button>
                    </div>
                  </form>
                )}
              </article>
            );
          })}
        </div>
      )}
    </div>
  );
}
