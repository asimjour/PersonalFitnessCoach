import { Link } from "react-router-dom";
import { useLinkVideoThreadsQuery } from "../api/queries/videos";
import { useAuth } from "../auth/AuthProvider";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { formatDateTime } from "../lib/format";
import { getLastSeen } from "../lib/storage";
import ui from "../styles/ui.module.css";

export function MemberVideosPage() {
  const { me } = useAuth();
  const linkId = me?.link?.id;
  const timezone = me?.actor.timezone ?? "UTC";
  const threadsQuery = useLinkVideoThreadsQuery(linkId);

  if (!linkId) {
    return (
      <div className={ui.stack}>
        <h1 className={ui.pageTitle}>Videos</h1>
        <Empty
          title="No active coach yet"
          description="Pick a coach first to send form-check videos."
          action={
            <Link to="/app/coaches" className={ui.primaryButton}>
              Choose a coach
            </Link>
          }
        />
      </div>
    );
  }

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <h1 className={ui.pageTitle}>Videos</h1>
        <Link to="/app/videos/new" className={ui.primaryButton}>
          New video
        </Link>
      </div>

      {threadsQuery.isLoading && (
        <p className={ui.muted} aria-busy="true">
          Loading video threads…
        </p>
      )}
      {threadsQuery.error && (
        <ErrorView
          error={threadsQuery.error}
          title="Could not load videos"
          onRetry={() => void threadsQuery.refetch()}
        />
      )}

      {threadsQuery.data && threadsQuery.data.items.length === 0 && (
        <Empty
          title="No video threads yet"
          description="Record or choose up to 5 short clips to ask your coach for form feedback."
          action={
            <Link to="/app/videos/new" className={ui.primaryButton}>
              New video
            </Link>
          }
        />
      )}

      {threadsQuery.data && threadsQuery.data.items.length > 0 && (
        <div className={ui.stack}>
          {threadsQuery.data.items.map((thread) => {
            const lastSeen = getLastSeen(`video-thread:${thread.id}`);
            const latestCommentAt =
              thread.comments.length > 0
                ? thread.comments[thread.comments.length - 1]?.created_at
                : null;
            const hasNewFeedback =
              thread.status === "answered" &&
              Boolean(
                latestCommentAt &&
                (!lastSeen || new Date(latestCommentAt).getTime() > new Date(lastSeen).getTime()),
              );

            return (
              <article key={thread.id} className={ui.card}>
                <div className={ui.rowBetween}>
                  <div className={ui.row}>
                    <strong>{thread.question || "Form-check video"}</strong>
                    {hasNewFeedback && (
                      <span className={`${ui.badge} ${ui.badgeAi}`} aria-label="New feedback">
                        New
                      </span>
                    )}
                  </div>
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
                  <Link to={`/app/videos/${thread.id}`} className={ui.secondaryButton}>
                    Open thread
                  </Link>
                </div>
              </article>
            );
          })}
        </div>
      )}
    </div>
  );
}
