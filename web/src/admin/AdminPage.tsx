import { useAuth } from "../auth/AuthProvider";
import styles from "./AdminPage.module.css";

export function AdminPage() {
  const { me, signOut } = useAuth();

  return (
    <main className={styles.page}>
      <div className={styles.card}>
        <header className={styles.header}>
          <div>
            <h1 className={styles.title}>Admin CLI</h1>
            <p className={styles.subtitle}>
              Signed in as {me?.actor.display_name || me?.actor.email}. Manage coaches and AI agents
              with the <code>spotter</code> CLI:
            </p>
          </div>
          <button type="button" className={styles.signOutButton} onClick={() => void signOut()}>
            Sign out
          </button>
        </header>

        <pre className={styles.codeBlock}>
          {`# List accounts
spotter admin actors

# Promote a human user to coach or admin
spotter admin set-role <email> coach

# Create an AI coach or assistant agent
spotter admin create-agent --name "Max" --role coach

# Assign a human supervisor to an AI coach
spotter admin set-supervisor <ai-coach-id> <supervisor-id>

# Link an assistant agent to a human coach
spotter admin link-assistant <assistant-id> <coach-id>`}
        </pre>
      </div>
    </main>
  );
}
