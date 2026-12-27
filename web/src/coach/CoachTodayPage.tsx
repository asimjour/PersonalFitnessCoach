import { useMemo } from "react";
import { Link } from "react-router-dom";
import { useBriefingQuery, type BriefingItem } from "../api/queries/briefing";
import { useClientsQuery } from "../api/queries/clients";
import { useAuth } from "../auth/AuthProvider";
import { Avatar } from "../components/Avatar";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { formatDateTime } from "../lib/format";
import ui from "../styles/ui.module.css";

const KIND_LABELS: Record<BriefingItem["kind"], { label: string; badgeClass?: string }> = {
  escalation: { label: "Escalation", badgeClass: ui.badgeDanger },
  pain_checkin: { label: "Pain / alert check-in", badgeClass: ui.badgeDanger },
  waiting_video_thread: { label: "Waiting video", badgeClass: ui.badgeWarning },
  waiting_message: { label: "Waiting message", badgeClass: ui.badgeWarning },
  pending_draft: { label: "Pending draft", badgeClass: ui.badgeAi },
  low_queue: { label: "Low queue", badgeClass: ui.badgeWarning },
  inactive_client: { label: "Inactive client", badgeClass: "" },
};

function targetPathForItem(item: BriefingItem): { to: string; cta: string } {
  switch (item.kind) {
    case "escalation":
      return { to: "/coach/escalations", cta: "Open escalations" };
    case "pain_checkin":
      return { to: `/coach/clients/${item.link_id}?tab=history`, cta: "View check-in" };
    case "waiting_video_thread":
      return { to: `/coach/videos/${item.subject_id}`, cta: "Review video" };
    case "waiting_message":
      return { to: `/coach/clients/${item.link_id}?tab=chat`, cta: "Open chat" };
    case "pending_draft":
      return { to: "/coach/drafts", cta: "Review draft" };
    case "low_queue":
      return { to: `/coach/clients/${item.link_id}?tab=queue`, cta: "Add sessions" };
    case "inactive_client":
      return { to: `/coach/clients/${item.link_id}?tab=chat`, cta: "Message client" };
  }
}

export function CoachTodayPage() {
  const { me } = useAuth();
  const timezone = me?.actor.timezone ?? "UTC";
  const briefingQuery = useBriefingQuery();
  const clientsQuery = useClientsQuery();

  const clientByLinkId = useMemo(() => {
    const map = new Map<string, { id: string; photoUrl: string }>();
    for (const c of clientsQuery.data?.items ?? []) {
      map.set(c.link_id, { id: c.client.id, photoUrl: c.client.photo_url });
    }
    return map;
  }, [clientsQuery.data]);

  const items = briefingQuery.data?.items ?? [];
  const eventCounts = Object.entries(briefingQuery.data?.event_counts ?? {});

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <div>
          <h1 className={ui.pageTitle}>Today</h1>
          <p className={ui.muted}>
            Prioritized daily coaching briefing (escalations, pain alerts, videos, messages, drafts,
            low queues, inactive clients).
          </p>
        </div>
        <button
          type="button"
          className={ui.secondaryButton}
          onClick={() => void briefingQuery.refetch()}
        >
          Refresh
        </button>
      </div>

      {briefingQuery.isLoading && (
        <p className={ui.muted} aria-busy="true">
          Loading daily briefing…
        </p>
      )}
      {briefingQuery.error && (
        <ErrorView
          error={briefingQuery.error}
          title="Could not load daily briefing"
          onRetry={() => void briefingQuery.refetch()}
        />
      )}

      {briefingQuery.data && items.length === 0 && (
        <Empty
          title="All caught up"
          description="No escalations, waiting threads, pending drafts, or alerts need your attention right now."
          action={
            <Link to="/coach/clients" className={ui.primaryButton}>
              View clients
            </Link>
          }
        />
      )}

      {items.length > 0 && (
        <ol
          className={ui.stack}
          aria-label="Briefing items"
          style={{ listStyle: "none", padding: 0, margin: 0 }}
        >
          {items.map((item, idx) => {
            const meta = KIND_LABELS[item.kind];
            const target = targetPathForItem(item);
            return (
              <li key={`${item.kind}-${item.subject_id}-${idx}`}>
                <article className={ui.card} data-briefing-kind={item.kind}>
                  <div className={ui.rowBetween}>
                    <div className={ui.row}>
                      <Avatar
                        id={clientByLinkId.get(item.link_id)?.id ?? item.link_id}
                        name={item.client_name || "Client"}
                        photoUrl={clientByLinkId.get(item.link_id)?.photoUrl}
                        size="sm"
                      />
                      <span className={`${ui.badge} ${meta.badgeClass}`}>{meta.label}</span>
                      <strong>{item.client_name || "Client"}</strong>
                    </div>
                    <span className={ui.muted}>{formatDateTime(item.occurred_at, timezone)}</span>
                  </div>
                  <p style={{ margin: 0 }}>{item.summary}</p>
                  <div className={ui.row}>
                    <Link to={target.to} className={ui.secondaryButton}>
                      {target.cta}
                    </Link>
                  </div>
                </article>
              </li>
            );
          })}
        </ol>
      )}

      {eventCounts.length > 0 && (
        <section className={ui.card}>
          <h2 className={ui.sectionTitle}>Activity summary</h2>
          <div className={ui.row}>
            {eventCounts.map(([eventType, count]) => (
              <span key={eventType} className={ui.badge}>
                {eventType}: {count}
              </span>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
