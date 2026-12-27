import { useEffect, useState } from "react";
import styles from "./Avatar.module.css";

// High-contrast (>= 4.5:1 with white text) deterministic palette derived from actor id.
const AVATAR_PALETTE = [
  "#1d4ed8", // blue-700
  "#0f766e", // teal-700
  "#4338ca", // indigo-700
  "#6d28d9", // violet-700
  "#b45309", // amber-700
  "#be123c", // rose-700
  "#047857", // emerald-700
  "#334155", // slate-700
];

function colorForId(id: string): string {
  let hash = 0;
  for (let i = 0; i < id.length; i += 1) {
    hash = (hash * 31 + id.charCodeAt(i)) | 0;
  }
  const idx = Math.abs(hash) % AVATAR_PALETTE.length;
  return AVATAR_PALETTE[idx] ?? AVATAR_PALETTE[0]!;
}

function initialsForName(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) {
    return "?";
  }
  if (parts.length === 1) {
    return parts[0]!.slice(0, 2).toUpperCase();
  }
  return `${parts[0]![0] ?? ""}${parts[parts.length - 1]![0] ?? ""}`.toUpperCase();
}

export interface AvatarProps {
  id: string;
  name: string;
  photoUrl?: string | null;
  size?: "sm" | "md" | "lg" | "xl";
}

export function Avatar({ id, name, photoUrl, size = "md" }: AvatarProps) {
  const [imgError, setImgError] = useState(false);

  useEffect(() => {
    setImgError(false);
  }, [photoUrl]);

  const trimmedUrl = photoUrl?.trim() ?? "";
  const showImage = trimmedUrl.length > 0 && !imgError;

  return (
    <span
      className={`${styles.avatar} ${styles[size]}`}
      style={showImage ? undefined : { backgroundColor: colorForId(id || name) }}
      aria-hidden={showImage ? undefined : "true"}
    >
      {showImage ? (
        <img
          src={trimmedUrl}
          alt={`${name} photo`}
          className={styles.img}
          onError={() => setImgError(true)}
        />
      ) : (
        initialsForName(name)
      )}
    </span>
  );
}
