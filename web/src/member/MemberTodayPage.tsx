import { useAuth } from "../auth/AuthProvider";
import { Empty } from "../components/Empty";
import { ChooseCoachPage } from "./ChooseCoachPage";
import ui from "../styles/ui.module.css";

export function MemberTodayPage() {
  const { me } = useAuth();

  if (!me?.link) {
    return <ChooseCoachPage />;
  }

  const coach = me.link.coach;

  return (
    <div className={ui.stack}>
      <div className={ui.rowBetween}>
        <h1 className={ui.pageTitle}>Today</h1>
        <span className={ui.muted}>
          Coach: <strong>{coach.display_name}</strong>
          {coach.kind === "agent" ? " (AI coach)" : ""}
        </span>
      </div>

      <Empty
        title="Your coach is preparing your sessions"
        description="Your upcoming workouts will appear here as soon as your coach adds them to your queue."
      />
    </div>
  );
}
