import { useNavigate, useParams } from "react-router-dom";
import { ApiError } from "../api/client";
import { useAcceptInvitationMutation, useInvitationDetailQuery } from "../api/queries/invitations";
import { homePathForRole, useAuth } from "../auth/AuthProvider";
import { Avatar } from "../components/Avatar";
import { ErrorView } from "../components/ErrorView";
import { formatDate } from "../lib/format";
import ui from "../styles/ui.module.css";

export function InvitePage() {
  const { token = "" } = useParams<{ token: string }>();
  const navigate = useNavigate();
  const { isReady, isSignedIn, me, meLoading } = useAuth();

  const detailQuery = useInvitationDetailQuery(token, Boolean(isReady && isSignedIn && me));
  const acceptMutation = useAcceptInvitationMutation();

  if (!isReady || meLoading) {
    return (
      <main style={{ maxWidth: "480px", margin: "2rem auto", padding: "1rem" }} aria-busy="true">
        <p>Loading invitation…</p>
      </main>
    );
  }

  if (!isSignedIn || !me) {
    return (
      <main style={{ maxWidth: "480px", margin: "2rem auto", padding: "1rem" }}>
        <section className={ui.card}>
          <h1 className={ui.pageTitle}>Coaching invitation</h1>
          <p className={ui.muted}>
            Sign in to view your coach&apos;s invitation and start training together.
          </p>
          <button
            type="button"
            className={ui.primaryButton}
            onClick={() => navigate("/signin", { state: { from: `/invite/${token}` } })}
          >
            Sign in to continue
          </button>
        </section>
      </main>
    );
  }

  if (me.actor.role !== "client") {
    return (
      <main style={{ maxWidth: "480px", margin: "2rem auto", padding: "1rem" }}>
        <section className={ui.card}>
          <h1 className={ui.pageTitle}>Coaching invitation</h1>
          <p className={ui.muted}>
            Invitations can only be accepted by member accounts. You are signed in as{" "}
            <strong>{me.actor.role}</strong>.
          </p>
          <button
            type="button"
            className={ui.secondaryButton}
            onClick={() => navigate(homePathForRole(me.actor.role))}
          >
            Go to my home
          </button>
        </section>
      </main>
    );
  }

  const handleAccept = async () => {
    const hadLink = Boolean(me.link);
    try {
      await acceptMutation.mutateAsync(token);
      navigate(hadLink ? "/app" : "/app/about-me?onboarding=1", { replace: true });
    } catch {
      // Error rendered below
    }
  };

  const acceptErr = acceptMutation.error instanceof ApiError ? acceptMutation.error : null;

  return (
    <main style={{ maxWidth: "480px", margin: "2rem auto", padding: "1rem" }}>
      <section className={ui.card}>
        <h1 className={ui.pageTitle}>Coaching invitation</h1>

        {detailQuery.isLoading ? (
          <p className={ui.muted} aria-busy="true">
            Checking invitation…
          </p>
        ) : detailQuery.error ? (
          <ErrorView
            error={detailQuery.error}
            title="Invitation unavailable"
            onRetry={() => void detailQuery.refetch()}
          />
        ) : !detailQuery.data ? null : detailQuery.data.expired ? (
          <div className={ui.bannerWarning} role="alert">
            This invitation has expired. Ask your coach to send a new link.
          </div>
        ) : detailQuery.data.used ? (
          <div className={ui.bannerWarning} role="alert">
            This invitation has already been used.
          </div>
        ) : (
          <div className={ui.stack}>
            <div className={ui.row}>
              <Avatar
                id={detailQuery.data.coach.id}
                name={detailQuery.data.coach.display_name}
                photoUrl={detailQuery.data.coach.photo_url}
                size="lg"
              />
              <div>
                <div className={ui.row}>
                  <strong>{detailQuery.data.coach.display_name}</strong>
                  {detailQuery.data.coach.kind === "agent" && (
                    <span className={`${ui.badge} ${ui.badgeAi}`}>AI coach</span>
                  )}
                </div>
                <p className={ui.muted}>
                  Expires {formatDate(detailQuery.data.expires_at, me.actor.timezone)}
                </p>
              </div>
            </div>

            {detailQuery.data.coach.bio && (
              <p style={{ margin: 0 }}>{detailQuery.data.coach.bio}</p>
            )}

            {detailQuery.data.coach.specialties.length > 0 && (
              <div className={ui.row}>
                {detailQuery.data.coach.specialties.map((s) => (
                  <span key={s} className={ui.badge}>
                    {s}
                  </span>
                ))}
              </div>
            )}

            {me.link && me.link.coach.id !== detailQuery.data.coach.id && (
              <p className={ui.bannerWarning}>
                Accepting will switch you from {me.link.coach.display_name} to{" "}
                {detailQuery.data.coach.display_name}.
              </p>
            )}

            {acceptErr?.status === 409 ? (
              <div className={ui.bannerWarning} role="alert">
                This invitation has already been used.
              </div>
            ) : acceptMutation.error ? (
              <ErrorView error={acceptMutation.error} title="Could not accept invitation" />
            ) : null}

            <button
              type="button"
              className={ui.primaryButton}
              disabled={acceptMutation.isPending}
              onClick={() => void handleAccept()}
            >
              {acceptMutation.isPending ? "Accepting…" : "Accept invitation"}
            </button>
          </div>
        )}
      </section>
    </main>
  );
}
