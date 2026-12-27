import { useEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { linksKeys } from "../api/queries/links";
import type { components } from "../api/schema.d.ts";
import {
  useCompleteVideoMutation,
  useVideoDownloadQuery,
  type Video,
  type VideoComment,
  type VideoThread,
} from "../api/queries/videos";
import { useOptionalAuth } from "../auth/AuthProvider";
import { formatDateTime, formatVideoTimestamp } from "../lib/format";
import { newClientId } from "../lib/ids";
import {
  clearPendingClip,
  getPendingClip,
  updatePendingClipSessionUri,
} from "../lib/pendingUploads";
import { ResumableUploadError, uploadVideoBlob } from "../lib/upload";
import { Avatar } from "./Avatar";
import { Empty } from "./Empty";
import { ErrorView } from "./ErrorView";
import { ProvenanceBadge } from "./ProvenanceBadge";
import styles from "./VideoPlayer.module.css";
import ui from "../styles/ui.module.css";

interface VideoPlayerProps {
  thread: VideoThread;
  canTimestampComment: boolean;
  canClose: boolean;
  isMemberView?: boolean;
  timezone?: string;
  onPostComment: (input: {
    id: string;
    video_id?: string;
    timestamp_ms?: number;
    body: string;
  }) => Promise<void>;
  onCloseThread: () => Promise<void>;
  onClipResumed?: () => Promise<void>;
}

export function VideoPlayer({
  thread,
  canTimestampComment,
  canClose,
  isMemberView = false,
  timezone = "UTC",
  onPostComment,
  onCloseThread,
  onClipResumed,
}: VideoPlayerProps) {
  const me = useOptionalAuth()?.me ?? null;
  const queryClient = useQueryClient();
  const cachedLink = queryClient.getQueryData<components["schemas"]["Link"]>(
    linksKeys.detail(thread.link_id),
  );
  const photoByActorId = useMemo(() => {
    const map = new Map<string, string>();
    if (me?.actor) {
      map.set(me.actor.id, me.actor.photo_url);
    }
    if (me?.link) {
      map.set(me.link.coach.id, me.link.coach.photo_url);
      map.set(me.link.client.id, me.link.client.photo_url);
    }
    if (cachedLink) {
      map.set(cachedLink.coach.id, cachedLink.coach.photo_url);
      map.set(cachedLink.client.id, cachedLink.client.photo_url);
    }
    return map;
  }, [me, cachedLink]);

  const [selectedVideoId, setSelectedVideoId] = useState<string>(thread.videos[0]?.id ?? "");
  const [currentTimeMs, setCurrentTimeMs] = useState(0);
  const [unsupportedPlayback, setUnsupportedPlayback] = useState(false);
  const [refreshedOnceForId, setRefreshedOnceForId] = useState<string | null>(null);
  const [pendingSeekMs, setPendingSeekMs] = useState<number | null>(null);

  const [pinnedVideoId, setPinnedVideoId] = useState<string | null>(null);
  const [pinnedTimestampMs, setPinnedTimestampMs] = useState<number | null>(null);
  const [commentBody, setCommentBody] = useState("");
  const [pendingCommentId, setPendingCommentId] = useState<string>(() => newClientId());
  const [commentError, setCommentError] = useState<unknown>(null);
  const [commentSubmitting, setCommentSubmitting] = useState(false);

  const [closeError, setCloseError] = useState<unknown>(null);
  const [closing, setClosing] = useState(false);

  const [resumingClipId, setResumingClipId] = useState<string | null>(null);
  const [resumePercent, setResumePercent] = useState(0);
  const [resumeError, setResumeError] = useState<string | null>(null);

  const videoRef = useRef<HTMLVideoElement | null>(null);
  const commentInputRef = useRef<HTMLTextAreaElement | null>(null);
  const completeVideo = useCompleteVideoMutation();

  const activeClip: Video | undefined =
    thread.videos.find((v) => v.id === selectedVideoId) ?? thread.videos[0];

  const downloadQuery = useVideoDownloadQuery(activeClip?.id, activeClip?.status === "ready");
  const downloadUrl = downloadQuery.data?.url;

  useEffect(() => {
    setUnsupportedPlayback(false);
    setRefreshedOnceForId(null);
    if (pendingSeekMs === null) {
      setCurrentTimeMs(0);
    }
  }, [activeClip?.id]);

  // Apply deferred seek once the newly selected clip loads metadata.
  useEffect(() => {
    const el = videoRef.current;
    if (!el || pendingSeekMs === null) {
      return;
    }
    const targetSec = pendingSeekMs / 1000;
    const applySeek = () => {
      el.currentTime = targetSec;
      setCurrentTimeMs(pendingSeekMs);
      setPendingSeekMs(null);
    };
    if (el.readyState >= 1) {
      applySeek();
      return;
    }
    el.addEventListener("loadedmetadata", applySeek, { once: true });
    return () => {
      el.removeEventListener("loadedmetadata", applySeek);
    };
  }, [pendingSeekMs, activeClip?.id, downloadUrl]);

  const handleVideoError = () => {
    const el = videoRef.current;
    const mediaError = el?.error;
    // MEDIA_ERR_SRC_NOT_SUPPORTED (4) -> W-V4 fallback (e.g. HEVC or QuickTime in non-supporting browser)
    if (mediaError && mediaError.code === MediaError.MEDIA_ERR_SRC_NOT_SUPPORTED) {
      setUnsupportedPlayback(true);
      return;
    }
    // Other errors (e.g. expired signed URL): refresh download URL once (W-V4).
    if (activeClip && refreshedOnceForId !== activeClip.id) {
      setRefreshedOnceForId(activeClip.id);
      void downloadQuery.refetch();
    }
  };

  const handleSelectClip = (clipId: string) => {
    setSelectedVideoId(clipId);
    setPendingSeekMs(null);
  };

  const handleScrub = (nextMs: number) => {
    setCurrentTimeMs(nextMs);
    const el = videoRef.current;
    if (el && el.readyState >= 1) {
      el.currentTime = nextMs / 1000;
    }
  };

  const handleSeekToComment = (comment: VideoComment) => {
    if (comment.timestamp_ms === null || comment.timestamp_ms === undefined) {
      return;
    }
    const targetVideoId = comment.video_id ?? activeClip?.id;
    if (targetVideoId && targetVideoId !== activeClip?.id) {
      setSelectedVideoId(targetVideoId);
      setCurrentTimeMs(comment.timestamp_ms);
      setPendingSeekMs(comment.timestamp_ms);
      return;
    }
    setCurrentTimeMs(comment.timestamp_ms);
    const el = videoRef.current;
    if (el && el.readyState >= 1) {
      el.currentTime = comment.timestamp_ms / 1000;
    } else {
      setPendingSeekMs(comment.timestamp_ms);
    }
  };

  const handleCaptureTimestamp = () => {
    if (!activeClip) {
      return;
    }
    const el = videoRef.current;
    let capturedMs = currentTimeMs;
    if (el && !unsupportedPlayback && el.readyState >= 1) {
      el.pause();
      capturedMs = Math.round(el.currentTime * 1000);
    }
    const clamped = Math.max(0, Math.min(capturedMs, activeClip.duration_ms));
    setCurrentTimeMs(clamped);
    setPinnedVideoId(activeClip.id);
    setPinnedTimestampMs(clamped);
    commentInputRef.current?.focus();
  };

  const handleResumePendingClip = async (clip: Video) => {
    const entry = getPendingClip(clip.id);
    if (!entry) {
      return;
    }
    setResumingClipId(clip.id);
    setResumePercent(0);
    setResumeError(null);
    try {
      await uploadVideoBlob({
        file: entry.file,
        upload: entry.upload,
        resumeSessionUri: entry.sessionUri,
        onSessionUri: (uri) => updatePendingClipSessionUri(clip.id, uri),
        onProgress: (p) => setResumePercent(p.percent),
      });
      await completeVideo.mutateAsync(clip.id);
      clearPendingClip(clip.id);
      await onClipResumed?.();
    } catch (err) {
      if (err instanceof ResumableUploadError && err.sessionUri) {
        updatePendingClipSessionUri(clip.id, err.sessionUri);
      }
      setResumeError(err instanceof Error ? err.message : "Could not resume upload.");
    } finally {
      setResumingClipId(null);
    }
  };

  const handleSubmitComment = async (event: React.FormEvent) => {
    event.preventDefault();
    const trimmed = commentBody.trim();
    if (!trimmed) {
      return;
    }
    setCommentError(null);
    setCommentSubmitting(true);
    try {
      const payload: {
        id: string;
        video_id?: string;
        timestamp_ms?: number;
        body: string;
      } = {
        id: pendingCommentId,
        body: trimmed,
      };
      if (canTimestampComment && pinnedVideoId && pinnedTimestampMs !== null) {
        payload.video_id = pinnedVideoId;
        payload.timestamp_ms = pinnedTimestampMs;
      }
      await onPostComment(payload);
      setCommentBody("");
      setPinnedVideoId(null);
      setPinnedTimestampMs(null);
      setPendingCommentId(newClientId());
    } catch (err) {
      setCommentError(err);
    } finally {
      setCommentSubmitting(false);
    }
  };

  const handleClose = async () => {
    setCloseError(null);
    setClosing(true);
    try {
      await onCloseThread();
    } catch (err) {
      setCloseError(err);
    } finally {
      setClosing(false);
    }
  };

  const activeClipComments = thread.comments.filter(
    (c) => activeClip && c.video_id === activeClip.id && c.timestamp_ms !== null,
  );
  const clipIndexById = new Map(thread.videos.map((v, idx) => [v.id, idx + 1]));

  return (
    <div className={ui.stack}>
      <section className={ui.card}>
        <div className={ui.rowBetween}>
          <div>
            <h2 className={ui.sectionTitle}>{thread.question || "Form-check video thread"}</h2>
            <p className={ui.muted}>
              Opened {formatDateTime(thread.created_at, timezone)} · {thread.videos.length}{" "}
              {thread.videos.length === 1 ? "clip" : "clips"}
            </p>
          </div>
          <div className={ui.row}>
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
            {canClose && thread.status !== "closed" && (
              <button
                type="button"
                className={ui.secondaryButton}
                disabled={closing}
                onClick={() => void handleClose()}
              >
                {closing ? "Closing…" : "Close thread"}
              </button>
            )}
          </div>
        </div>
        {closeError ? <ErrorView error={closeError} title="Could not close thread" /> : null}

        {thread.videos.length > 1 && (
          <div className={ui.row} role="tablist" aria-label="Video clips">
            {thread.videos.map((clip, index) => {
              const selected = clip.id === activeClip?.id;
              return (
                <button
                  key={clip.id}
                  type="button"
                  role="tab"
                  aria-selected={selected}
                  className={selected ? ui.primaryButton : ui.secondaryButton}
                  onClick={() => handleSelectClip(clip.id)}
                >
                  Clip {index + 1} ({formatVideoTimestamp(clip.duration_ms)})
                </button>
              );
            })}
          </div>
        )}

        {activeClip && (
          <div className={ui.stackSm}>
            {activeClip.status === "deleted" && (
              <div className={ui.bannerWarning} role="status">
                Video removed after 180 days. Comments from this thread are still shown below.
              </div>
            )}

            {activeClip.status === "pending" && (
              <div className={ui.bannerWarning} role="status">
                {isMemberView && getPendingClip(activeClip.id) ? (
                  <div className={ui.stackSm}>
                    <p style={{ margin: 0 }}>Upload not finished, tap to resume.</p>
                    {resumingClipId === activeClip.id ? (
                      <div className={styles.progressTrack} aria-label="Resume upload progress">
                        <div
                          className={styles.progressFill}
                          style={{ width: `${resumePercent}%` }}
                        />
                      </div>
                    ) : (
                      <button
                        type="button"
                        className={ui.primaryButton}
                        onClick={() => void handleResumePendingClip(activeClip)}
                      >
                        Resume upload
                      </button>
                    )}
                    {resumeError && <p className={ui.muted}>{resumeError}</p>}
                  </div>
                ) : (
                  <p style={{ margin: 0 }}>
                    {isMemberView
                      ? "Upload failed, add the clip again."
                      : "This clip is still uploading."}
                  </p>
                )}
              </div>
            )}

            {activeClip.status === "ready" && (
              <>
                {downloadQuery.isLoading && (
                  <p className={ui.muted} aria-busy="true">
                    Loading video…
                  </p>
                )}
                {downloadQuery.error && (
                  <ErrorView
                    error={downloadQuery.error}
                    title="Could not load video"
                    onRetry={() => void downloadQuery.refetch()}
                  />
                )}
                {downloadUrl && !unsupportedPlayback && (
                  <div className={styles.playerWrap}>
                    <video
                      ref={videoRef}
                      key={`${activeClip.id}:${downloadUrl}`}
                      className={styles.video}
                      src={downloadUrl}
                      controls
                      playsInline
                      preload="metadata"
                      onTimeUpdate={(e) => {
                        setCurrentTimeMs(Math.round(e.currentTarget.currentTime * 1000));
                      }}
                      onSeeked={(e) => {
                        setCurrentTimeMs(Math.round(e.currentTarget.currentTime * 1000));
                      }}
                      onError={handleVideoError}
                    />
                  </div>
                )}
                {downloadUrl && unsupportedPlayback && (
                  <div className={ui.bannerWarning} role="alert">
                    <p style={{ margin: "0 0 var(--space-2)" }}>
                      This browser can&apos;t play this clip. Try Safari or Edge, or download it.
                    </p>
                    <a
                      href={downloadUrl}
                      download
                      className={ui.secondaryButton}
                      rel="noopener noreferrer"
                    >
                      Download clip
                    </a>
                  </div>
                )}
              </>
            )}

            {activeClip.duration_ms > 0 && activeClip.status !== "deleted" && (
              <div className={ui.stackSm}>
                <input
                  type="range"
                  aria-label="Clip position"
                  min={0}
                  max={activeClip.duration_ms}
                  step={100}
                  value={currentTimeMs}
                  onChange={(e) => handleScrub(Number(e.target.value))}
                />
                {activeClipComments.length > 0 && (
                  <div className={styles.timeline} aria-label="Comment timeline markers">
                    {activeClipComments.map((c) => {
                      const pct = Math.min(
                        100,
                        Math.max(0, ((c.timestamp_ms ?? 0) / activeClip.duration_ms) * 100),
                      );
                      return (
                        <button
                          key={c.id}
                          type="button"
                          className={styles.marker}
                          style={{ left: `${pct}%` }}
                          title={`${formatVideoTimestamp(c.timestamp_ms ?? 0)}: ${c.body}`}
                          aria-label={`Jump to comment at ${formatVideoTimestamp(c.timestamp_ms ?? 0)}`}
                          onClick={() => handleSeekToComment(c)}
                        />
                      );
                    })}
                  </div>
                )}
              </div>
            )}

            {canTimestampComment &&
              thread.status !== "closed" &&
              activeClip.status !== "deleted" && (
                <div className={ui.row}>
                  <button
                    type="button"
                    className={ui.primaryButton}
                    onClick={handleCaptureTimestamp}
                  >
                    Comment at {formatVideoTimestamp(currentTimeMs)}
                  </button>
                  <span className={ui.muted}>
                    Clip {clipIndexById.get(activeClip.id) ?? 1} ·{" "}
                    {formatVideoTimestamp(currentTimeMs)} /{" "}
                    {formatVideoTimestamp(activeClip.duration_ms)}
                  </span>
                </div>
              )}
          </div>
        )}
      </section>

      <section className={ui.card}>
        <h3 className={ui.sectionTitle}>Comments</h3>
        {thread.comments.length === 0 ? (
          <Empty
            title="No comments yet"
            description={
              canTimestampComment
                ? "Play a clip and tap Comment at to leave timestamped form feedback."
                : "Your coach will add timestamped form feedback here once reviewed."
            }
          />
        ) : (
          <div className={ui.stackSm}>
            {thread.comments.map((comment) => {
              const clipNum = comment.video_id ? clipIndexById.get(comment.video_id) : undefined;
              return (
                <article key={comment.id} className={styles.commentCard}>
                  <div className={ui.rowBetween}>
                    <div className={ui.row}>
                      {comment.provenance.author && (
                        <Avatar
                          id={comment.provenance.author.id}
                          name={comment.provenance.author.display_name}
                          photoUrl={photoByActorId.get(comment.provenance.author.id)}
                          size="sm"
                        />
                      )}
                      <ProvenanceBadge provenance={comment.provenance} />
                      {comment.timestamp_ms !== null && comment.timestamp_ms !== undefined && (
                        <button
                          type="button"
                          className={styles.timestampButton}
                          onClick={() => handleSeekToComment(comment)}
                        >
                          {clipNum ? `Clip ${clipNum} · ` : ""}
                          {formatVideoTimestamp(comment.timestamp_ms)}
                        </button>
                      )}
                    </div>
                    <span className={ui.muted}>{formatDateTime(comment.created_at, timezone)}</span>
                  </div>
                  <p style={{ margin: 0, whiteSpace: "pre-wrap" }}>{comment.body}</p>
                </article>
              );
            })}
          </div>
        )}

        {thread.status === "closed" ? (
          <p className={ui.muted}>This thread is closed.</p>
        ) : (
          <form className={ui.stackSm} onSubmit={(e) => void handleSubmitComment(e)}>
            {canTimestampComment && pinnedTimestampMs !== null && pinnedVideoId && (
              <div className={ui.rowBetween}>
                <span className={`${ui.badge} ${ui.badgeAi}`}>
                  Pinned to Clip {clipIndexById.get(pinnedVideoId) ?? 1} at{" "}
                  {formatVideoTimestamp(pinnedTimestampMs)}
                </span>
                <button
                  type="button"
                  className={ui.secondaryButton}
                  onClick={() => {
                    setPinnedVideoId(null);
                    setPinnedTimestampMs(null);
                  }}
                >
                  Clear timestamp
                </button>
              </div>
            )}
            <div className={ui.field}>
              <label className={ui.label} htmlFor="video-comment-body">
                {canTimestampComment ? "Feedback comment" : "Reply to your coach"}
              </label>
              <textarea
                ref={commentInputRef}
                id="video-comment-body"
                className={ui.textarea}
                value={commentBody}
                onChange={(e) => setCommentBody(e.target.value)}
                placeholder={
                  canTimestampComment
                    ? "Write form feedback…"
                    : "Ask a follow-up question or reply…"
                }
                required
              />
            </div>
            {commentError ? (
              <ErrorView error={commentError} title="Could not post comment" />
            ) : null}
            <div className={ui.row}>
              <button
                type="submit"
                className={ui.primaryButton}
                disabled={commentSubmitting || commentBody.trim().length === 0}
              >
                {commentSubmitting
                  ? "Posting…"
                  : canTimestampComment
                    ? "Post comment"
                    : "Send reply"}
              </button>
            </div>
          </form>
        )}
      </section>
    </div>
  );
}
