import type { components } from "../api/schema.d.ts";

export type SignedUpload = components["schemas"]["SignedUpload"];
export type AllowedVideoContentType = "video/mp4" | "video/quicktime";

export const MAX_VIDEO_DURATION_MS = 180_000;
export const MAX_VIDEO_SIZE_BYTES = 524_288_000; // 500 MiB (R-V1)
export const MAX_CLIPS_PER_THREAD = 5;
export const RESUMABLE_CHUNK_BYTES = 8 * 1024 * 1024; // 8 MiB (W-V2)

/**
 * Determine the API-accepted content type for a selected clip (W-V1a).
 * Returns null if the file is neither MP4 nor QuickTime MOV.
 */
export function resolveVideoContentType(file: {
  name: string;
  type: string;
}): AllowedVideoContentType | null {
  const raw = file.type.trim().toLowerCase();
  if (raw === "video/mp4") {
    return "video/mp4";
  }
  if (raw === "video/quicktime") {
    return "video/quicktime";
  }
  if (raw === "") {
    const lower = file.name.trim().toLowerCase();
    if (lower.endsWith(".mp4")) {
      return "video/mp4";
    }
    if (lower.endsWith(".mov")) {
      return "video/quicktime";
    }
  }
  return null;
}

export interface ClipCandidate {
  name: string;
  type: string;
  size: number;
  durationMs: number;
}

export interface ClipValidationError {
  fileName: string;
  message: string;
}

export function validateClipCandidate(clip: ClipCandidate): string | null {
  if (!resolveVideoContentType(clip)) {
    return `${clip.name}: only MP4 (.mp4) and MOV (.mov) videos are supported.`;
  }
  if (!Number.isFinite(clip.durationMs) || clip.durationMs < 1) {
    return `${clip.name}: could not read clip duration. Try an MP4 or MOV clip.`;
  }
  if (clip.durationMs > MAX_VIDEO_DURATION_MS) {
    return `${clip.name}: clips must be 3 minutes or shorter.`;
  }
  if (clip.size < 1 || clip.size > MAX_VIDEO_SIZE_BYTES) {
    return `${clip.name}: clips must be 500 MB or smaller.`;
  }
  return null;
}

/**
 * Read a video File's duration in milliseconds via a detached <video> element (W-V1).
 */
export function readVideoDurationMs(file: File): Promise<number> {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file);
    const video = document.createElement("video");
    video.preload = "metadata";
    video.muted = true;
    video.playsInline = true;

    const cleanup = () => {
      video.onloadedmetadata = null;
      video.onerror = null;
      video.removeAttribute("src");
      video.load();
      URL.revokeObjectURL(url);
    };

    video.onloadedmetadata = () => {
      const durationSec = video.duration;
      cleanup();
      if (!Number.isFinite(durationSec) || durationSec <= 0) {
        reject(new Error(`Could not determine duration of ${file.name}`));
        return;
      }
      resolve(Math.max(1, Math.round(durationSec * 1000)));
    };

    video.onerror = () => {
      cleanup();
      reject(new Error(`Could not read video metadata for ${file.name}`));
    };

    video.src = url;
  });
}

export interface UploadProgress {
  loadedBytes: number;
  totalBytes: number;
  percent: number;
}

export class ResumableUploadError extends Error {
  readonly sessionUri?: string;

  constructor(message: string, sessionUri?: string) {
    super(message);
    this.name = "ResumableUploadError";
    this.sessionUri = sessionUri;
  }
}

export interface UploadVideoOptions {
  file: Blob;
  upload: SignedUpload;
  chunkSizeBytes?: number;
  maxChunkRetries?: number;
  resumeSessionUri?: string;
  signal?: AbortSignal;
  fetchFn?: typeof fetch;
  onSessionUri?: (uri: string) => void;
  onProgress?: (progress: UploadProgress) => void;
}

function parseRangeLastByte(rangeHeader: string | null): number | null {
  if (!rangeHeader) {
    return null;
  }
  const match = /bytes=\d+-(\d+)/i.exec(rangeHeader);
  if (!match?.[1]) {
    return null;
  }
  const parsed = Number.parseInt(match[1], 10);
  return Number.isFinite(parsed) ? parsed : null;
}

function reportProgress(
  onProgress: UploadVideoOptions["onProgress"],
  loadedBytes: number,
  totalBytes: number,
): void {
  if (!onProgress) {
    return;
  }
  const clamped = Math.min(Math.max(loadedBytes, 0), totalBytes);
  const percent = totalBytes > 0 ? Math.round((clamped / totalBytes) * 100) : 100;
  onProgress({ loadedBytes: clamped, totalBytes, percent });
}

function isResumableUpload(upload: SignedUpload): boolean {
  if (upload.method.toUpperCase() !== "POST") {
    return false;
  }
  for (const [key, value] of Object.entries(upload.headers)) {
    if (key.toLowerCase() === "x-goog-resumable" && value.toLowerCase() === "start") {
      return true;
    }
  }
  return false;
}

function headerValue(headers: Record<string, string>, name: string): string | undefined {
  const target = name.toLowerCase();
  for (const [k, v] of Object.entries(headers)) {
    if (k.toLowerCase() === target) {
      return v;
    }
  }
  return undefined;
}

/**
 * Pure upload state machine supporting both single-PUT (local storage) and
 * GCS resumable chunked uploads with failed-chunk offset query and resume (W-V2).
 */
export async function uploadVideoBlob(opts: UploadVideoOptions): Promise<void> {
  const fetchFn = opts.fetchFn ?? fetch;
  const totalBytes = opts.file.size;
  const chunkSize = opts.chunkSizeBytes ?? RESUMABLE_CHUNK_BYTES;
  const maxChunkRetries = opts.maxChunkRetries ?? 2;

  reportProgress(opts.onProgress, 0, totalBytes);

  if (!isResumableUpload(opts.upload)) {
    const res = await fetchFn(opts.upload.url, {
      method: opts.upload.method || "PUT",
      headers: opts.upload.headers,
      body: opts.file,
      signal: opts.signal,
    });
    if (!res.ok) {
      throw new Error(`Upload failed (${res.status})`);
    }
    reportProgress(opts.onProgress, totalBytes, totalBytes);
    return;
  }

  let sessionUri = opts.resumeSessionUri;
  const contentType =
    headerValue(opts.upload.headers, "content-type") ?? "application/octet-stream";

  if (!sessionUri) {
    const initRes = await fetchFn(opts.upload.url, {
      method: "POST",
      headers: opts.upload.headers,
      signal: opts.signal,
    });
    if (!initRes.ok) {
      throw new Error(`Could not start resumable upload (${initRes.status})`);
    }
    const location = initRes.headers.get("location") ?? initRes.headers.get("Location");
    if (!location) {
      throw new Error("Resumable upload did not return a Location header");
    }
    sessionUri = location;
    opts.onSessionUri?.(sessionUri);
  }

  const queryServerOffset = async (uri: string): Promise<{ done: boolean; offset: number }> => {
    const statusRes = await fetchFn(uri, {
      method: "PUT",
      headers: {
        "Content-Range": `bytes */${totalBytes}`,
      },
      redirect: "manual",
      signal: opts.signal,
    });
    if (statusRes.status === 200 || statusRes.status === 201) {
      return { done: true, offset: totalBytes };
    }
    if (statusRes.status === 308) {
      const last = parseRangeLastByte(statusRes.headers.get("range"));
      return { done: false, offset: last === null ? 0 : last + 1 };
    }
    throw new ResumableUploadError(
      `Resumable upload status check failed (${statusRes.status})`,
      uri,
    );
  };

  let offset = 0;
  if (opts.resumeSessionUri) {
    const status = await queryServerOffset(sessionUri);
    if (status.done) {
      reportProgress(opts.onProgress, totalBytes, totalBytes);
      return;
    }
    offset = status.offset;
    reportProgress(opts.onProgress, offset, totalBytes);
  }

  let consecutiveFailures = 0;

  while (offset < totalBytes) {
    const end = Math.min(offset + chunkSize, totalBytes) - 1;
    const chunk = opts.file.slice(offset, end + 1);

    try {
      const putRes = await fetchFn(sessionUri, {
        method: "PUT",
        headers: {
          "Content-Type": contentType,
          "Content-Range": `bytes ${offset}-${end}/${totalBytes}`,
        },
        body: chunk,
        redirect: "manual",
        signal: opts.signal,
      });

      if (putRes.status === 200 || putRes.status === 201) {
        reportProgress(opts.onProgress, totalBytes, totalBytes);
        return;
      }

      if (putRes.status === 308) {
        consecutiveFailures = 0;
        const last = parseRangeLastByte(putRes.headers.get("range"));
        offset = last === null ? end + 1 : last + 1;
        reportProgress(opts.onProgress, offset, totalBytes);
        continue;
      }

      if (putRes.status >= 500 || putRes.status === 408 || putRes.status === 429) {
        throw new Error(`Transient chunk error (${putRes.status})`);
      }

      throw new ResumableUploadError(`Chunk upload rejected (${putRes.status})`, sessionUri);
    } catch (err) {
      if (opts.signal?.aborted) {
        throw new ResumableUploadError("Upload interrupted", sessionUri);
      }
      if (err instanceof ResumableUploadError) {
        throw err;
      }
      consecutiveFailures += 1;
      if (consecutiveFailures > maxChunkRetries) {
        throw new ResumableUploadError(
          err instanceof Error ? err.message : "Chunk upload failed",
          sessionUri,
        );
      }
      const status = await queryServerOffset(sessionUri);
      if (status.done) {
        reportProgress(opts.onProgress, totalBytes, totalBytes);
        return;
      }
      offset = status.offset;
      reportProgress(opts.onProgress, offset, totalBytes);
    }
  }

  reportProgress(opts.onProgress, totalBytes, totalBytes);
}
