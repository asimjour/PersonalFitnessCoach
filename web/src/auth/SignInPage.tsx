import { useState, type FormEvent } from "react";
import { Navigate, useLocation } from "react-router-dom";
import { ErrorView } from "../components/ErrorView";
import { homePathForRole, useAuth } from "./AuthProvider";
import styles from "./SignInPage.module.css";

interface DemoActorPreset {
  label: string;
  roleHint: string;
  uid: string;
  email: string;
  displayName: string;
}

/** Matches the actors seeded by `spotter seed-demo` (W-A2). */
const DEMO_ACTORS: DemoActorPreset[] = [
  {
    label: "Maya",
    roleHint: "Member",
    uid: "demo-maya",
    email: "maya@example.com",
    displayName: "Maya",
  },
  {
    label: "Liam",
    roleHint: "Member",
    uid: "demo-liam",
    email: "liam@example.com",
    displayName: "Liam",
  },
  {
    label: "Sara",
    roleHint: "Coach",
    uid: "coach-sara",
    email: "sara@example.com",
    displayName: "Sara",
  },
  {
    label: "Omid",
    roleHint: "Coach",
    uid: "coach-omid",
    email: "omid@example.com",
    displayName: "Omid",
  },
  {
    label: "Amir",
    roleHint: "Admin",
    uid: "admin-amir",
    email: "admin@example.com",
    displayName: "Amir",
  },
];

export function SignInPage() {
  const {
    authMode,
    isReady,
    isSignedIn,
    me,
    meLoading,
    meError,
    refetchMe,
    signInDev,
    signInGoogle,
    signInEmailPassword,
    signOut,
  } = useAuth();
  const location = useLocation();

  // Dev auth fields
  const [devUid, setDevUid] = useState("");
  const [devEmail, setDevEmail] = useState("");
  const [devName, setDevName] = useState("");

  // Firebase auth fields
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [createAccount, setCreateAccount] = useState(false);

  const [formError, setFormError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  if (!isReady || meLoading) {
    return (
      <main className={styles.page} aria-busy="true">
        <div className={styles.card}>
          <h1 className={styles.title}>Spotter 24/7</h1>
          <p className={styles.subtitle}>Checking your session…</p>
        </div>
      </main>
    );
  }

  if (isSignedIn && me) {
    const roleHome = homePathForRole(me.actor.role);
    const fromState = (location.state as { from?: string } | null)?.from;
    const canReturn =
      fromState &&
      ((me.actor.role === "client" && fromState.startsWith("/app")) ||
        (me.actor.role === "coach" && fromState.startsWith("/coach")) ||
        (me.actor.role === "admin" && fromState.startsWith("/admin")) ||
        fromState.startsWith("/invite/"));

    if (roleHome !== "/signin") {
      return <Navigate to={canReturn ? fromState : roleHome} replace />;
    }

    return (
      <main className={styles.page}>
        <div className={styles.card}>
          <h1 className={styles.title}>No web role assigned</h1>
          <p className={styles.subtitle}>
            This account ({me.actor.display_name || me.actor.email}) does not have a member, coach,
            or admin web role.
          </p>
          <button type="button" className={styles.secondaryButton} onClick={() => void signOut()}>
            Sign out
          </button>
        </div>
      </main>
    );
  }

  const handleDevSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    if (!devUid.trim() || !devEmail.trim()) {
      setFormError("Enter both a UID and an email address.");
      return;
    }
    signInDev(devUid, devEmail, devName);
  };

  const handleFirebaseEmailSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    if (!email.trim() || !password) {
      setFormError("Enter your email and password.");
      return;
    }
    setSubmitting(true);
    try {
      await signInEmailPassword(email.trim(), password, createAccount);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Sign-in failed.");
    } finally {
      setSubmitting(false);
    }
  };

  const handleGoogleSignIn = async () => {
    setFormError(null);
    setSubmitting(true);
    try {
      await signInGoogle();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Google sign-in failed.");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className={styles.page}>
      <div className={styles.card}>
        <header className={styles.header}>
          {authMode === "dev" && <span className={styles.modeBadge}>Local dev auth</span>}
          <h1 className={styles.title}>Sign in to Spotter 24/7</h1>
          <p className={styles.subtitle}>
            One sign-in for members and coaches. We will open the view for your role.
          </p>
        </header>

        {meError ? <ErrorView error={meError} title="Sign-in failed" onRetry={refetchMe} /> : null}
        {formError && (
          <p className={styles.errorText} role="alert">
            {formError}
          </p>
        )}

        {authMode === "dev" ? (
          <>
            <form className={styles.form} onSubmit={handleDevSubmit}>
              <div className={styles.field}>
                <label className={styles.label} htmlFor="dev-uid">
                  Dev UID
                </label>
                <input
                  id="dev-uid"
                  name="uid"
                  type="text"
                  autoComplete="off"
                  placeholder="e.g. dev-amir"
                  value={devUid}
                  onChange={(e) => setDevUid(e.target.value)}
                  className={styles.input}
                  required
                />
              </div>
              <div className={styles.field}>
                <label className={styles.label} htmlFor="dev-email">
                  Email
                </label>
                <input
                  id="dev-email"
                  name="email"
                  type="email"
                  autoComplete="off"
                  placeholder="e.g. amir@example.com"
                  value={devEmail}
                  onChange={(e) => setDevEmail(e.target.value)}
                  className={styles.input}
                  required
                />
              </div>
              <div className={styles.field}>
                <label className={styles.label} htmlFor="dev-name">
                  Display name (optional)
                </label>
                <input
                  id="dev-name"
                  name="displayName"
                  type="text"
                  autoComplete="off"
                  placeholder="e.g. Amir"
                  value={devName}
                  onChange={(e) => setDevName(e.target.value)}
                  className={styles.input}
                />
              </div>
              <button type="submit" className={styles.primaryButton}>
                Sign in
              </button>
            </form>

            <hr className={styles.divider} />

            <section aria-labelledby="demo-actors-heading">
              <h2 id="demo-actors-heading" className={styles.sectionHeading}>
                Quick sign-in (demo actors from spotter seed-demo)
              </h2>
              <div className={styles.quickGrid}>
                {DEMO_ACTORS.map((preset) => (
                  <button
                    key={preset.uid}
                    type="button"
                    className={styles.quickButton}
                    onClick={() => signInDev(preset.uid, preset.email, preset.displayName)}
                  >
                    <span>
                      <strong>{preset.label}</strong> ({preset.roleHint})
                    </span>
                    <span className={styles.quickMeta}>{preset.email}</span>
                  </button>
                ))}
              </div>
            </section>
          </>
        ) : (
          <>
            <button
              type="button"
              className={styles.secondaryButton}
              disabled={submitting}
              onClick={() => void handleGoogleSignIn()}
            >
              Continue with Google
            </button>

            <hr className={styles.divider} />

            <form className={styles.form} onSubmit={(e) => void handleFirebaseEmailSubmit(e)}>
              <div className={styles.field}>
                <label className={styles.label} htmlFor="fb-email">
                  Email
                </label>
                <input
                  id="fb-email"
                  name="email"
                  type="email"
                  autoComplete="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  className={styles.input}
                  required
                />
              </div>
              <div className={styles.field}>
                <label className={styles.label} htmlFor="fb-password">
                  Password
                </label>
                <input
                  id="fb-password"
                  name="password"
                  type="password"
                  autoComplete={createAccount ? "new-password" : "current-password"}
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  className={styles.input}
                  required
                />
              </div>
              <button type="submit" className={styles.primaryButton} disabled={submitting}>
                {createAccount ? "Create account" : "Sign in with email"}
              </button>
              <button
                type="button"
                className={styles.secondaryButton}
                disabled={submitting}
                onClick={() => setCreateAccount((v) => !v)}
              >
                {createAccount ? "Already have an account? Sign in" : "New here? Create account"}
              </button>
            </form>
          </>
        )}
      </div>
    </main>
  );
}
