import { useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import {
  useCompleteVideoMutation,
  useCreateVideoMutation,
  useCreateVideoThreadMutation,
} from "../api/queries/videos";
import { useAuth } from "../auth/AuthProvider";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import styles from "../components/VideoPlayer.module.css";
import { formatVideoTimestamp } from "../lib/format";
import { newClientId } from "../lib/ids";
import {
  clearPendingClip,
  registerPendingClip,
  updatePendingClipSessionUri,
} from "../lib/pendingUploads";
import {
  MAX_CLIPS_PER_THREAD,
  ResumableUploadError,
  readVideoDurationMs,
  resolveVideoContentType,
  uploadVideoBlob,
  validateClipCandidate,
  type AllowedVideoContentType,
} from "../lib/upload";
import ui from "../styles/ui.module.css";

interface SelectedClip {
  videoId: string;
  file: File;
  contentType: AllowedVideoContentType;
  durationMs: number;
  status: "ready_to_upload" | "uploading" | "done" | "error";
  progress: number;
  errorMessage?: string;
}

export function NewVideoPage() {
  const { me } = useAuth();
  const navigate = useNavigate();
  const linkId = me?.link?.id ?? "";

  const [clips, setClips] = useState<SelectedClip[]>([]);
  const [question, setQuestion] = useState("");
  const [selectionError, setSelectionError] = useState<string | null>(null);
  const [submitError, setSubmitError] = useState<unknown>(null);
  const [inspecting, setInspecting] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const threadIdRef = useRef<string>(newClientId());
  const abortRef = useRef<AbortController | null>(null);

  const createVideo = useCreateVideoMutation();
  const completeVideo = useCompleteVideoMutation();
  const createThread = useCreateVideoThreadMutation(linkId);

  useEffect(() => {
    return () => {
      abortRef.current?.abort();
    };
  }, []);

  if (!linkId) {
    return (
      <div className={ui.stack}>
        <h1 className={ui.pageTitle}>New video</h1>
        <Empty
          title="No active coach yet"
          description="Pick a coach before uploading form-check clips."
          action={
            <Link to="/app/coaches" className={ui.primaryButton}>
              Choose a coach
            </Link>
          }
        />
      </div>
    );
  }

  const handleFileChange = async (event: React.ChangeEvent<HTMLInputElement>) => {
    const picked = Array.from(event.target.files ?? []);
    event.target.value = "";
    if (picked.length === 0) {
      return;
    }
    setSelectionError(null);
    setSubmitError(null);

    if (clips.length + picked.length > MAX_CLIPS_PER_THREAD) {
      setSelectionError(`You can attach up to ${MAX_CLIPS_PER_THREAD} clips per thread.`);
      return;
    }

    setInspecting(true);
    const errors: string[] = [];
    const accepted: SelectedClip[] = [];

    for (const file of picked) {
      const contentType = resolveVideoContentType(file);
      if (!contentType) {
        errors.push(`${file.name}: only MP4 (.mp4) and MOV (.mov) videos are supported.`);
        continue;
      }
      try {
        const durationMs = await readVideoDurationMs(file);
        const validationErr = validateClipCandidate({
          name: file.name,
          type: file.type,
          size: file.size,
          durationMs,
        });
        if (validationErr) {
          errors.push(validationErr);
          continue;
        }
        accepted.push({
          videoId: newClientId(),
          file,
          contentType,
          durationMs,
          status: "ready_to_upload",
          progress: 0,
        });
      } catch (err) {
        errors.push(
          err instanceof Error ? err.message : `${file.name}: could not read video metadata.`,
        );
      }
    }

    setInspecting(false);
    if (errors.length > 0) {
      setSelectionError(errors.join(" "));
    }
    if (accepted.length > 0) {
      setClips((prev) => [...prev, ...accepted]);
    }
  };

  const removeClip = (videoId: string) => {
    setClips((prev) => prev.filter((c) => c.videoId !== videoId));
    setSelectionError(null);
  };

  const handleSubmit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (clips.length === 0 || submitting) {
      return;
    }
    setSubmitting(true);
    setSubmitError(null);
    const controller = new AbortController();
    abortRef.current = controller;

    try {
      // 1. Register each pending video (W-V2, W-M2).
      const uploads = new Map<string, Awaited<ReturnType<typeof createVideo.mutateAsync>>>();
      for (const clip of clips) {
        const res = await createVideo.mutateAsync({
          id: clip.videoId,
          content_type: clip.contentType,
          duration_ms: clip.durationMs,
          size_bytes: clip.file.size,
        });
        uploads.set(clip.videoId, res);
        registerPendingClip({
          videoId: clip.videoId,
          file: clip.file,
          upload: res.upload,
        });
      }

      // 2. Create thread while clips are pending (W-V3, R-V3).
      const thread = await createThread.mutateAsync({
        id: threadIdRef.current,
        video_ids: clips.map((c) => c.videoId),
        question: question.trim() || undefined,
      });

      // 3. Upload each clip and mark it complete (W-V2).
      for (const clip of clips) {
        const created = uploads.get(clip.videoId);
        if (!created) {
          continue;
        }
        setClips((prev) =>
          prev.map((c) => (c.videoId === clip.videoId ? { ...c, status: "uploading" } : c)),
        );
        try {
          await uploadVideoBlob({
            file: clip.file,
            upload: created.upload,
            signal: controller.signal,
            onSessionUri: (uri) => updatePendingClipSessionUri(clip.videoId, uri),
            onProgress: (p) => {
              setClips((prev) =>
                prev.map((c) => (c.videoId === clip.videoId ? { ...c, progress: p.percent } : c)),
              );
            },
          });
          await completeVideo.mutateAsync(clip.videoId);
          clearPendingClip(clip.videoId);
          setClips((prev) =>
            prev.map((c) =>
              c.videoId === clip.videoId ? { ...c, status: "done", progress: 100 } : c,
            ),
          );
        } catch (err) {
          if (err instanceof ResumableUploadError && err.sessionUri) {
            updatePendingClipSessionUri(clip.videoId, err.sessionUri);
          }
          setClips((prev) =>
            prev.map((c) =>
              c.videoId === clip.videoId
                ? {
                    ...c,
                    status: "error",
                    errorMessage: err instanceof Error ? err.message : "Upload failed",
                  }
                : c,
            ),
          );
          throw err;
        }
      }

      void navigate(`/app/videos/${thread.id}`);
    } catch (err) {
      if (!controller.signal.aborted) {
        setSubmitError(err);
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <div>
          <Link to="/app/videos" className={ui.muted}>
            ← Back to Videos
          </Link>
          <h1 className={ui.pageTitle}>New video</h1>
        </div>
      </div>

      <form className={ui.card} onSubmit={(e) => void handleSubmit(e)}>
        <div className={ui.field}>
          <label className={ui.label} htmlFor="video-clips-input">
            Add clips (MP4 or MOV, up to 3 minutes each, max 5 clips)
          </label>
          <input
            id="video-clips-input"
            type="file"
            accept="video/*"
            multiple
            disabled={submitting || inspecting}
            onChange={(e) => void handleFileChange(e)}
          />
        </div>

        {inspecting && (
          <p className={ui.muted} aria-busy="true">
            Checking video duration…
          </p>
        )}
        {selectionError && (
          <div className={ui.bannerWarning} role="alert">
            {selectionError}
          </div>
        )}

        {clips.length > 0 && (
          <div className={ui.stackSm}>
            {clips.map((clip, idx) => (
              <div key={clip.videoId} className={ui.card}>
                <div className={ui.rowBetween}>
                  <div>
                    <strong>
                      Clip {idx + 1}: {clip.file.name}
                    </strong>
                    <p className={ui.muted}>
                      {formatVideoTimestamp(clip.durationMs)} · {(clip.file.size / 1024).toFixed(1)}{" "}
                      KB
                    </p>
                  </div>
                  {!submitting && (
                    <button
                      type="button"
                      className={ui.secondaryButton}
                      onClick={() => removeClip(clip.videoId)}
                    >
                      Remove
                    </button>
                  )}
                </div>
                {(clip.status === "uploading" || clip.status === "done") && (
                  <div>
                    <div
                      className={styles.progressTrack}
                      aria-label={`Upload progress ${clip.progress}%`}
                    >
                      <div className={styles.progressFill} style={{ width: `${clip.progress}%` }} />
                    </div>
                    <p className={ui.muted}>
                      {clip.status === "done" ? "Uploaded" : `Uploading… ${clip.progress}%`}
                    </p>
                  </div>
                )}
                {clip.errorMessage && <p className={ui.muted}>{clip.errorMessage}</p>}
              </div>
            ))}
          </div>
        )}

        <div className={ui.field}>
          <label className={ui.label} htmlFor="video-question-input">
            Question for your coach (optional)
          </label>
          <textarea
            id="video-question-input"
            className={ui.textarea}
            value={question}
            onChange={(e) => setQuestion(e.target.value)}
            placeholder="What would you like your coach to check?"
            disabled={submitting}
          />
        </div>

        {submitError ? <ErrorView error={submitError} title="Could not send video" /> : null}

        <div className={ui.row}>
          <button
            type="submit"
            className={ui.primaryButton}
            disabled={clips.length === 0 || submitting || inspecting}
          >
            {submitting ? "Sending…" : "Send"}
          </button>
          <Link to="/app/videos" className={ui.secondaryButton}>
            Cancel
          </Link>
        </div>
      </form>
    </div>
  );
}
