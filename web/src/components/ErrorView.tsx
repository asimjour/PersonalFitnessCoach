import { ApiError } from "../api/client";
import styles from "./ErrorView.module.css";

interface ErrorViewProps {
  error: unknown;
  title?: string;
  onRetry?: () => void;
  onReload?: () => void;
}

export function ErrorView({ error, title = "Unable to load", onRetry, onReload }: ErrorViewProps) {
  const apiErr = error instanceof ApiError ? error : null;
  const message = apiErr
    ? apiErr.userMessage
    : error instanceof Error
      ? error.message
      : "Something went wrong. Please try again.";

  const showReload = Boolean(onReload && apiErr?.canReload);
  const showRetry = Boolean(onRetry && (!apiErr || apiErr.canRetry));
  const showRequestId = Boolean(apiErr?.requestId && (apiErr.status >= 500 || apiErr.status === 0));

  return (
    <div className={styles.container} role="alert">
      <p className={styles.title}>{title}</p>
      <p className={styles.message}>{message}</p>
      {showRequestId && <p className={styles.requestId}>Request ID: {apiErr?.requestId}</p>}
      {(showReload || showRetry) && (
        <div className={styles.actions}>
          {showReload && (
            <button type="button" className={styles.button} onClick={onReload}>
              Reload
            </button>
          )}
          {showRetry && (
            <button type="button" className={styles.button} onClick={onRetry}>
              Try again
            </button>
          )}
        </div>
      )}
    </div>
  );
}
