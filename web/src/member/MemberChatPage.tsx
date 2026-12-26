import { useState } from "react";
import { Link } from "react-router-dom";
import { useRequestMeetingMutation } from "../api/queries/meetings";
import { useAuth } from "../auth/AuthProvider";
import { ChatThread } from "../components/ChatThread";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import ui from "../styles/ui.module.css";

export function MemberChatPage() {
  const { me } = useAuth();
  const link = me?.link;
  const timezone = me?.actor.timezone ?? "UTC";

  const [showMeetingForm, setShowMeetingForm] = useState(false);
  const [note, setNote] = useState("");
  const [preferredTimes, setPreferredTimes] = useState("");
  const [requestSaved, setRequestSaved] = useState(false);

  const requestMeeting = useRequestMeetingMutation(link?.id ?? "");

  if (!link) {
    return (
      <div className={ui.stack}>
        <h1 className={ui.pageTitle}>Chat</h1>
        <Empty
          title="No active coach yet"
          description="Pick a coach first to message them or request a meeting."
          action={
            <Link to="/app/coaches" className={ui.primaryButton}>
              Choose a coach
            </Link>
          }
        />
      </div>
    );
  }

  const handleRequestMeeting = async (event: React.FormEvent) => {
    event.preventDefault();
    setRequestSaved(false);
    await requestMeeting.mutateAsync({
      note: note.trim() || undefined,
      preferred_times: preferredTimes.trim() || undefined,
    });
    setNote("");
    setPreferredTimes("");
    setShowMeetingForm(false);
    setRequestSaved(true);
  };

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <div>
          <h1 className={ui.pageTitle}>Chat</h1>
          <p className={ui.muted}>Conversation with {link.coach.display_name}</p>
        </div>
        <button
          type="button"
          className={ui.secondaryButton}
          onClick={() => {
            setShowMeetingForm((prev) => !prev);
            setRequestSaved(false);
          }}
        >
          {showMeetingForm ? "Cancel meeting request" : "Request a meeting"}
        </button>
      </div>

      {requestSaved && (
        <p className={ui.bannerSuccess} role="status">
          Meeting request sent. Your coach will schedule a time and share a Google Meet link.
        </p>
      )}

      {showMeetingForm && (
        <form
          className={ui.card}
          aria-label="Request a meeting"
          onSubmit={(e) => void handleRequestMeeting(e)}
        >
          <h2 className={ui.sectionTitle}>Request a meeting</h2>
          <div className={ui.field}>
            <label className={ui.label} htmlFor="meeting-request-note">
              What would you like to discuss?
            </label>
            <textarea
              id="meeting-request-note"
              className={ui.textarea}
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="e.g. Review next month's training block"
            />
          </div>
          <div className={ui.field}>
            <label className={ui.label} htmlFor="meeting-preferred-times">
              Preferred times
            </label>
            <input
              id="meeting-preferred-times"
              type="text"
              className={ui.input}
              value={preferredTimes}
              onChange={(e) => setPreferredTimes(e.target.value)}
              placeholder="e.g. Tomorrow evening after 6pm"
            />
          </div>
          {requestMeeting.error ? (
            <ErrorView error={requestMeeting.error} title="Could not request meeting" />
          ) : null}
          <div className={ui.row}>
            <button type="submit" className={ui.primaryButton} disabled={requestMeeting.isPending}>
              {requestMeeting.isPending ? "Sending request…" : "Send meeting request"}
            </button>
          </div>
        </form>
      )}

      <ChatThread linkId={link.id} viewerRole="member" timezone={timezone} />
    </div>
  );
}
