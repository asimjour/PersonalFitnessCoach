import { Link } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { Empty } from "../components/Empty";
import { HistoryList } from "../components/HistoryList";
import ui from "../styles/ui.module.css";

export function MemberHistoryPage() {
  const { me } = useAuth();

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <h1 className={ui.pageTitle}>History</h1>
        {me?.link && (
          <Link to="/app/progress" className={ui.secondaryButton}>
            View progress
          </Link>
        )}
      </div>

      {!me?.link ? (
        <Empty
          title="No active coaching link"
          description="Pick a coach first to start logging workouts and viewing history."
        />
      ) : (
        <HistoryList
          linkId={me.link.id}
          unit={me.actor.unit_pref}
          timezone={me.actor.timezone}
          allowCheckInLink={true}
        />
      )}
    </div>
  );
}
