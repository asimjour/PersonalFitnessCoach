import { useEffect, useRef } from "react";
import { useQueryClient, type QueryKey } from "@tanstack/react-query";
import { appConfig } from "../config";
import { markSessionUpdatedByCoach } from "../lib/storage";
import { apiClient, unwrapApiResponse } from "./client";
import type { components } from "./schema.d.ts";

export type SpotterEvent = components["schemas"]["Event"];

/** All 29 event types defined in docs/spec/06-events.md §6.4. */
export const ALL_EVENT_TYPES = [
  "link.started",
  "link.ended",
  "session.created",
  "session.updated",
  "session.deleted",
  "sessions.reordered",
  "session.revealed",
  "session.completed",
  "session.skipped",
  "checkin.submitted",
  "profile.updated",
  "video.ready",
  "video_thread.opened",
  "video_comment.posted",
  "video_thread.updated",
  "message.posted",
  "meeting.requested",
  "meeting.updated",
  "draft.created",
  "draft.decided",
  "escalation.opened",
  "escalation.updated",
  "queue.low",
  "client.inactive",
  "briefing.ready",
  "proposal.created",
  "proposal.regenerated",
  "proposal.discarded",
  "proposal.accepted",
] as const;

export type KnownEventType = (typeof ALL_EVENT_TYPES)[number];

type EventKeyMapper = (event: SpotterEvent) => QueryKey[];

function linkKey(linkId: string | null | undefined, area: string): QueryKey {
  return linkId ? ["links", linkId, area] : ["links", area];
}

function payloadString(event: SpotterEvent, key: string): string | null {
  const val = event.payload?.[key];
  return typeof val === "string" && val.length > 0 ? val : null;
}

/**
 * Single event-to-query invalidation map (W-E2).
 * Covers every event type in docs/spec/06-events.md §6.4.
 */
export const EVENT_INVALIDATION_MAP: Record<KnownEventType, EventKeyMapper> = {
  "link.started": () => [["me"], ["clients"], ["coaches"], ["briefing"]],
  "link.ended": () => [["me"], ["clients"], ["coaches"], ["briefing"]],
  "session.created": (e) => [
    ["me", "sessions"],
    linkKey(e.link_id, "sessions"),
    ["clients"],
    ["briefing"],
  ],
  "session.updated": (e) => {
    const keys: QueryKey[] = [["me", "sessions"], linkKey(e.link_id, "sessions")];
    if (e.subject.id) {
      keys.push(["sessions", e.subject.id]);
    }
    return keys;
  },
  "session.deleted": (e) => {
    const keys: QueryKey[] = [
      ["me", "sessions"],
      linkKey(e.link_id, "sessions"),
      ["clients"],
      ["briefing"],
    ];
    if (e.subject.id) {
      keys.push(["sessions", e.subject.id]);
    }
    return keys;
  },
  "sessions.reordered": (e) => [["me", "sessions"], linkKey(e.link_id, "sessions")],
  "session.revealed": (e) => [["me", "sessions"], linkKey(e.link_id, "sessions"), ["clients"]],
  "session.completed": (e) => [
    ["me", "sessions"],
    linkKey(e.link_id, "sessions"),
    linkKey(e.link_id, "history"),
    linkKey(e.link_id, "progress"),
    ["clients"],
    ["briefing"],
  ],
  "session.skipped": (e) => [
    ["me", "sessions"],
    linkKey(e.link_id, "sessions"),
    linkKey(e.link_id, "history"),
    ["clients"],
    ["briefing"],
  ],
  "checkin.submitted": (e) => [linkKey(e.link_id, "history"), ["clients"], ["briefing"]],
  "profile.updated": (e) => [linkKey(e.link_id, "profile"), ["me"]],
  "video.ready": (e) => [linkKey(e.link_id, "video-threads"), ["video-threads"]],
  "video_thread.opened": (e) => [
    linkKey(e.link_id, "video-threads"),
    ["video-threads"],
    linkKey(e.link_id, "messages"),
    ["briefing"],
  ],
  "video_comment.posted": (e) => {
    const threadId = payloadString(e, "thread_id");
    const keys: QueryKey[] = [linkKey(e.link_id, "video-threads"), ["video-threads"], ["briefing"]];
    if (threadId) {
      keys.unshift(["video-threads", threadId]);
    }
    return keys;
  },
  "video_thread.updated": (e) => {
    const keys: QueryKey[] = [linkKey(e.link_id, "video-threads"), ["video-threads"], ["briefing"]];
    if (e.subject.id) {
      keys.unshift(["video-threads", e.subject.id]);
    }
    return keys;
  },
  "message.posted": (e) => [linkKey(e.link_id, "messages"), ["briefing"]],
  "meeting.requested": (e) => [
    linkKey(e.link_id, "meetings"),
    linkKey(e.link_id, "messages"),
    ["briefing"],
  ],
  "meeting.updated": (e) => [
    linkKey(e.link_id, "meetings"),
    linkKey(e.link_id, "messages"),
    ["briefing"],
  ],
  "draft.created": () => [["drafts"], ["briefing"]],
  "draft.decided": (e) => {
    const keys: QueryKey[] = [["drafts"], ["briefing"]];
    if (e.link_id) {
      keys.push(
        ["me", "sessions"],
        linkKey(e.link_id, "sessions"),
        linkKey(e.link_id, "profile"),
        linkKey(e.link_id, "messages"),
        linkKey(e.link_id, "video-threads"),
      );
    }
    return keys;
  },
  "escalation.opened": (e) => [["escalations"], ["briefing"], linkKey(e.link_id, "messages")],
  "escalation.updated": () => [["escalations"], ["briefing"]],
  "queue.low": () => [["briefing"], ["clients"]],
  "client.inactive": () => [["briefing"], ["clients"]],
  "briefing.ready": () => [["briefing"]],
  "proposal.created": (e) => [linkKey(e.link_id, "sessions")],
  "proposal.regenerated": (e) => {
    const keys: QueryKey[] = [linkKey(e.link_id, "sessions")];
    if (e.subject.id) {
      keys.push(["sessions", e.subject.id]);
    }
    return keys;
  },
  "proposal.discarded": (e) => {
    const keys: QueryKey[] = [linkKey(e.link_id, "sessions")];
    if (e.subject.id) {
      keys.push(["sessions", e.subject.id]);
    }
    return keys;
  },
  "proposal.accepted": (e) => [
    ["me", "sessions"],
    linkKey(e.link_id, "sessions"),
    ["clients"],
    ["briefing"],
  ],
};

export function queryKeysForEvent(event: SpotterEvent): QueryKey[] {
  const mapper = EVENT_INVALIDATION_MAP[event.type as KnownEventType];
  if (!mapper) {
    return [];
  }
  return mapper(event);
}

export const POLL_INTERVAL_VISIBLE_MS = 10_000;
export const POLL_INTERVAL_HIDDEN_MS = 60_000;

declare global {
  interface Window {
    __spotterPollNow?: () => Promise<number>;
  }
}

/**
 * One event-feed poller per signed-in tab (W-E1, W-E2, WT-2).
 * Starts at the current head via GET /v1/events/cursor so history is never replayed.
 */
export function useEventPoller(enabled: boolean): void {
  const queryClient = useQueryClient();
  const cursorRef = useRef<string | null>(null);
  const inFlightRef = useRef(false);

  useEffect(() => {
    if (!enabled) {
      cursorRef.current = null;
      return;
    }

    let cancelled = false;
    let timerId: number | undefined;

    const ensureCursor = async (): Promise<string> => {
      if (cursorRef.current !== null) {
        return cursorRef.current;
      }
      const res = unwrapApiResponse(await apiClient.GET("/v1/events/cursor"));
      cursorRef.current = res.cursor;
      return res.cursor;
    };

    const pollOnce = async (): Promise<number> => {
      if (cancelled || inFlightRef.current) {
        return 0;
      }
      inFlightRef.current = true;
      try {
        const cursor = await ensureCursor();
        const query = cursor ? { after: cursor } : {};
        const feed = unwrapApiResponse(
          await apiClient.GET("/v1/events", {
            params: { query },
          }),
        );
        if (cancelled) {
          return 0;
        }
        cursorRef.current = feed.next_cursor;

        if (feed.events.length > 0) {
          const seen = new Set<string>();
          const invalidations: Promise<void>[] = [];
          for (const ev of feed.events) {
            if (
              ev.type === "session.updated" &&
              ev.subject.id &&
              ev.payload?.visible_to_client === true
            ) {
              markSessionUpdatedByCoach(ev.subject.id, ev.occurred_at);
            }
            for (const key of queryKeysForEvent(ev)) {
              const sig = JSON.stringify(key);
              if (!seen.has(sig)) {
                seen.add(sig);
                invalidations.push(queryClient.invalidateQueries({ queryKey: key }));
              }
            }
          }
          await Promise.all(invalidations);
        }
        return feed.events.length;
      } catch {
        // Polling errors are transient; the next interval retries cleanly.
        return 0;
      } finally {
        inFlightRef.current = false;
      }
    };

    const nextInterval = () =>
      document.visibilityState === "hidden" ? POLL_INTERVAL_HIDDEN_MS : POLL_INTERVAL_VISIBLE_MS;

    const scheduleNext = () => {
      if (cancelled) {
        return;
      }
      if (timerId !== undefined) {
        window.clearTimeout(timerId);
      }
      timerId = window.setTimeout(() => {
        void pollOnce().finally(() => {
          scheduleNext();
        });
      }, nextInterval());
    };

    const handleVisibilityChange = () => {
      scheduleNext();
    };

    if (appConfig.enableTestHooks) {
      window.__spotterPollNow = pollOnce;
    }

    document.addEventListener("visibilitychange", handleVisibilityChange);

    // Initialize the head cursor once, then begin periodic polling.
    void ensureCursor()
      .catch(() => {
        // Will retry on next tick.
      })
      .finally(() => {
        scheduleNext();
      });

    return () => {
      cancelled = true;
      if (timerId !== undefined) {
        window.clearTimeout(timerId);
      }
      document.removeEventListener("visibilitychange", handleVisibilityChange);
      if (appConfig.enableTestHooks && window.__spotterPollNow === pollOnce) {
        delete window.__spotterPollNow;
      }
    };
  }, [enabled, queryClient]);
}
