import type { components } from "../api/schema.d.ts";

export type SignedUpload = components["schemas"]["SignedUpload"];

export interface PendingClipEntry {
  videoId: string;
  file: File;
  upload: SignedUpload;
  sessionUri?: string;
}

/**
 * Tab-scoped in-memory registry of clips whose upload was interrupted before completion (W-V3).
 * Cleared on page reload (no background upload or persistent file storage).
 */
const pendingClips = new Map<string, PendingClipEntry>();

export function registerPendingClip(entry: PendingClipEntry): void {
  pendingClips.set(entry.videoId, entry);
}

export function updatePendingClipSessionUri(videoId: string, sessionUri: string): void {
  const existing = pendingClips.get(videoId);
  if (existing) {
    existing.sessionUri = sessionUri;
  }
}

export function getPendingClip(videoId: string): PendingClipEntry | undefined {
  return pendingClips.get(videoId);
}

export function clearPendingClip(videoId: string): void {
  pendingClips.delete(videoId);
}
