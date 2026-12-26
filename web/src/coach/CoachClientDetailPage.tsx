import { useState } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { useLinkQuery } from "../api/queries/links";
import { useAuth } from "../auth/AuthProvider";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { HistoryList } from "../components/HistoryList";
import { ProfileEditor } from "../components/ProfileEditor";
import { ProgressView } from "../components/ProgressView";
import { CoachQueueTab } from "./CoachQueueTab";
import ui from "../styles/ui.module.css";

const CLIENT_TABS = [
  "queue",
  "history",
  "progress",
  "profile",
  "videos",
  "chat",
  "meetings",
] as const;

type ClientTab = (typeof CLIENT_TABS)[number];

export function CoachClientDetailPage() {
  const { linkId = "" } = useParams<{ linkId: string }>();
  const [searchParams, setSearchParams] = useSearchParams();
  const { me } = useAuth();
  const linkQuery = useLinkQuery(linkId);

  const requestedTab = searchParams.get("tab") as ClientTab | null;
  const [tab, setTab] = useState<ClientTab>(
    requestedTab && CLIENT_TABS.includes(requestedTab) ? requestedTab : "queue",
  );

  const selectTab = (next: ClientTab) => {
    setTab(next);
    setSearchParams({ tab: next }, { replace: true });
  };

  const unit = me?.actor.unit_pref ?? "kg";
  const timezone = me?.actor.timezone ?? "UTC";

  if (linkQuery.isLoading) {
    return (
      <p className={ui.muted} aria-busy="true">
        Loading client…
      </p>
    );
  }
  if (linkQuery.error) {
    return (
      <ErrorView
        error={linkQuery.error}
        title="Could not load client"
        onRetry={() => void linkQuery.refetch()}
      />
    );
  }
  const link = linkQuery.data;
  if (!link) {
    return null;
  }

  const isSupervised = link.coach.kind === "agent" && me?.actor.id !== link.coach.id;

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <div>
          <Link to="/coach/clients" className={ui.muted}>
            ← Back to Clients
          </Link>
          <h1 className={ui.pageTitle}>{link.client.display_name}</h1>
          {isSupervised && (
            <p className={ui.bannerSuccess} style={{ marginTop: "var(--space-2)" }}>
              Coached by {link.coach.display_name} (AI coach), you supervise
            </p>
          )}
        </div>
        <span className={ui.badge}>{link.status}</span>
      </div>

      <nav aria-label="Client sections" className={ui.row}>
        {CLIENT_TABS.map((t) => (
          <button
            key={t}
            type="button"
            className={tab === t ? ui.primaryButton : ui.secondaryButton}
            aria-current={tab === t ? "page" : undefined}
            onClick={() => selectTab(t)}
          >
            {t[0]?.toUpperCase()}
            {t.slice(1)}
          </button>
        ))}
      </nav>

      {tab === "queue" && <CoachQueueTab linkId={link.id} unit={unit} timezone={timezone} />}
      {tab === "history" && <HistoryList linkId={link.id} unit={unit} timezone={timezone} />}
      {tab === "progress" && <ProgressView linkId={link.id} unit={unit} />}
      {tab === "profile" && (
        <ProfileEditor
          linkId={link.id}
          allowSummary={true}
          showVersions={true}
          timezone={timezone}
        />
      )}
      {tab === "videos" && (
        <Empty
          title="Videos"
          description="Client form-check video threads will appear here in W3."
        />
      )}
      {tab === "chat" && (
        <Empty title="Chat" description="Conversation messages will appear here in W4." />
      )}
      {tab === "meetings" && (
        <Empty
          title="Meetings"
          description="Meeting requests and scheduling will appear here in W4."
        />
      )}
    </div>
  );
}
