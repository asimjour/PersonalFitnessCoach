import { useState } from "react";
import { useAuth } from "../auth/AuthProvider";
import {
  useCreateInvitationMutation,
  useInvitationsQuery,
  type Invitation,
} from "../api/queries/invitations";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { formatDate } from "../lib/format";
import ui from "../styles/ui.module.css";

function invitationStatus(inv: Invitation): "Used" | "Expired" | "Active" {
  if (inv.used_at) {
    return "Used";
  }
  if (new Date(inv.expires_at).getTime() <= Date.now()) {
    return "Expired";
  }
  return "Active";
}

export function CoachInvitationsPage() {
  const { me } = useAuth();
  const invitationsQuery = useInvitationsQuery();
  const createInvitation = useCreateInvitationMutation();
  const [latest, setLatest] = useState<Invitation | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const handleCreate = async () => {
    const created = await createInvitation.mutateAsync();
    setLatest(created);
  };

  const handleCopy = async (inv: Invitation) => {
    try {
      await navigator.clipboard.writeText(inv.url);
    } catch {
      // Clipboard API may be unavailable in insecure contexts; still show selected link
    }
    setCopiedId(inv.id);
  };

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <h1 className={ui.pageTitle}>Invitations</h1>
        <button
          type="button"
          className={ui.primaryButton}
          disabled={createInvitation.isPending}
          onClick={() => void handleCreate()}
        >
          {createInvitation.isPending ? "Creating…" : "Create invitation"}
        </button>
      </div>

      {createInvitation.error ? (
        <ErrorView error={createInvitation.error} title="Could not create invitation" />
      ) : null}

      {latest && (
        <section className={ui.card} aria-label="New invitation link">
          <p style={{ margin: 0, fontWeight: 700 }}>Share this single-use invitation link:</p>
          <div className={ui.row}>
            <input
              type="text"
              readOnly
              aria-label="Invitation URL"
              className={`${ui.input} ${ui.mono}`}
              value={latest.url}
              style={{ flex: 1 }}
            />
            <button
              type="button"
              className={ui.secondaryButton}
              onClick={() => void handleCopy(latest)}
            >
              {copiedId === latest.id ? "Copied" : "Copy link"}
            </button>
          </div>
        </section>
      )}

      {invitationsQuery.isLoading ? (
        <p className={ui.muted} aria-busy="true">
          Loading invitations…
        </p>
      ) : invitationsQuery.error ? (
        <ErrorView
          error={invitationsQuery.error}
          title="Could not load invitations"
          onRetry={() => void invitationsQuery.refetch()}
        />
      ) : !invitationsQuery.data || invitationsQuery.data.items.length === 0 ? (
        <Empty
          title="No invitations yet"
          description="Create an invitation link to onboard a client even if your directory listing is full."
        />
      ) : (
        <div className={ui.tableWrap}>
          <table className={ui.table}>
            <thead>
              <tr>
                <th>Link</th>
                <th>Status</th>
                <th>Expires</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {invitationsQuery.data.items.map((inv) => {
                const status = invitationStatus(inv);
                const badgeClass =
                  status === "Active"
                    ? ui.badgeSuccess
                    : status === "Used"
                      ? ui.badge
                      : ui.badgeWarning;
                return (
                  <tr key={inv.id}>
                    <td className={ui.mono}>{inv.url}</td>
                    <td>
                      <span className={`${ui.badge} ${badgeClass}`}>{status}</span>
                    </td>
                    <td>{formatDate(inv.expires_at, me?.actor.timezone)}</td>
                    <td>
                      <button
                        type="button"
                        className={ui.secondaryButton}
                        onClick={() => void handleCopy(inv)}
                      >
                        {copiedId === inv.id ? "Copied" : "Copy"}
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
