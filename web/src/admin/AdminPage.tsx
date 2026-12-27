import { useMemo, useState, type FormEvent } from "react";
import { useAuth } from "../auth/AuthProvider";
import {
  useAdminActorsQuery,
  useCreateAgentMutation,
  useIssueKeyMutation,
  useLinkAssistantMutation,
  useRevokeKeyMutation,
  useSetActorRoleMutation,
  useSetSupervisorMutation,
  useUnlinkAssistantMutation,
  type AdminActor,
} from "../api/queries/admin";
import { Empty } from "../components/Empty";
import { ErrorView } from "../components/ErrorView";
import { Avatar } from "../components/Avatar";
import { PhotoUploader } from "../components/PhotoUploader";
import { useAdminSetActorPhotoMutation } from "../api/queries/images";
import { ApiError } from "../api/client";

function errorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    return err.userMessage;
  }
  return err instanceof Error ? err.message : "Request failed.";
}
import ui from "../styles/ui.module.css";
import styles from "./AdminPage.module.css";

interface RevealedKey {
  agentName: string;
  prefix: string;
  key: string;
}

export function AdminPage() {
  const { me, signOut } = useAuth();

  const [kindFilter, setKindFilter] = useState<string>("");
  const [roleFilter, setRoleFilter] = useState<string>("");

  // Load unfiltered list as well so supervisor / coach pickers always have all human coaches & admins.
  const allActorsQuery = useAdminActorsQuery();
  const filteredQuery = useAdminActorsQuery(
    kindFilter || roleFilter
      ? { kind: kindFilter || undefined, role: roleFilter || undefined }
      : undefined,
  );

  const setRoleMutation = useSetActorRoleMutation();
  const createAgentMutation = useCreateAgentMutation();
  const issueKeyMutation = useIssueKeyMutation();
  const revokeKeyMutation = useRevokeKeyMutation();
  const setSupervisorMutation = useSetSupervisorMutation();
  const linkAssistantMutation = useLinkAssistantMutation();
  const unlinkAssistantMutation = useUnlinkAssistantMutation();
  const setActorPhotoMutation = useAdminSetActorPhotoMutation();

  // One-time revealed API key (memory only — cleared on reload per R-A4 / J-9).
  const [revealedKey, setRevealedKey] = useState<RevealedKey | null>(null);
  const [copiedKey, setCopiedKey] = useState(false);

  // Create agent form state.
  const [agentName, setAgentName] = useState("");
  const [agentRole, setAgentRole] = useState<"coach" | "none">("coach");
  const [agentBio, setAgentBio] = useState("");
  const [agentSpecialties, setAgentSpecialties] = useState("");
  const [formError, setFormError] = useState<string | null>(null);

  // Per-actor local draft selections.
  const [roleDrafts, setRoleDrafts] = useState<Record<string, "client" | "coach" | "admin">>({});
  const [supervisorDrafts, setSupervisorDrafts] = useState<Record<string, string>>({});
  const [keyLabelDrafts, setKeyLabelDrafts] = useState<Record<string, string>>({});
  const [linkCoachDrafts, setLinkCoachDrafts] = useState<Record<string, string>>({});
  const [actionError, setActionError] = useState<string | null>(null);
  const [actionSuccess, setActionSuccess] = useState<string | null>(null);

  const allActors = allActorsQuery.data?.items ?? [];
  const actors = filteredQuery.data?.items ?? [];

  const humanSupervisors = useMemo(
    () => allActors.filter((a) => a.kind === "human" && (a.role === "coach" || a.role === "admin")),
    [allActors],
  );
  const humanCoaches = useMemo(
    () => allActors.filter((a) => a.kind === "human" && a.role === "coach"),
    [allActors],
  );
  const actorById = useMemo(() => {
    const map = new Map<string, AdminActor>();
    for (const a of allActors) {
      map.set(a.id, a);
    }
    return map;
  }, [allActors]);

  const handleCreateAgent = async (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    setActionError(null);
    setActionSuccess(null);

    const trimmed = agentName.trim();
    if (!trimmed) {
      setFormError("Agent name is required.");
      return;
    }

    try {
      const specs = agentSpecialties
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);
      const created = await createAgentMutation.mutateAsync({
        display_name: trimmed,
        role: agentRole,
        bio: agentRole === "coach" && agentBio.trim() ? agentBio.trim() : undefined,
        specialties: agentRole === "coach" && specs.length > 0 ? specs : undefined,
      });
      setRevealedKey({
        agentName: created.actor.display_name,
        prefix: created.api_key.prefix,
        key: created.api_key.key,
      });
      setCopiedKey(false);
      setAgentName("");
      setAgentBio("");
      setAgentSpecialties("");
      setActionSuccess(`Created agent ${created.actor.display_name}.`);
    } catch (err) {
      setFormError(errorMessage(err));
    }
  };

  const handleCopyKey = async () => {
    if (!revealedKey) {
      return;
    }
    try {
      await navigator.clipboard.writeText(revealedKey.key);
      setCopiedKey(true);
    } catch {
      setCopiedKey(false);
    }
  };

  const handleSaveRole = async (actor: AdminActor) => {
    setActionError(null);
    setActionSuccess(null);
    const nextRole =
      roleDrafts[actor.id] ??
      (actor.role === "coach" || actor.role === "admin" ? actor.role : "client");
    try {
      await setRoleMutation.mutateAsync({ actorId: actor.id, role: nextRole });
      setActionSuccess(`Updated ${actor.display_name || actor.email} to ${nextRole}.`);
    } catch (err) {
      setActionError(errorMessage(err));
    }
  };

  const handleIssueKey = async (actor: AdminActor) => {
    setActionError(null);
    setActionSuccess(null);
    const label = (keyLabelDrafts[actor.id] ?? "").trim();
    try {
      const created = await issueKeyMutation.mutateAsync({
        agentId: actor.id,
        label: label || undefined,
      });
      setRevealedKey({
        agentName: actor.display_name,
        prefix: created.prefix,
        key: created.key,
      });
      setCopiedKey(false);
      setKeyLabelDrafts((prev) => ({ ...prev, [actor.id]: "" }));
      setActionSuccess(`Issued new key for ${actor.display_name}.`);
    } catch (err) {
      setActionError(errorMessage(err));
    }
  };

  const handleRevokeKey = async (agentNameStr: string, keyId: string, prefix: string) => {
    setActionError(null);
    setActionSuccess(null);
    try {
      await revokeKeyMutation.mutateAsync(keyId);
      setActionSuccess(`Revoked key ${prefix} for ${agentNameStr}.`);
    } catch (err) {
      setActionError(errorMessage(err));
    }
  };

  const handleSetSupervisor = async (actor: AdminActor) => {
    setActionError(null);
    setActionSuccess(null);
    const supervisorId = supervisorDrafts[actor.id] ?? actor.supervisor_id ?? "";
    if (!supervisorId) {
      setActionError("Select a human coach or admin as supervisor.");
      return;
    }
    try {
      await setSupervisorMutation.mutateAsync({ coachId: actor.id, supervisorId });
      setActionSuccess(`Updated supervisor for ${actor.display_name}.`);
    } catch (err) {
      setActionError(errorMessage(err));
    }
  };

  const handleLinkAssistant = async (actor: AdminActor) => {
    setActionError(null);
    setActionSuccess(null);
    const coachId = linkCoachDrafts[actor.id] ?? "";
    if (!coachId) {
      setActionError("Select a human coach to link.");
      return;
    }
    try {
      await linkAssistantMutation.mutateAsync({ assistantId: actor.id, coachId });
      setLinkCoachDrafts((prev) => ({ ...prev, [actor.id]: "" }));
      setActionSuccess(`Linked ${actor.display_name} to coach.`);
    } catch (err) {
      setActionError(errorMessage(err));
    }
  };

  const handleUnlinkAssistant = async (actor: AdminActor, coachId: string) => {
    setActionError(null);
    setActionSuccess(null);
    try {
      await unlinkAssistantMutation.mutateAsync({ assistantId: actor.id, coachId });
      setActionSuccess(`Unlinked ${actor.display_name} from coach.`);
    } catch (err) {
      setActionError(errorMessage(err));
    }
  };

  return (
    <main className={styles.page}>
      <header className={styles.header}>
        <div>
          <h1 className={styles.title}>Admin</h1>
          <p className={styles.subtitle}>
            Signed in as {me?.actor.display_name || me?.actor.email}. Manage accounts, roles, AI
            agents, keys, supervisors, and assistants.
          </p>
        </div>
        <button type="button" className={ui.buttonSecondary} onClick={() => void signOut()}>
          Sign out
        </button>
      </header>

      {revealedKey && (
        <section className={styles.keyBanner} role="alert" aria-label="New API key">
          <div className={styles.keyBannerHeader}>
            <p className={styles.keyWarning}>
              API key for {revealedKey.agentName} (prefix{" "}
              <code data-testid="revealed-api-prefix">{revealedKey.prefix}</code>): save this key
              now — it is shown only once and cannot be retrieved after you reload.
            </p>
            <button
              type="button"
              className={ui.buttonSecondary}
              onClick={() => setRevealedKey(null)}
            >
              Dismiss
            </button>
          </div>
          <div className={styles.keyBox}>
            <code className={styles.keyCode} data-testid="revealed-api-key">
              {revealedKey.key}
            </code>
            <button type="button" className={ui.buttonPrimary} onClick={() => void handleCopyKey()}>
              {copiedKey ? "Copied" : "Copy key"}
            </button>
          </div>
        </section>
      )}

      {actionError && (
        <p className={ui.errorText} role="alert">
          {actionError}
        </p>
      )}
      {actionSuccess && (
        <p className={ui.successText} role="status">
          {actionSuccess}
        </p>
      )}

      <section className={ui.card} aria-labelledby="create-agent-heading">
        <h2 id="create-agent-heading" className={ui.sectionTitle}>
          Create AI agent
        </h2>
        <form onSubmit={(e) => void handleCreateAgent(e)} className={ui.stack}>
          <div className={styles.filterRow}>
            <div className={styles.fieldInline}>
              <label htmlFor="agent-name" className={ui.label}>
                Display name
              </label>
              <input
                id="agent-name"
                type="text"
                className={ui.input}
                value={agentName}
                onChange={(e) => setAgentName(e.target.value)}
                placeholder="e.g. Max or Helper"
                required
              />
            </div>

            <div className={styles.fieldInline}>
              <label htmlFor="agent-role" className={ui.label}>
                Agent type
              </label>
              <select
                id="agent-role"
                className={ui.select}
                value={agentRole}
                onChange={(e) => setAgentRole(e.target.value as "coach" | "none")}
              >
                <option value="coach">AI coach (role: coach)</option>
                <option value="none">Assistant (role: none)</option>
              </select>
            </div>
          </div>

          {agentRole === "coach" && (
            <div className={styles.filterRow}>
              <div className={styles.fieldInline}>
                <label htmlFor="agent-bio" className={ui.label}>
                  Bio (optional)
                </label>
                <input
                  id="agent-bio"
                  type="text"
                  className={ui.input}
                  value={agentBio}
                  onChange={(e) => setAgentBio(e.target.value)}
                  placeholder="Short coaching bio"
                />
              </div>
              <div className={styles.fieldInline}>
                <label htmlFor="agent-specialties" className={ui.label}>
                  Specialties (comma-separated, optional)
                </label>
                <input
                  id="agent-specialties"
                  type="text"
                  className={ui.input}
                  value={agentSpecialties}
                  onChange={(e) => setAgentSpecialties(e.target.value)}
                  placeholder="Strength, Hypertrophy"
                />
              </div>
            </div>
          )}

          {formError && (
            <p className={ui.errorText} role="alert">
              {formError}
            </p>
          )}

          <div>
            <button
              type="submit"
              className={ui.buttonPrimary}
              disabled={createAgentMutation.isPending}
            >
              {createAgentMutation.isPending ? "Creating…" : "Create agent"}
            </button>
          </div>
        </form>
      </section>

      <section className={ui.stack} aria-labelledby="actors-heading">
        <div className={styles.header}>
          <h2 id="actors-heading" className={ui.sectionTitle}>
            Accounts and agents
          </h2>
          <div className={styles.filterRow}>
            <div className={styles.fieldInline}>
              <label htmlFor="filter-kind" className={ui.label}>
                Kind
              </label>
              <select
                id="filter-kind"
                className={ui.select}
                value={kindFilter}
                onChange={(e) => setKindFilter(e.target.value)}
              >
                <option value="">All kinds</option>
                <option value="human">Human</option>
                <option value="agent">Agent</option>
              </select>
            </div>
            <div className={styles.fieldInline}>
              <label htmlFor="filter-role" className={ui.label}>
                Role
              </label>
              <select
                id="filter-role"
                className={ui.select}
                value={roleFilter}
                onChange={(e) => setRoleFilter(e.target.value)}
              >
                <option value="">All roles</option>
                <option value="client">Client</option>
                <option value="coach">Coach</option>
                <option value="admin">Admin</option>
                <option value="none">Assistant (none)</option>
              </select>
            </div>
          </div>
        </div>

        {filteredQuery.isLoading && !filteredQuery.data ? (
          <p className={ui.muted}>Loading accounts…</p>
        ) : filteredQuery.error ? (
          <ErrorView
            error={filteredQuery.error}
            onRetry={() => {
              void filteredQuery.refetch();
            }}
          />
        ) : actors.length === 0 ? (
          <Empty
            title="No matching accounts"
            description="Adjust the kind or role filter, or create an AI agent above."
          />
        ) : (
          <div className={styles.actorList}>
            {actors.map((actor) => {
              const selectedRole =
                roleDrafts[actor.id] ??
                (actor.role === "coach" || actor.role === "admin" ? actor.role : "client");
              const selectedSupervisor = supervisorDrafts[actor.id] ?? actor.supervisor_id ?? "";
              const availableCoachesForLink = humanCoaches.filter(
                (c) => !actor.assistant_coach_ids.includes(c.id),
              );

              return (
                <article
                  key={actor.id}
                  className={styles.actorCard}
                  aria-label={`Actor ${actor.display_name || actor.email}`}
                >
                  <div className={styles.actorTop}>
                    <div className={styles.actorMeta}>
                      <div className={styles.actorNameRow}>
                        <Avatar
                          id={actor.id}
                          name={actor.display_name || actor.email || "?"}
                          photoUrl={actor.photo_url}
                          size="sm"
                        />
                        <h3 className={styles.actorName}>{actor.display_name || "(unnamed)"}</h3>
                        <span className={ui.badge}>{actor.kind}</span>
                        <span className={ui.badgeAccent}>{actor.role}</span>
                      </div>
                      {actor.email && <p className={styles.actorEmail}>{actor.email}</p>}
                    </div>

                    {actor.kind === "human" && (
                      <div className={styles.controlsRow}>
                        <div className={styles.fieldInline}>
                          <label htmlFor={`role-${actor.id}`} className={ui.label}>
                            Role for {actor.display_name || actor.email}
                          </label>
                          <select
                            id={`role-${actor.id}`}
                            className={ui.select}
                            value={selectedRole}
                            onChange={(e) =>
                              setRoleDrafts((prev) => ({
                                ...prev,
                                [actor.id]: e.target.value as "client" | "coach" | "admin",
                              }))
                            }
                          >
                            <option value="client">client</option>
                            <option value="coach">coach</option>
                            <option value="admin">admin</option>
                          </select>
                        </div>
                        <button
                          type="button"
                          className={ui.buttonSecondary}
                          disabled={setRoleMutation.isPending || selectedRole === actor.role}
                          onClick={() => void handleSaveRole(actor)}
                        >
                          Save role
                        </button>
                      </div>
                    )}
                  </div>

                  {actor.kind === "agent" && (
                    <>
                      <div className={styles.subSection}>
                        <h4 className={styles.subTitle}>API keys</h4>
                        {actor.api_keys.length === 0 ? (
                          <p className={ui.muted}>No keys issued yet.</p>
                        ) : (
                          <ul className={styles.keyList}>
                            {actor.api_keys.map((k) => (
                              <li key={k.id} className={styles.keyRow}>
                                <div className={styles.keyMeta}>
                                  <code>{k.prefix}</code>
                                  {k.label && <span>({k.label})</span>}
                                  <span className={k.revoked_at ? ui.badgeDanger : ui.badgeAccent}>
                                    {k.revoked_at ? "Revoked" : "Active"}
                                  </span>
                                </div>
                                {!k.revoked_at && (
                                  <button
                                    type="button"
                                    className={ui.buttonDanger}
                                    disabled={revokeKeyMutation.isPending}
                                    onClick={() =>
                                      void handleRevokeKey(actor.display_name, k.id, k.prefix)
                                    }
                                  >
                                    Revoke
                                  </button>
                                )}
                              </li>
                            ))}
                          </ul>
                        )}

                        <div className={styles.controlsRow}>
                          <div className={styles.fieldInline}>
                            <label htmlFor={`key-label-${actor.id}`} className={ui.label}>
                              New key label for {actor.display_name} (optional)
                            </label>
                            <input
                              id={`key-label-${actor.id}`}
                              type="text"
                              className={ui.input}
                              value={keyLabelDrafts[actor.id] ?? ""}
                              onChange={(e) =>
                                setKeyLabelDrafts((prev) => ({
                                  ...prev,
                                  [actor.id]: e.target.value,
                                }))
                              }
                              placeholder="e.g. prod-worker"
                            />
                          </div>
                          <button
                            type="button"
                            className={ui.buttonSecondary}
                            disabled={issueKeyMutation.isPending}
                            onClick={() => void handleIssueKey(actor)}
                          >
                            Issue key
                          </button>
                        </div>
                      </div>

                      {actor.role === "coach" && (
                        <>
                          <div className={styles.subSection}>
                            <h4 className={styles.subTitle}>Photo</h4>
                            <PhotoUploader
                              label={`Photo for ${actor.display_name}`}
                              purpose="actor_photo"
                              onUploaded={async (imageId) => {
                                await setActorPhotoMutation.mutateAsync({
                                  actorId: actor.id,
                                  imageId,
                                });
                                setActionSuccess(`Updated photo for ${actor.display_name}.`);
                              }}
                            />
                          </div>

                          <div className={styles.subSection}>
                            <h4 className={styles.subTitle}>Supervisor</h4>
                            <div className={styles.controlsRow}>
                              <div className={styles.fieldInline}>
                                <label htmlFor={`sup-${actor.id}`} className={ui.label}>
                                  Supervisor for {actor.display_name}
                                </label>
                                <select
                                  id={`sup-${actor.id}`}
                                  className={ui.select}
                                  value={selectedSupervisor}
                                  onChange={(e) =>
                                    setSupervisorDrafts((prev) => ({
                                      ...prev,
                                      [actor.id]: e.target.value,
                                    }))
                                  }
                                >
                                  <option value="">Unassigned</option>
                                  {humanSupervisors.map((sup) => (
                                    <option key={sup.id} value={sup.id}>
                                      {sup.display_name || sup.email} ({sup.role})
                                    </option>
                                  ))}
                                </select>
                              </div>
                              <button
                                type="button"
                                className={ui.buttonSecondary}
                                disabled={
                                  setSupervisorMutation.isPending ||
                                  !selectedSupervisor ||
                                  selectedSupervisor === (actor.supervisor_id ?? "")
                                }
                                onClick={() => void handleSetSupervisor(actor)}
                              >
                                Save supervisor
                              </button>
                            </div>
                          </div>
                        </>
                      )}

                      {actor.role === "none" && (
                        <div className={styles.subSection}>
                          <h4 className={styles.subTitle}>Linked coaches</h4>
                          {actor.assistant_coach_ids.length === 0 ? (
                            <p className={ui.muted}>Not linked to any coach yet.</p>
                          ) : (
                            <div className={styles.chipRow}>
                              {actor.assistant_coach_ids.map((cid) => {
                                const coach = actorById.get(cid);
                                const label = coach
                                  ? coach.display_name || coach.email
                                  : cid.slice(0, 8);
                                return (
                                  <span key={cid} className={styles.coachChip}>
                                    <span>{label}</span>
                                    <button
                                      type="button"
                                      className={ui.buttonSecondary}
                                      disabled={unlinkAssistantMutation.isPending}
                                      onClick={() => void handleUnlinkAssistant(actor, cid)}
                                    >
                                      Unlink {label}
                                    </button>
                                  </span>
                                );
                              })}
                            </div>
                          )}

                          <div className={styles.controlsRow}>
                            <div className={styles.fieldInline}>
                              <label htmlFor={`link-coach-${actor.id}`} className={ui.label}>
                                Link {actor.display_name} to coach
                              </label>
                              <select
                                id={`link-coach-${actor.id}`}
                                className={ui.select}
                                value={linkCoachDrafts[actor.id] ?? ""}
                                onChange={(e) =>
                                  setLinkCoachDrafts((prev) => ({
                                    ...prev,
                                    [actor.id]: e.target.value,
                                  }))
                                }
                              >
                                <option value="">Select human coach…</option>
                                {availableCoachesForLink.map((c) => (
                                  <option key={c.id} value={c.id}>
                                    {c.display_name || c.email}
                                  </option>
                                ))}
                              </select>
                            </div>
                            <button
                              type="button"
                              className={ui.buttonSecondary}
                              disabled={
                                linkAssistantMutation.isPending ||
                                !(linkCoachDrafts[actor.id] ?? "")
                              }
                              onClick={() => void handleLinkAssistant(actor)}
                            >
                              Link coach
                            </button>
                          </div>
                        </div>
                      )}
                    </>
                  )}
                </article>
              );
            })}
          </div>
        )}
      </section>
    </main>
  );
}
