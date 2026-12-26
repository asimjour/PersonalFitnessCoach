import { beforeEach, describe, expect, it } from "vitest";
import {
  clearAppLocalStorage,
  getLastSeen,
  getWorkoutDraft,
  setLastSeen,
  setWorkoutDraft,
} from "./storage";

describe("storage helpers (W-A6)", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("clearAppLocalStorage removes Spotter last-seen and workout-draft keys but preserves unrelated keys", () => {
    setLastSeen("chat:link-1", "2026-01-01T00:00:00Z");
    setLastSeen("session-updated:sess-1", "2026-01-01T00:00:00Z");
    setWorkoutDraft("sess-1", { id: "log-1", sets: [] });
    window.localStorage.setItem("other-app:pref", "keep-me");

    clearAppLocalStorage();

    expect(getLastSeen("chat:link-1")).toBeNull();
    expect(getLastSeen("session-updated:sess-1")).toBeNull();
    expect(getWorkoutDraft("sess-1")).toBeNull();
    expect(window.localStorage.getItem("other-app:pref")).toBe("keep-me");
  });
});
