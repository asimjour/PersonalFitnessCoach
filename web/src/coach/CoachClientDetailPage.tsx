import { useState } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { useLinkQuery } from "../api/queries/links";
import { useAuth } from "../auth/AuthProvider";
import { Avatar } from "../components/Avatar";
import { ChatThread } from "../components/ChatThread";
import { ClientBriefCard } from "../components/ClientBriefCard";
import { ErrorView } from "../components/ErrorView";
import { HistoryList } from "../components/HistoryList";
import { ProfileEditor } from "../components/ProfileEditor";
import { ProgressView } from "../components/ProgressView";
import { CoachClientVideosTab } from "./CoachClientVideosTab";
import { CoachMeetingsTab } from "./CoachMeetingsTab";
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
  const canManageProposals =
    me?.actor.kind === "human" && me.actor.id === link.coach.id && link.status === "active";

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <div>
          <Link to="/coach/clients" className={ui.muted}>
            ← Back to Clients
          </Link>
          <div className={ui.row} style={{ marginTop: "var(--space-1)" }}>
            <Avatar
              id={link.client.id}
              name={link.client.display_name}
              photoUrl={link.client.photo_url}
              size="lg"
            />
            <h1 className={ui.pageTitle}>{link.client.display_name}</h1>
          </div>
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

      {tab === "queue" && (
        <CoachQueueTab
          linkId={link.id}
          unit={unit}
          timezone={timezone}
          canManageProposals={canManageProposals}
          clientConsent={link.client.ai_planning_consent}
        />
      )}
      {tab === "history" && <HistoryList linkId={link.id} unit={unit} timezone={timezone} />}
      {tab === "progress" && <ProgressView linkId={link.id} unit={unit} />}
      {tab === "profile" && (
        <div className={ui.stack}>
          <ClientBriefCard linkId={link.id} />
          <ProfileEditor
            linkId={link.id}
            allowSummary={true}
            showVersions={true}
            timezone={timezone}
          />
        </div>
      )}
      {tab === "videos" && <CoachClientVideosTab linkId={link.id} timezone={timezone} />}
      {tab === "chat" && <ChatThread linkId={link.id} viewerRole="coach" timezone={timezone} />}
      {tab === "meetings" && <CoachMeetingsTab linkId={link.id} timezone={timezone} />}
    </div>
  );
}
