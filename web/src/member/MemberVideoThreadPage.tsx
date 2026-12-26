import { useEffect } from "react";
import { Link, useParams } from "react-router-dom";
import {
  useCloseVideoThreadMutation,
  usePostVideoCommentMutation,
  useVideoThreadQuery,
} from "../api/queries/videos";
import { useAuth } from "../auth/AuthProvider";
import { ErrorView } from "../components/ErrorView";
import { VideoPlayer } from "../components/VideoPlayer";
import { setLastSeen } from "../lib/storage";
import ui from "../styles/ui.module.css";

export function MemberVideoThreadPage() {
  const { threadId = "" } = useParams<{ threadId: string }>();
  const { me } = useAuth();
  const timezone = me?.actor.timezone ?? "UTC";

  const threadQuery = useVideoThreadQuery(threadId);
  const postComment = usePostVideoCommentMutation(threadId, threadQuery.data?.link_id);
  const closeThread = useCloseVideoThreadMutation(threadId, threadQuery.data?.link_id);

  useEffect(() => {
    const thread = threadQuery.data;
    if (!threadId || !thread) {
      return;
    }
    const latest =
      thread.comments.length > 0
        ? thread.comments[thread.comments.length - 1]?.created_at
        : thread.created_at;
    if (latest) {
      setLastSeen(`video-thread:${threadId}`, latest);
    }
  }, [threadId, threadQuery.data]);

  return (
    <div className={ui.stack}>
      <div>
        <Link to="/app/videos" className={ui.muted}>
          ← Back to Videos
        </Link>
        <h1 className={ui.pageTitle}>Video thread</h1>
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
          canTimestampComment={false}
          canClose={true}
          isMemberView={true}
          timezone={timezone}
          onPostComment={async ({ id, body }) => {
            await postComment.mutateAsync({ id, body });
          }}
          onCloseThread={async () => {
            await closeThread.mutateAsync();
          }}
          onClipResumed={async () => {
            await threadQuery.refetch();
          }}
        />
      )}
    </div>
  );
}
