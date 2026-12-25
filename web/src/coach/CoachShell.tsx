import { NavLink, Outlet } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { Empty } from "../components/Empty";
import styles from "./CoachShell.module.css";

interface CoachNavItem {
  to: string;
  label: string;
  end?: boolean;
}

const COACH_NAV_ITEMS: CoachNavItem[] = [
  { to: "/coach", label: "Today", end: true },
  { to: "/coach/clients", label: "Clients" },
  { to: "/coach/videos", label: "Videos" },
  { to: "/coach/drafts", label: "Drafts" },
  { to: "/coach/escalations", label: "Escalations" },
  { to: "/coach/exercises", label: "Exercises" },
  { to: "/coach/profile", label: "Profile" },
  { to: "/coach/invitations", label: "Invitations" },
];

export function CoachShell() {
  const { me, signOut } = useAuth();

  return (
    <div className={styles.shell}>
      <aside className={styles.sidebar}>
        <div className={styles.brandBlock}>
          <span className={styles.brand}>Spotter 24/7</span>
          <span className={styles.roleTag}>Coach Desk</span>
        </div>

        <nav aria-label="Coach navigation">
          <ul className={styles.navList}>
            {COACH_NAV_ITEMS.map((item) => (
              <li key={item.to}>
                <NavLink
                  to={item.to}
                  end={item.end}
                  className={({ isActive }) =>
                    isActive ? `${styles.navLink} ${styles.navLinkActive}` : styles.navLink
                  }
                >
                  {item.label}
                </NavLink>
              </li>
            ))}
          </ul>
        </nav>

        <div className={styles.footer}>
          <span className={styles.userName}>{me?.actor.display_name || me?.actor.email}</span>
          <button type="button" className={styles.signOutButton} onClick={() => void signOut()}>
            Sign out
          </button>
        </div>
      </aside>

      <main className={styles.main}>
        <Outlet />
      </main>
    </div>
  );
}

export function CoachPlaceholderScreen({
  title,
  description,
}: {
  title: string;
  description: string;
}) {
  return (
    <div>
      <h1 className={styles.pageTitle}>{title}</h1>
      <Empty title={title} description={description} />
    </div>
  );
}
