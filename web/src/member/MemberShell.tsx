import { NavLink, Outlet } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { Empty } from "../components/Empty";
import styles from "./MemberShell.module.css";

interface MemberTab {
  to: string;
  label: string;
  end?: boolean;
}

const MEMBER_TABS: MemberTab[] = [
  { to: "/app", label: "Today", end: true },
  { to: "/app/history", label: "History" },
  { to: "/app/videos", label: "Videos" },
  { to: "/app/chat", label: "Chat" },
  { to: "/app/me", label: "Me" },
];

export function MemberShell() {
  const { me, signOut } = useAuth();

  return (
    <div className={styles.shell}>
      <header className={styles.header}>
        <span className={styles.brand}>Spotter 24/7</span>
        <div className={styles.userControls}>
          <span className={styles.userName}>{me?.actor.display_name || me?.actor.email}</span>
          <button type="button" className={styles.signOutButton} onClick={() => void signOut()}>
            Sign out
          </button>
        </div>
      </header>

      <main className={styles.main}>
        <Outlet />
      </main>

      <nav className={styles.tabBar} aria-label="Member navigation">
        {MEMBER_TABS.map((tab) => (
          <NavLink
            key={tab.to}
            to={tab.to}
            end={tab.end}
            className={({ isActive }) =>
              isActive ? `${styles.tabLink} ${styles.tabLinkActive}` : styles.tabLink
            }
          >
            {tab.label}
          </NavLink>
        ))}
      </nav>
    </div>
  );
}

export function MemberPlaceholderScreen({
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
