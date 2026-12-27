import { useEffect, useId, useState, type ChangeEvent } from "react";
import { ApiError } from "../api/client";
import {
  MAX_IMAGE_BYTES,
  resolveImageContentType,
  uploadAndCompleteImage,
} from "../api/queries/images";
import ui from "../styles/ui.module.css";
import styles from "./PhotoUploader.module.css";

/**
 * Center-crops an image file to a square JPEG (max 1024x1024) in the browser canvas.
 * Falls back to the original file bytes if canvas decoding is unavailable (e.g. jsdom).
 */
async function cropToSquare(
  file: File,
  fallbackType: "image/jpeg" | "image/png" | "image/webp",
  maxSide: number,
): Promise<{ blob: Blob; contentType: "image/jpeg" | "image/png" | "image/webp" }> {
  if (typeof document === "undefined" || typeof URL.createObjectURL !== "function") {
    return { blob: file, contentType: fallbackType };
  }
  const objectUrl = URL.createObjectURL(file);
  try {
    const img = await new Promise<HTMLImageElement>((resolve, reject) => {
      const el = new Image();
      el.onload = () => resolve(el);
      el.onerror = () => reject(new Error("Could not decode image preview"));
      el.src = objectUrl;
    });
    const sw = img.naturalWidth || img.width;
    const sh = img.naturalHeight || img.height;
    if (sw <= 0 || sh <= 0) {
      return { blob: file, contentType: fallbackType };
    }
    const side = Math.min(sw, sh);
    const sx = Math.floor((sw - side) / 2);
    const sy = Math.floor((sh - side) / 2);
    const outSide = Math.min(side, maxSide);
    const canvas = document.createElement("canvas");
    canvas.width = outSide;
    canvas.height = outSide;
    const ctx = canvas.getContext("2d");
    if (!ctx) {
      return { blob: file, contentType: fallbackType };
    }
    ctx.drawImage(img, sx, sy, side, side, 0, 0, outSide, outSide);
    const cropped = await new Promise<Blob | null>((resolve) =>
      canvas.toBlob((b) => resolve(b), "image/jpeg", 0.9),
    );
    if (!cropped) {
      return { blob: file, contentType: fallbackType };
    }
    return { blob: cropped, contentType: "image/jpeg" };
  } catch {
    // Let the server validate invalid/corrupt files rather than crashing in the browser.
    return { blob: file, contentType: fallbackType };
  } finally {
    URL.revokeObjectURL(objectUrl);
  }
}

export interface PhotoUploaderProps {
  label?: string;
  purpose?: "actor_photo" | "exercise_image";
  squareCrop?: boolean;
  onUploaded: (imageId: string, url: string) => Promise<void>;
  onResetGoogle?: () => Promise<void>;
  resetting?: boolean;
}

export function PhotoUploader({
  label = "Choose photo",
  purpose = "actor_photo",
  squareCrop = true,
  onUploaded,
  onResetGoogle,
  resetting = false,
}: PhotoUploaderProps) {
  const inputId = useId();
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [previewUrl, setPreviewUrl] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  useEffect(() => {
    return () => {
      if (previewUrl) {
        URL.revokeObjectURL(previewUrl);
      }
    };
  }, [previewUrl]);

  const handleFileChange = (e: ChangeEvent<HTMLInputElement>) => {
    setError(null);
    setNotice(null);
    const file = e.target.files?.[0] ?? null;
    if (!file) {
      setSelectedFile(null);
      setPreviewUrl(null);
      return;
    }
    const ct = resolveImageContentType(file);
    if (!ct) {
      setSelectedFile(null);
      setPreviewUrl(null);
      setError("Please select a JPEG, PNG, or WebP image (SVG is not supported).");
      return;
    }
    if (file.size > MAX_IMAGE_BYTES) {
      setSelectedFile(null);
      setPreviewUrl(null);
      setError("Image is larger than 10 MB. Please choose a smaller file.");
      return;
    }
    setSelectedFile(file);
    if (typeof URL.createObjectURL === "function") {
      if (previewUrl) {
        URL.revokeObjectURL(previewUrl);
      }
      setPreviewUrl(URL.createObjectURL(file));
    }
  };

  const handleUpload = async () => {
    if (!selectedFile) {
      return;
    }
    const ct = resolveImageContentType(selectedFile);
    if (!ct) {
      setError("Please select a JPEG, PNG, or WebP image.");
      return;
    }
    setUploading(true);
    setError(null);
    setNotice(null);
    try {
      const prepared = squareCrop
        ? await cropToSquare(selectedFile, ct, purpose === "exercise_image" ? 800 : 1024)
        : { blob: selectedFile, contentType: ct };
      const done = await uploadAndCompleteImage(prepared.blob, prepared.contentType, purpose);
      await onUploaded(done.id, done.url);
      setSelectedFile(null);
      if (previewUrl) {
        URL.revokeObjectURL(previewUrl);
        setPreviewUrl(null);
      }
      setNotice("Photo updated.");
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.userMessage);
      } else {
        setError(err instanceof Error ? err.message : "Could not upload photo.");
      }
    } finally {
      setUploading(false);
    }
  };

  const handleReset = async () => {
    if (!onResetGoogle) {
      return;
    }
    setError(null);
    setNotice(null);
    try {
      await onResetGoogle();
      setNotice("Reverted to Google photo.");
    } catch (err) {
      setError(err instanceof ApiError ? err.userMessage : "Could not reset photo.");
    }
  };

  return (
    <div className={styles.wrap}>
      <div className={ui.field}>
        <label className={ui.label} htmlFor={inputId}>
          {label}
        </label>
        <input
          id={inputId}
          type="file"
          accept="image/jpeg,image/png,image/webp"
          className={ui.input}
          onChange={handleFileChange}
        />
      </div>

      {previewUrl && (
        <div className={styles.previewRow}>
          <img src={previewUrl} alt="Square crop preview" className={styles.previewImg} />
          <p className={ui.muted} style={{ margin: 0 }}>
            Preview (center-cropped to square on upload)
          </p>
        </div>
      )}

      <div className={ui.row}>
        <button
          type="button"
          className={ui.primaryButton}
          disabled={!selectedFile || uploading}
          onClick={() => void handleUpload()}
        >
          {uploading ? "Uploading…" : "Upload photo"}
        </button>
        {onResetGoogle && (
          <button
            type="button"
            className={ui.secondaryButton}
            disabled={uploading || resetting}
            onClick={() => void handleReset()}
          >
            {resetting ? "Resetting…" : "Use my Google photo"}
          </button>
        )}
      </div>

      {error && (
        <p className={ui.errorText} role="alert">
          {error}
        </p>
      )}
      {notice && (
        <p className={ui.bannerSuccess} role="status">
          {notice}
        </p>
      )}
    </div>
  );
}
