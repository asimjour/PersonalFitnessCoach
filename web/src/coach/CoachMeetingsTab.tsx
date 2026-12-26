import { useState } from "react";
import { useMeetingsQuery, useUpdateMeetingMutation, type Meeting } from "../api/queries/meetings";
import { useServerTimeQuery } from "../api/queries/time";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { formatDateInputValue, formatDateTime, zonedDateTimeToISO } from "../lib/format";
import ui from "../styles/ui.module.css";

const MEET_URL_PREFIX = "https://meet.google.com/";

interface CoachMeetingsTabProps {
  linkId: string;
  timezone: string;
}

interface ScheduleDraft {
  date: string;
  time: string;
  meetUrl: string;
  validationError: string | null;
}

export function CoachMeetingsTab({ linkId, timezone }: CoachMeetingsTabProps) {
  const meetingsQuery = useMeetingsQuery(linkId);
  const timeQuery = useServerTimeQuery();
  const updateMeeting = useUpdateMeetingMutation(linkId);

  const [scheduleDrafts, setScheduleDrafts] = useState<Record<string, ScheduleDraft>>({});
  const [declineNotes, setDeclineNotes] = useState<Record<string, string>>({});
  const [actionError, setActionError] = useState<unknown>(null);

  const defaultTomorrowDate = () => {
    const base = timeQuery.data?.now ? new Date(timeQuery.data.now) : new Date();
    const tomorrow = new Date(base.getTime() + 24 * 60 * 60 * 1000);
    return formatDateInputValue(tomorrow, timezone);
  };

  const getScheduleDraft = (meeting: Meeting): ScheduleDraft => {
    const existing = scheduleDrafts[meeting.id];
    if (existing) {
      return existing;
    }
    return {
      date: defaultTomorrowDate(),
      time: "18:00",
      meetUrl: meeting.meet_url ?? "",
      validationError: null,
    };
  };

  const patchScheduleDraft = (meeting: Meeting, patch: Partial<ScheduleDraft>) => {
    const current = getScheduleDraft(meeting);
    setScheduleDrafts((prev) => ({
      ...prev,
      [meeting.id]: { ...current, ...patch },
    }));
  };

  const handleSchedule = async (meeting: Meeting, event: React.FormEvent) => {
    event.preventDefault();
    setActionError(null);
    const draft = getScheduleDraft(meeting);
    const trimmedUrl = draft.meetUrl.trim();
    if (!trimmedUrl.startsWith(MEET_URL_PREFIX) || trimmedUrl.length <= MEET_URL_PREFIX.length) {
      patchScheduleDraft(meeting, {
        validationError: "Meet link must start with https://meet.google.com/",
      });
      return;
    }
    let scheduledAtIso: string;
    try {
      scheduledAtIso = zonedDateTimeToISO(draft.date, draft.time, timezone);
    } catch (err) {
      patchScheduleDraft(meeting, {
        validationError: err instanceof Error ? err.message : "Invalid date or time.",
      });
      return;
    }
    patchScheduleDraft(meeting, { validationError: null });
    try {
      await updateMeeting.mutateAsync({
        meetingId: meeting.id,
        body: {
          action: "schedule",
          scheduled_at: scheduledAtIso,
          meet_url: trimmedUrl,
        },
      });
    } catch (err) {
      setActionError(err);
    }
  };

  const handleDecline = async (meeting: Meeting, event: React.FormEvent) => {
    event.preventDefault();
    setActionError(null);
    const note = (declineNotes[meeting.id] ?? "").trim();
    if (!note) {
      return;
    }
    try {
      await updateMeeting.mutateAsync({
        meetingId: meeting.id,
        body: {
          action: "decline",
          note,
        },
      });
    } catch (err) {
      setActionError(err);
    }
  };

  const handleCancel = async (meeting: Meeting) => {
    setActionError(null);
    try {
      await updateMeeting.mutateAsync({
        meetingId: meeting.id,
        body: {
          action: "cancel",
        },
      });
    } catch (err) {
      setActionError(err);
    }
  };

  if (meetingsQuery.isLoading) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading meetings…
      </p>
    );
  }
  if (meetingsQuery.error) {
    return (
      <ErrorView
        error={meetingsQuery.error}
        title="Could not load meetings"
        onRetry={() => void meetingsQuery.refetch()}
      />
    );
  }

  const items = meetingsQuery.data?.items ?? [];
  if (items.length === 0) {
    return (
      <Empty
        title="No meeting requests"
        description="When this client requests a meeting, you can schedule or decline it here."
      />
    );
  }

  return (
    <div className={ui.stack}>
      {actionError ? <ErrorView error={actionError} title="Could not update meeting" /> : null}
      {items.map((meeting) => {
        const draft = getScheduleDraft(meeting);
        const declineNote = declineNotes[meeting.id] ?? "";
        const canManage = meeting.status === "requested" || meeting.status === "scheduled";

        return (
          <article key={meeting.id} className={ui.card}>
            <div className={ui.rowBetween}>
              <div>
                <strong>{meeting.note || "Meeting request"}</strong>
                <p className={ui.muted}>
                  Requested {formatDateTime(meeting.created_at, timezone)}
                  {meeting.preferred_times ? ` · Preferred: ${meeting.preferred_times}` : ""}
                </p>
              </div>
              <span
                className={`${ui.badge} ${
                  meeting.status === "scheduled"
                    ? ui.badgeSuccess
                    : meeting.status === "requested"
                      ? ui.badgeWarning
                      : ""
                }`}
              >
                {meeting.status}
              </span>
            </div>

            {meeting.status === "scheduled" && meeting.scheduled_at && (
              <div className={ui.row}>
                <span>Scheduled for {formatDateTime(meeting.scheduled_at, timezone)}</span>
                {meeting.meet_url && (
                  <a
                    href={meeting.meet_url}
                    target="_blank"
                    rel="noopener noreferrer"
                    className={ui.secondaryButton}
                  >
                    Join
                  </a>
                )}
              </div>
            )}

            {canManage && (
              <div className={ui.stack}>
                <form
                  className={ui.stackSm}
                  aria-label="Schedule meeting"
                  onSubmit={(e) => void handleSchedule(meeting, e)}
                >
                  <div className={ui.grid2}>
                    <div className={ui.field}>
                      <label className={ui.label} htmlFor={`mtg-date-${meeting.id}`}>
                        Date ({timezone})
                      </label>
                      <input
                        id={`mtg-date-${meeting.id}`}
                        type="date"
                        className={ui.input}
                        value={draft.date}
                        onChange={(e) =>
                          patchScheduleDraft(meeting, {
                            date: e.target.value,
                            validationError: null,
                          })
                        }
                        required
                      />
                    </div>
                    <div className={ui.field}>
                      <label className={ui.label} htmlFor={`mtg-time-${meeting.id}`}>
                        Time ({timezone})
                      </label>
                      <input
                        id={`mtg-time-${meeting.id}`}
                        type="time"
                        className={ui.input}
                        value={draft.time}
                        onChange={(e) =>
                          patchScheduleDraft(meeting, {
                            time: e.target.value,
                            validationError: null,
                          })
                        }
                        required
                      />
                    </div>
                  </div>
                  <div className={ui.field}>
                    <label className={ui.label} htmlFor={`mtg-url-${meeting.id}`}>
                      Google Meet link
                    </label>
                    <input
                      id={`mtg-url-${meeting.id}`}
                      type="url"
                      className={ui.input}
                      value={draft.meetUrl}
                      onChange={(e) =>
                        patchScheduleDraft(meeting, {
                          meetUrl: e.target.value,
                          validationError: null,
                        })
                      }
                      placeholder="https://meet.google.com/abc-defg-hij"
                      required
                    />
                  </div>
                  {draft.validationError && (
                    <div className={ui.bannerWarning} role="alert">
                      {draft.validationError}
                    </div>
                  )}
                  <div className={ui.row}>
                    <button
                      type="submit"
                      className={ui.primaryButton}
                      disabled={updateMeeting.isPending}
                    >
                      {meeting.status === "scheduled" ? "Reschedule" : "Schedule meeting"}
                    </button>
                    <button
                      type="button"
                      className={ui.dangerButton}
                      disabled={updateMeeting.isPending}
                      onClick={() => void handleCancel(meeting)}
                    >
                      Cancel meeting
                    </button>
                  </div>
                </form>

                {meeting.status === "requested" && (
                  <form
                    className={ui.stackSm}
                    aria-label="Decline meeting"
                    onSubmit={(e) => void handleDecline(meeting, e)}
                  >
                    <div className={ui.field}>
                      <label className={ui.label} htmlFor={`mtg-decline-${meeting.id}`}>
                        Decline note
                      </label>
                      <input
                        id={`mtg-decline-${meeting.id}`}
                        type="text"
                        className={ui.input}
                        value={declineNote}
                        onChange={(e) =>
                          setDeclineNotes((prev) => ({
                            ...prev,
                            [meeting.id]: e.target.value,
                          }))
                        }
                        placeholder="Explain why this time doesn't work…"
                      />
                    </div>
                    <div className={ui.row}>
                      <button
                        type="submit"
                        className={ui.secondaryButton}
                        disabled={updateMeeting.isPending || declineNote.trim().length === 0}
                      >
                        Decline
                      </button>
                    </div>
                  </form>
                )}
              </div>
            )}
          </article>
        );
      })}
    </div>
  );
}
