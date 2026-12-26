import { useState } from "react";
import { Link } from "react-router-dom";
import { useClientsQuery } from "../api/queries/clients";
import { useAllVideoThreadsQuery, type ThreadStatus } from "../api/queries/videos";
import { useAuth } from "../auth/AuthProvider";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { formatDateTime } from "../lib/format";
import ui from "../styles/ui.module.css";

const FILTERS: Array<{ label: string; value: ThreadStatus | undefined }> = [
  { label: "All", value: undefined },
  { label: "Waiting (open)", value: "open" },
  { label: "Answered", value: "answered" },
  { label: "Closed", value: "closed" },
];

export function CoachVideosPage() {
  const { me } = useAuth();
  const timezone = me?.actor.timezone ?? "UTC";
  const [statusFilter, setStatusFilter] = useState<ThreadStatus | undefined>(undefined);

  const threadsQuery = useAllVideoThreadsQuery(statusFilter);
  const clientsQuery = useClientsQuery();

  const clientNameByLink = new Map(
    (clientsQuery.data?.items ?? []).map((c) => [c.link_id, c.client.display_name]),
  );

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <div>
          <h1 className={ui.pageTitle}>Videos</h1>
          <p className={ui.muted}>Form-check threads across all clients, waiting first.</p>
        </div>
      </div>

      <div className={ui.row} role="group" aria-label="Filter video threads by status">
        {FILTERS.map((f) => {
          const active = statusFilter === f.value;
          return (
            <button
              key={f.label}
              type="button"
              className={active ? ui.primaryButton : ui.secondaryButton}
              aria-pressed={active}
              onClick={() => setStatusFilter(f.value)}
            >
              {f.label}
            </button>
          );
        })}
      </div>

      {threadsQuery.isLoading && (
        <p className={ui.muted} aria-busy="true">
          Loading video threads…
        </p>
      )}
      {threadsQuery.error && (
        <ErrorView
          error={threadsQuery.error}
          title="Could not load video threads"
          onRetry={() => void threadsQuery.refetch()}
        />
      )}

      {threadsQuery.data && threadsQuery.data.items.length === 0 && (
        <Empty
          title="No video threads"
          description={
            statusFilter
              ? `No ${statusFilter} video threads right now.`
              : "When clients upload form-check videos, their threads will appear here."
          }
        />
      )}

      {threadsQuery.data && threadsQuery.data.items.length > 0 && (
        <div className={ui.tableWrap}>
          <table className={ui.table}>
            <thead>
              <tr>
                <th>Client</th>
                <th>Question</th>
                <th>Status</th>
                <th>Clips</th>
                <th>Comments</th>
                <th>Opened</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              {threadsQuery.data.items.map((thread) => {
                const clientName = clientNameByLink.get(thread.link_id) ?? "Client";
                return (
                  <tr key={thread.id}>
                    <td>
                      <Link to={`/coach/clients/${thread.link_id}`}>{clientName}</Link>
                    </td>
                    <td>{thread.question || "Form-check video"}</td>
                    <td>
                      <span
                        className={`${ui.badge} ${
                          thread.status === "open"
                            ? ui.badgeWarning
                            : thread.status === "answered"
                              ? ui.badgeSuccess
                              : ""
                        }`}
                      >
                        {thread.status}
                      </span>
                    </td>
                    <td>{thread.videos.length}</td>
                    <td>{thread.comments.length}</td>
                    <td>{formatDateTime(thread.created_at, timezone)}</td>
                    <td>
                      <Link to={`/coach/videos/${thread.id}`} className={ui.secondaryButton}>
                        Review
                      </Link>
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
