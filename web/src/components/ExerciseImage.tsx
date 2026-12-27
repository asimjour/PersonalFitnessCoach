import { useEffect, useState } from "react";
import ui from "../styles/ui.module.css";
import styles from "./ExerciseImage.module.css";

const KNOWN_PICTOGRAMS = new Set([
  "quads",
  "glutes",
  "posterior_chain",
  "hamstrings",
  "chest",
  "shoulders",
  "triceps",
  "back",
  "rear_delts",
  "biceps",
  "calves",
  "core",
  "conditioning",
]);

export function pictogramUrlFor(muscleGroup?: string): string {
  const key = (muscleGroup ?? "").trim().toLowerCase();
  if (KNOWN_PICTOGRAMS.has(key)) {
    return `/exercise-pictograms/${key}.svg`;
  }
  return "/exercise-pictograms/default.svg";
}

export interface ExerciseImageProps {
  name: string;
  muscleGroup?: string;
  imageUrl?: string;
  imageAuthor?: string;
  imageLicense?: string;
  imageLicenseUrl?: string;
  imageSourceUrl?: string;
  size?: "sm" | "md" | "lg";
  interactive?: boolean;
}

export function ExerciseImage({
  name,
  muscleGroup,
  imageUrl,
  imageAuthor,
  imageLicense,
  imageLicenseUrl,
  imageSourceUrl,
  size = "md",
  interactive = true,
}: ExerciseImageProps) {
  const [open, setOpen] = useState(false);
  const [imgFailed, setImgFailed] = useState(false);

  useEffect(() => {
    setImgFailed(false);
  }, [imageUrl]);

  useEffect(() => {
    if (!open) {
      return;
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpen(false);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open]);

  const trimmedUrl = (imageUrl ?? "").trim();
  const usePhoto = trimmedUrl.length > 0 && !imgFailed;
  const src = usePhoto ? trimmedUrl : pictogramUrlFor(muscleGroup);
  const hasCredit = Boolean(usePhoto && imageAuthor && imageLicense);

  const imgEl = (
    <img
      src={src}
      alt={usePhoto ? `${name} exercise illustration` : `${name} muscle group pictogram`}
      className={styles.thumbImg}
      loading="lazy"
      onError={() => {
        if (usePhoto) {
          setImgFailed(true);
        }
      }}
    />
  );

  if (!interactive) {
    return <span className={`${styles.thumbButton} ${styles[size]}`}>{imgEl}</span>;
  }

  return (
    <>
      <button
        type="button"
        className={`${styles.thumbButton} ${styles[size]}`}
        aria-label={`View ${name} image`}
        onClick={() => setOpen(true)}
      >
        {imgEl}
      </button>

      {open && (
        <div
          className={styles.backdrop}
          role="dialog"
          aria-modal="true"
          aria-label={`${name} image preview`}
          onClick={(e) => {
            if (e.target === e.currentTarget) {
              setOpen(false);
            }
          }}
        >
          <div className={styles.modal}>
            <div className={styles.modalHeader}>
              <h2 className={styles.modalTitle}>{name}</h2>
              <button type="button" className={ui.secondaryButton} onClick={() => setOpen(false)}>
                Close
              </button>
            </div>

            <div className={styles.fullImageWrap}>
              <img
                src={src}
                alt={usePhoto ? `${name} full illustration` : `${name} pictogram`}
                className={styles.fullImage}
              />
            </div>

            {hasCredit ? (
              <p className={styles.creditLine}>
                Photo: {imageAuthor},{" "}
                {imageLicenseUrl ? (
                  <a href={imageLicenseUrl} target="_blank" rel="noreferrer">
                    {imageLicense}
                  </a>
                ) : (
                  imageLicense
                )}
                {imageSourceUrl ? (
                  <>
                    , via{" "}
                    <a href={imageSourceUrl} target="_blank" rel="noreferrer">
                      wger
                    </a>
                  </>
                ) : null}
              </p>
            ) : usePhoto ? (
              <p className={styles.creditLine}>Custom exercise photo uploaded by coach.</p>
            ) : (
              <p className={styles.creditLine}>
                Spotter original {muscleGroup ? `${muscleGroup.replace(/_/g, " ")} ` : ""}
                pictogram.
              </p>
            )}
          </div>
        </div>
      )}
    </>
  );
}
