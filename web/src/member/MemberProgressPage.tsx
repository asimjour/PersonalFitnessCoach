import { Link } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { Empty } from "../components/Empty";
import { ProgressView } from "../components/ProgressView";
import ui from "../styles/ui.module.css";

export function MemberProgressPage() {
  const { me } = useAuth();

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <h1 className={ui.pageTitle}>Progress</h1>
        <Link to="/app/history" className={ui.secondaryButton}>
          Back to History
        </Link>
      </div>

      {!me?.link ? (
        <Empty
          title="No active coaching link"
          description="Pick a coach and log workouts to track your strength progress."
        />
      ) : (
        <ProgressView linkId={me.link.id} unit={me.actor.unit_pref} />
      )}
    </div>
  );
}
