import { Link } from "react-router-dom";
import { useLinkVideoThreadsQuery } from "../api/queries/videos";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { formatDateTime } from "../lib/format";
import ui from "../styles/ui.module.css";

interface CoachClientVideosTabProps {
  linkId: string;
  timezone: string;
}

export function CoachClientVideosTab({ linkId, timezone }: CoachClientVideosTabProps) {
  const threadsQuery = useLinkVideoThreadsQuery(linkId);

  if (threadsQuery.isLoading) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading client videos…
      </p>
    );
  }
  if (threadsQuery.error) {
    return (
      <ErrorView
        error={threadsQuery.error}
        title="Could not load client videos"
        onRetry={() => void threadsQuery.refetch()}
      />
    );
  }

  const items = threadsQuery.data?.items ?? [];
  if (items.length === 0) {
    return (
      <Empty
        title="No video threads yet"
        description="Form-check clips uploaded by this client will appear here."
      />
    );
  }

  return (
    <div className={ui.stack}>
      {items.map((thread) => (
        <article key={thread.id} className={ui.card}>
          <div className={ui.rowBetween}>
            <strong>{thread.question || "Form-check video"}</strong>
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
          </div>
          <p className={ui.muted}>
            {thread.videos.length} {thread.videos.length === 1 ? "clip" : "clips"} ·{" "}
            {thread.comments.length} {thread.comments.length === 1 ? "comment" : "comments"} ·{" "}
            {formatDateTime(thread.created_at, timezone)}
          </p>
          <div className={ui.row}>
            <Link to={`/coach/videos/${thread.id}`} className={ui.secondaryButton}>
              Review thread
            </Link>
          </div>
        </article>
      ))}
    </div>
  );
}
