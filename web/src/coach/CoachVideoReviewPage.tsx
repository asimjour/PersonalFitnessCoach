import { Link, useParams } from "react-router-dom";
import { useLinkQuery } from "../api/queries/links";
import {
  useCloseVideoThreadMutation,
  usePostVideoCommentMutation,
  useVideoThreadQuery,
} from "../api/queries/videos";
import { useAuth } from "../auth/AuthProvider";
import { ErrorView } from "../components/ErrorView";
import { VideoPlayer } from "../components/VideoPlayer";
import ui from "../styles/ui.module.css";

export function CoachVideoReviewPage() {
  const { threadId = "" } = useParams<{ threadId: string }>();
  const { me } = useAuth();
  const timezone = me?.actor.timezone ?? "UTC";

  const threadQuery = useVideoThreadQuery(threadId);
  const linkQuery = useLinkQuery(threadQuery.data?.link_id ?? "");
  const postComment = usePostVideoCommentMutation(threadId, threadQuery.data?.link_id);
  const closeThread = useCloseVideoThreadMutation(threadId, threadQuery.data?.link_id);

  const link = linkQuery.data;
  const isSupervised = Boolean(
    link && link.coach.kind === "agent" && me?.actor.id !== link.coach.id,
  );

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <div>
          <Link to="/coach/videos" className={ui.muted}>
            ← Back to Videos
          </Link>
          <h1 className={ui.pageTitle}>
            {link ? `Video review · ${link.client.display_name}` : "Video review"}
          </h1>
          {isSupervised && link && (
            <p className={ui.bannerSuccess} style={{ marginTop: "var(--space-2)" }}>
              Coached by {link.coach.display_name} (AI coach), you supervise
            </p>
          )}
        </div>
        {link && (
          <Link to={`/coach/clients/${link.id}`} className={ui.secondaryButton}>
            Open client
          </Link>
        )}
      </div>

      {threadQuery.isLoading && (
        <p className={ui.muted} aria-busy="true">
          Loading video thread…
        </p>
      )}
      {threadQuery.error && (
        <ErrorView
          error={threadQuery.error}
          title="Could not load video thread"
          onRetry={() => void threadQuery.refetch()}
        />
      )}
      {threadQuery.data && (
        <VideoPlayer
          thread={threadQuery.data}
          canTimestampComment={true}
          canClose={true}
          timezone={timezone}
          onPostComment={async ({ id, video_id, timestamp_ms, body }) => {
            await postComment.mutateAsync({ id, video_id, timestamp_ms, body });
          }}
          onCloseThread={async () => {
            await closeThread.mutateAsync();
          }}
        />
      )}
    </div>
  );
}
