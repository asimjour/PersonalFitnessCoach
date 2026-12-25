import type { components } from "../api/schema.d.ts";
import styles from "./ProvenanceBadge.module.css";

export type Provenance = components["schemas"]["Provenance"];

interface ProvenanceBadgeProps {
  provenance: Provenance;
  className?: string;
}

/**
 * Displays the server-provided provenance.label verbatim and an "AI" badge
 * when provenance.ai_involved is true (W-6). Never constructs labels in the browser.
 */
export function ProvenanceBadge({ provenance, className }: ProvenanceBadgeProps) {
  return (
    <span className={className ? `${styles.badge} ${className}` : styles.badge}>
      {provenance.ai_involved && (
        <span className={styles.aiTag} aria-label="AI involved">
          AI
        </span>
      )}
      <span className={styles.label}>{provenance.label}</span>
    </span>
  );
}
