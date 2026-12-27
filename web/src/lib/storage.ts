/**
 * Browser storage helpers.
 *
 * Rules:
 * - localStorage holds ONLY in-progress workout drafts (W-M1) and "last seen" timestamps (W-E3).
 * - Auth tokens are NEVER stored in localStorage.
 * - Dev-mode tokens live in sessionStorage (W-A2) so two tabs/windows can be two different actors.
 */

const DEV_TOKEN_KEY = "spotter:dev-token";
const LAST_SEEN_PREFIX = "spotter:last-seen:";
const WORKOUT_DRAFT_PREFIX = "spotter:workout-draft:";

export function getDevToken(): string | null {
  try {
    return window.sessionStorage.getItem(DEV_TOKEN_KEY);
  } catch {
    return null;
  }
}

export function setDevToken(token: string): void {
  window.sessionStorage.setItem(DEV_TOKEN_KEY, token);
}

export function clearDevToken(): void {
  try {
    window.sessionStorage.removeItem(DEV_TOKEN_KEY);
  } catch {
    // ignore storage errors
  }
}

export function getLastSeen(scope: string): string | null {
  try {
    return window.localStorage.getItem(`${LAST_SEEN_PREFIX}${scope}`);
  } catch {
    return null;
  }
}

export function setLastSeen(scope: string, isoTimestamp: string): void {
  try {
    window.localStorage.setItem(`${LAST_SEEN_PREFIX}${scope}`, isoTimestamp);
  } catch {
    // ignore quota/storage errors
  }
}

export function getWorkoutDraft<T>(sessionId: string): T | null {
  try {
    const raw = window.localStorage.getItem(`${WORKOUT_DRAFT_PREFIX}${sessionId}`);
    return raw ? (JSON.parse(raw) as T) : null;
  } catch {
    return null;
  }
}

export function setWorkoutDraft<T>(sessionId: string, value: T): void {
  try {
    window.localStorage.setItem(`${WORKOUT_DRAFT_PREFIX}${sessionId}`, JSON.stringify(value));
  } catch {
    // ignore quota/storage errors
  }
}

export function clearWorkoutDraft(sessionId: string): void {
  try {
    window.localStorage.removeItem(`${WORKOUT_DRAFT_PREFIX}${sessionId}`);
  } catch {
    // ignore storage errors
  }
}

export function markSessionUpdatedByCoach(sessionId: string, occurredAtIso: string): void {
  setLastSeen(`session-updated:${sessionId}`, occurredAtIso);
}

export function markSessionOpenedByMember(sessionId: string, openedAtIso: string): void {
  setLastSeen(`session-opened:${sessionId}`, openedAtIso);
}

export function isSessionUpdatedByCoach(sessionId: string): boolean {
  const updated = getLastSeen(`session-updated:${sessionId}`);
  if (!updated) {
    return false;
  }
  const opened = getLastSeen(`session-opened:${sessionId}`);
  if (!opened) {
    return true;
  }
  return new Date(updated).getTime() > new Date(opened).getTime();
}

/**
 * Removes all Spotter "last seen" (W-E3) and workout-draft (W-M1) keys from localStorage
 * on sign-out (W-A6), leaving any unrelated keys untouched.
 */
export function clearAppLocalStorage(): void {
  try {
    const keysToRemove: string[] = [];
    for (let i = 0; i < window.localStorage.length; i += 1) {
      const key = window.localStorage.key(i);
      if (key && (key.startsWith(LAST_SEEN_PREFIX) || key.startsWith(WORKOUT_DRAFT_PREFIX))) {
        keysToRemove.push(key);
      }
    }
    for (const key of keysToRemove) {
      window.localStorage.removeItem(key);
    }
  } catch {
    // ignore storage errors
  }
}
