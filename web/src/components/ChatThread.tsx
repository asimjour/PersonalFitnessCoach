import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { useMessagesQuery, usePostMessageMutation } from "../api/queries/chat";
import { linksKeys } from "../api/queries/links";
import { useMeetingsQuery, type Meeting } from "../api/queries/meetings";
import type { components } from "../api/schema.d.ts";
import { useAuth } from "../auth/AuthProvider";
import { formatDateTime } from "../lib/format";
import { newClientId } from "../lib/ids";
import { getLastSeen, setLastSeen } from "../lib/storage";
import { Avatar } from "./Avatar";
import { Empty } from "./Empty";
import { ErrorView } from "./ErrorView";
import { ProvenanceBadge } from "./ProvenanceBadge";
import styles from "./ChatThread.module.css";
import ui from "../styles/ui.module.css";

interface ChatThreadProps {
  linkId: string;
  viewerRole: "member" | "coach";
  timezone?: string;
}

export function ChatThread({ linkId, viewerRole, timezone = "UTC" }: ChatThreadProps) {
  const { me } = useAuth();
  const queryClient = useQueryClient();
  const messagesQuery = useMessagesQuery(linkId);
  const meetingsQuery = useMeetingsQuery(linkId);
  const postMessage = usePostMessageMutation(linkId);

  const cachedLink = queryClient.getQueryData<components["schemas"]["Link"]>(
    linksKeys.detail(linkId),
  );
  const photoByActorId = useMemo(() => {
    const map = new Map<string, string>();
    if (me?.actor) {
      map.set(me.actor.id, me.actor.photo_url);
    }
    if (me?.link) {
      map.set(me.link.coach.id, me.link.coach.photo_url);
      map.set(me.link.client.id, me.link.client.photo_url);
    }
    if (cachedLink) {
      map.set(cachedLink.coach.id, cachedLink.coach.photo_url);
      map.set(cachedLink.client.id, cachedLink.client.photo_url);
    }
    return map;
  }, [me, cachedLink]);

  const [body, setBody] = useState("");
  const [pendingId, setPendingId] = useState<string>(() => newClientId());
  const [sendError, setSendError] = useState<unknown>(null);

  const seenKey = `chat:${linkId}`;
  // Capture last-seen baseline on mount (W-E3 display state only, never a server read receipt).
  // Messages from the other party newer than this baseline display a "New" dot until the viewer replies or leaves.
  const [seenBaseline, setSeenBaseline] = useState<string | null>(() => getLastSeen(seenKey));
  const initializedRef = useRef(false);
  const latestTimestampRef = useRef<string | null>(null);

  const chronological = useMemo(() => {
    const items = messagesQuery.data?.items ?? [];
    return [...items].reverse();
  }, [messagesQuery.data]);

  const meetingsById = useMemo(() => {
    const map = new Map<string, Meeting>();
    for (const m of meetingsQuery.data?.items ?? []) {
      map.set(m.id, m);
    }
    return map;
  }, [meetingsQuery.data]);

  useEffect(() => {
    if (!messagesQuery.data) {
      return;
    }
    const newest = chronological[chronological.length - 1]?.created_at ?? null;
    if (newest) {
      latestTimestampRef.current = newest;
    }
    if (!initializedRef.current) {
      initializedRef.current = true;
      if (seenBaseline === null) {
        // First time opening this chat: establish baseline at the newest already-loaded message (or epoch if empty).
        const baseline = newest ?? "1970-01-01T00:00:00.000Z";
        setSeenBaseline(baseline);
        setLastSeen(seenKey, baseline);
      }
    }
  }, [chronological, messagesQuery.data, seenBaseline, seenKey]);

  // Persist latest seen timestamp when leaving the chat view.
  useEffect(() => {
    return () => {
      if (latestTimestampRef.current) {
        setLastSeen(seenKey, latestTimestampRef.current);
      }
    };
  }, [seenKey]);

  const submitMessage = async () => {
    const trimmed = body.trim();
    if (!trimmed) {
      return;
    }
    setSendError(null);
    try {
      const created = await postMessage.mutateAsync({
        id: pendingId,
        body: trimmed,
      });
      setBody("");
      setPendingId(newClientId());
      if ("created_at" in created && created.created_at) {
        setSeenBaseline(created.created_at);
        setLastSeen(seenKey, created.created_at);
      }
    } catch (err) {
      // Keep pendingId intact so retrying sends the exact same client id (W-M2, R-I1).
      setSendError(err);
    }
  };

  const handleSubmit = (event: React.FormEvent) => {
    event.preventDefault();
    void submitMessage();
  };

  if (messagesQuery.isLoading) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading messages…
      </p>
    );
  }
  if (messagesQuery.error) {
    return (
      <ErrorView
        error={messagesQuery.error}
        title="Could not load conversation"
        onRetry={() => void messagesQuery.refetch()}
      />
    );
  }

  const myActorId = me?.actor.id;
  const baselineMs = seenBaseline ? new Date(seenBaseline).getTime() : Number.POSITIVE_INFINITY;

  return (
    <div className={ui.stack}>
      {chronological.length === 0 ? (
        <Empty
          title="No messages yet"
          description={
            viewerRole === "member"
              ? "Send a message to your coach to get started."
              : "Send a message to your client to start the conversation."
          }
        />
      ) : (
        <div className={styles.thread} aria-label="Conversation messages">
          {chronological.map((msg) => {
            const isOwn = Boolean(myActorId && msg.provenance.author?.id === myActorId);
            const isSystem = msg.kind === "system";
            const isPointer = msg.kind === "video_thread" || msg.kind === "meeting";
            const isNew =
              !isOwn &&
              Number.isFinite(baselineMs) &&
              new Date(msg.created_at).getTime() > baselineMs;

            const cardClass = isSystem
              ? `${styles.message} ${styles.messageSystem}`
              : isPointer
                ? `${styles.message} ${styles.messagePointer}`
                : isOwn
                  ? `${styles.message} ${styles.messageOwn}`
                  : styles.message;

            const linkedMeeting =
              msg.kind === "meeting" && msg.ref_id ? meetingsById.get(msg.ref_id) : undefined;
            const videoPath =
              msg.kind === "video_thread" && msg.ref_id
                ? viewerRole === "member"
                  ? `/app/videos/${msg.ref_id}`
                  : `/coach/videos/${msg.ref_id}`
                : null;

            return (
              <article key={msg.id} className={cardClass}>
                <div className={ui.rowBetween}>
                  <div className={ui.row}>
                    {msg.provenance.author && (
                      <Avatar
                        id={msg.provenance.author.id}
                        name={msg.provenance.author.display_name}
                        photoUrl={photoByActorId.get(msg.provenance.author.id)}
                        size="sm"
                      />
                    )}
                    <ProvenanceBadge provenance={msg.provenance} />
                    {isNew && (
                      <span className={styles.newDot} aria-label="New message">
                        New
                      </span>
                    )}
                  </div>
                  <span className={ui.muted}>{formatDateTime(msg.created_at, timezone)}</span>
                </div>

                <p style={{ margin: 0, whiteSpace: "pre-wrap" }}>{msg.body}</p>

                {videoPath && (
                  <div className={ui.row}>
                    <Link to={videoPath} className={ui.secondaryButton}>
                      Open video thread
                    </Link>
                  </div>
                )}

                {msg.kind === "meeting" && linkedMeeting && (
                  <div className={ui.stackSm}>
                    <div className={ui.row}>
                      <span
                        className={`${ui.badge} ${
                          linkedMeeting.status === "scheduled"
                            ? ui.badgeSuccess
                            : linkedMeeting.status === "requested"
                              ? ui.badgeWarning
                              : ""
                        }`}
                      >
                        Meeting: {linkedMeeting.status}
                      </span>
                      {linkedMeeting.scheduled_at && (
                        <span className={ui.muted}>
                          {formatDateTime(linkedMeeting.scheduled_at, timezone)}
                        </span>
                      )}
                    </div>
                    {linkedMeeting.preferred_times && linkedMeeting.status === "requested" && (
                      <p className={ui.muted}>Preferred times: {linkedMeeting.preferred_times}</p>
                    )}
                    {linkedMeeting.status === "scheduled" && linkedMeeting.meet_url && (
                      <div className={ui.row}>
                        <a
                          href={linkedMeeting.meet_url}
                          target="_blank"
                          rel="noopener noreferrer"
                          className={ui.primaryButton}
                        >
                          Join
                        </a>
                        <span className={ui.mono}>{linkedMeeting.meet_url}</span>
                      </div>
                    )}
                  </div>
                )}
              </article>
            );
          })}
        </div>
      )}

      <form className={`${ui.card} ${styles.composer}`} onSubmit={handleSubmit}>
        <div className={ui.field}>
          <label className={ui.label} htmlFor={`chat-message-${linkId}`}>
            Message
          </label>
          <textarea
            id={`chat-message-${linkId}`}
            className={ui.textarea}
            value={body}
            onChange={(e) => setBody(e.target.value)}
            placeholder={viewerRole === "member" ? "Write to your coach…" : "Write to your client…"}
            disabled={postMessage.isPending}
          />
        </div>
        {sendError ? (
          <ErrorView
            error={sendError}
            title="Message not sent"
            onRetry={() => void submitMessage()}
          />
        ) : null}
        <div className={ui.row}>
          <button
            type="submit"
            className={ui.primaryButton}
            disabled={postMessage.isPending || body.trim().length === 0}
          >
            {postMessage.isPending ? "Sending…" : "Send"}
          </button>
        </div>
      </form>
    </div>
  );
}
