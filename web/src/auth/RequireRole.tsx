import type { ReactNode } from "react";
import { Navigate, useLocation } from "react-router-dom";
import type { Actor } from "../api/queries/me";
import { ErrorView } from "../components/ErrorView";
import { homePathForRole, useAuth } from "./AuthProvider";

interface RequireRoleProps {
  role: Actor["role"];
  children: ReactNode;
}

export function RequireRole({ role, children }: RequireRoleProps) {
  const { isReady, isSignedIn, me, meLoading, meError, refetchMe, signOut } = useAuth();
  const location = useLocation();

  if (!isReady || meLoading) {
    return (
      <main style={{ padding: "2rem", textAlign: "center" }} aria-busy="true">
        <p>Loading your account…</p>
      </main>
    );
  }

  if (!isSignedIn) {
    return <Navigate to="/signin" replace state={{ from: location.pathname + location.search }} />;
  }

  if (meError) {
    return (
      <main style={{ padding: "2rem", maxWidth: "480px", margin: "0 auto" }}>
        <ErrorView error={meError} title="Could not load your account" onRetry={refetchMe} />
        <p style={{ marginTop: "1rem" }}>
          <button type="button" onClick={() => void signOut()}>
            Sign out
          </button>
        </p>
      </main>
    );
  }

  if (!me) {
    return <Navigate to="/signin" replace />;
  }

  if (me.actor.role !== role) {
    const target = homePathForRole(me.actor.role);
    return <Navigate to={target} replace />;
  }

  return <>{children}</>;
}
