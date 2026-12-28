import { describe, expect, it } from "vitest";
import {
  ALL_EVENT_TYPES,
  EVENT_INVALIDATION_MAP,
  queryKeysForEvent,
  type SpotterEvent,
} from "./events";

function makeEvent(type: string, overrides: Partial<SpotterEvent> = {}): SpotterEvent {
  return {
    id: 42,
    type,
    occurred_at: "2026-05-10T12:00:00Z",
    link_id: "11111111-1111-4111-8111-111111111111",
    actor: { id: "22222222-2222-4222-8222-222222222222", kind: "human" },
    subject: { type: "session", id: "33333333-3333-4333-8333-333333333333" },
    payload: { thread_id: "44444444-4444-4444-8444-444444444444" },
    ...overrides,
  };
}

describe("EVENT_INVALIDATION_MAP (W-E2)", () => {
  it("contains all 29 event types from docs/spec/06-events.md §6.4", () => {
    expect(ALL_EVENT_TYPES).toHaveLength(29);
    expect(Object.keys(EVENT_INVALIDATION_MAP).sort()).toEqual([...ALL_EVENT_TYPES].sort());
  });

  it.each(ALL_EVENT_TYPES)("invalidates at least one query key for %s", (eventType) => {
    const keys = queryKeysForEvent(makeEvent(eventType));
    expect(keys.length).toBeGreaterThan(0);
    for (const key of keys) {
      expect(Array.isArray(key)).toBe(true);
      expect(key.length).toBeGreaterThan(0);
    }
  });

  it("maps specific key areas accurately", () => {
    const linkId = "11111111-1111-4111-8111-111111111111";

    expect(queryKeysForEvent(makeEvent("message.posted"))).toContainEqual([
      "links",
      linkId,
      "messages",
    ]);
    expect(queryKeysForEvent(makeEvent("session.revealed"))).toContainEqual(["me", "sessions"]);
    expect(queryKeysForEvent(makeEvent("video_comment.posted"))).toContainEqual([
      "video-threads",
      "44444444-4444-4444-8444-444444444444",
    ]);
    expect(queryKeysForEvent(makeEvent("draft.created"))).toContainEqual(["drafts"]);
    expect(queryKeysForEvent(makeEvent("escalation.opened"))).toContainEqual(["escalations"]);
    expect(queryKeysForEvent(makeEvent("escalation.opened"))).toContainEqual(["briefing"]);
    expect(queryKeysForEvent(makeEvent("proposal.created"))).toContainEqual([
      "links",
      linkId,
      "sessions",
    ]);
    expect(queryKeysForEvent(makeEvent("proposal.accepted"))).toContainEqual(["me", "sessions"]);
  });

  it("returns empty list for unknown future event types", () => {
    expect(queryKeysForEvent(makeEvent("future.unknown"))).toEqual([]);
  });
});
