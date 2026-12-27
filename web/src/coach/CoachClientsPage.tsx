import { Link } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { useClientsQuery } from "../api/queries/clients";
import { Avatar } from "../components/Avatar";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { formatDateTime } from "../lib/format";
import ui from "../styles/ui.module.css";

export function CoachClientsPage() {
  const { me } = useAuth();
  const clientsQuery = useClientsQuery();

  return (
    <div className={ui.stack}>
      <h1 className={ui.pageTitle}>Clients</h1>

      {clientsQuery.isLoading ? (
        <p className={ui.muted} aria-busy="true">
          Loading clients…
        </p>
      ) : clientsQuery.error ? (
        <ErrorView
          error={clientsQuery.error}
          title="Could not load clients"
          onRetry={() => void clientsQuery.refetch()}
        />
      ) : !clientsQuery.data || clientsQuery.data.items.length === 0 ? (
        <Empty
          title="No active clients yet"
          description="Share an invitation link or enable Accepting clients in your Profile so members can pick you."
        />
      ) : (
        <div className={ui.tableWrap}>
          <table className={ui.table}>
            <thead>
              <tr>
                <th>Client</th>
                <th>Coach</th>
                <th>Last active</th>
                <th>Queue (visible / hidden)</th>
                <th>Last check-in</th>
                <th>Flags</th>
              </tr>
            </thead>
            <tbody>
              {clientsQuery.data.items.map((item) => (
                <tr key={item.link_id}>
                  <td>
                    <div className={ui.row}>
                      <Avatar
                        id={item.client.id}
                        name={item.client.display_name}
                        photoUrl={item.client.photo_url}
                        size="sm"
                      />
                      <div>
                        <Link to={`/coach/clients/${item.link_id}`}>
                          <strong>{item.client.display_name}</strong>
                        </Link>
                        <div className={ui.muted}>{item.client.email}</div>
                      </div>
                    </div>
                  </td>
                  <td>
                    {item.coach.kind === "agent"
                      ? `${item.coach.display_name} (AI coach)`
                      : item.coach.display_name}
                  </td>
                  <td>
                    {item.last_active_at
                      ? formatDateTime(item.last_active_at, me?.actor.timezone)
                      : "Never"}
                  </td>
                  <td>
                    {item.visible_count} / {item.hidden_count}
                  </td>
                  <td>
                    {item.last_check_in ? (
                      <div className={ui.stackSm}>
                        <span>
                          Effort {item.last_check_in.effort}/10 · Feeling{" "}
                          {item.last_check_in.feeling}/5
                        </span>
                        {item.last_check_in.pain && (
                          <span className={`${ui.badge} ${ui.badgeDanger}`}>
                            Pain: {item.last_check_in.pain_areas.join(", ")}
                          </span>
                        )}
                      </div>
                    ) : (
                      <span className={ui.muted}>None</span>
                    )}
                  </td>
                  <td>
                    <div className={ui.row}>
                      {item.low_queue && (
                        <span className={`${ui.badge} ${ui.badgeWarning}`}>Low queue</span>
                      )}
                      {item.inactive && (
                        <span className={`${ui.badge} ${ui.badgeDanger}`}>Inactive</span>
                      )}
                      {item.profile_incomplete && (
                        <span className={`${ui.badge} ${ui.badgeWarning}`}>Profile incomplete</span>
                      )}
                      {!item.low_queue && !item.inactive && !item.profile_incomplete && (
                        <span className={`${ui.badge} ${ui.badgeSuccess}`}>On track</span>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
