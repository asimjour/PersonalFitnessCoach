import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { createAppQueryClient } from "../App";
import { AuthProvider } from "../auth/AuthProvider";
import type { components } from "../api/schema";
import { clearDevToken, setDevToken } from "../lib/storage";
import { AdminPage } from "./AdminPage";

type AdminActor = components["schemas"]["AdminActor"];
type MeResponse = components["schemas"]["MeResponse"];

const ADMIN_ME: MeResponse = {
  actor: {
    id: "00000000-0000-0000-0000-000000000001",
    kind: "human",
    role: "admin",
    display_name: "Site Admin",
    email: "admin@example.com",
    photo_url: "",
    unit_pref: "kg",
    timezone: "UTC",
    last_active_at: null,
    created_at: "2026-01-01T00:00:00Z",
  },
};

const COACH_ID = "00000000-0000-0000-0000-000000000002";
const CLIENT_ID = "00000000-0000-0000-0000-000000000003";
const AI_COACH_ID = "00000000-0000-0000-0000-000000000004";
const ASSISTANT_ID = "00000000-0000-0000-0000-000000000005";
const KEY_ID = "00000000-0000-0000-0000-000000000099";

function makeInitialActors(): AdminActor[] {
  return [
    {
      ...ADMIN_ME.actor,
      api_keys: [],
      supervisor_id: null,
      assistant_coach_ids: [],
    },
    {
      id: COACH_ID,
      kind: "human",
      role: "coach",
      display_name: "Coach Sara",
      email: "sara@example.com",
      photo_url: "",
      unit_pref: "kg",
      timezone: "UTC",
      last_active_at: null,
      created_at: "2026-01-02T00:00:00Z",
      api_keys: [],
      supervisor_id: null,
      assistant_coach_ids: [],
    },
    {
      id: CLIENT_ID,
      kind: "human",
      role: "client",
      display_name: "New User",
      email: "newuser@example.com",
      photo_url: "",
      unit_pref: "kg",
      timezone: "UTC",
      last_active_at: null,
      created_at: "2026-01-03T00:00:00Z",
      api_keys: [],
      supervisor_id: null,
      assistant_coach_ids: [],
    },
    {
      id: AI_COACH_ID,
      kind: "agent",
      role: "coach",
      display_name: "Max AI",
      email: "",
      photo_url: "",
      unit_pref: "kg",
      timezone: "UTC",
      last_active_at: null,
      created_at: "2026-01-04T00:00:00Z",
      api_keys: [
        {
          id: KEY_ID,
          prefix: "spk_max12345",
          label: "initial",
          created_at: "2026-01-04T00:00:00Z",
          last_used_at: null,
          revoked_at: null,
        },
      ],
      supervisor_id: null,
      assistant_coach_ids: [],
    },
    {
      id: ASSISTANT_ID,
      kind: "agent",
      role: "none",
      display_name: "Helper Bot",
      email: "",
      photo_url: "",
      unit_pref: "kg",
      timezone: "UTC",
      last_active_at: null,
      created_at: "2026-01-05T00:00:00Z",
      api_keys: [],
      supervisor_id: null,
      assistant_coach_ids: [],
    },
  ];
}

const server = setupServer();

beforeAll(() => {
  window.history.replaceState({}, "", "http://localhost:3000/");
  server.listen({ onUnhandledRequest: "error" });
});
afterEach(() => {
  server.resetHandlers();
  clearDevToken();
  window.localStorage.clear();
});
afterAll(() => server.close());

function renderAdmin() {
  setDevToken("dev:admin-1:admin@example.com:Site Admin");
  const qc = createAppQueryClient();
  qc.setDefaultOptions({ queries: { retry: false, staleTime: 0 } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={["/admin"]}>
        <AuthProvider>
          <AdminPage />
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("W7 AdminPage (W-AD1)", () => {
  it("lists actors, promotes a human, creates an agent showing key once, revokes key, sets supervisor, and links/unlinks assistant", async () => {
    const user = userEvent.setup();
    let actors = makeInitialActors();

    server.use(
      http.get("http://localhost:3000/v1/me", () => HttpResponse.json(ADMIN_ME)),
      http.get("http://localhost:3000/v1/events/cursor", () => HttpResponse.json({ cursor: "" })),
      http.get("http://localhost:3000/v1/admin/actors", () =>
        HttpResponse.json({ items: actors, next_cursor: null }),
      ),
      http.post("http://localhost:3000/v1/admin/actors/:id/role", async ({ params, request }) => {
        const body = (await request.json()) as { role: "client" | "coach" | "admin" };
        actors = actors.map((a) => (a.id === params.id ? { ...a, role: body.role } : a));
        const updated = actors.find((a) => a.id === params.id)!;
        return HttpResponse.json(updated);
      }),
      http.post("http://localhost:3000/v1/admin/agents", async ({ request }) => {
        const body = (await request.json()) as { display_name: string; role: "coach" | "none" };
        const newId = "00000000-0000-0000-0000-000000000006";
        const newActor: AdminActor = {
          id: newId,
          kind: "agent",
          role: body.role,
          display_name: body.display_name,
          email: "",
          photo_url: "",
          unit_pref: "kg",
          timezone: "UTC",
          last_active_at: null,
          created_at: "2026-01-06T00:00:00Z",
          api_keys: [
            {
              id: "00000000-0000-0000-0000-000000000088",
              prefix: "spk_newpref1",
              label: "initial",
              created_at: "2026-01-06T00:00:00Z",
              last_used_at: null,
              revoked_at: null,
            },
          ],
          supervisor_id: null,
          assistant_coach_ids: [],
        };
        actors = [...actors, newActor];
        return HttpResponse.json(
          {
            actor: newActor,
            api_key: {
              id: "00000000-0000-0000-0000-000000000088",
              prefix: "spk_newpref1",
              key: "spk_newpref1_secretfullkey",
            },
          },
          { status: 201 },
        );
      }),
      http.delete("http://localhost:3000/v1/admin/keys/:keyId", ({ params }) => {
        actors = actors.map((a) => ({
          ...a,
          api_keys: a.api_keys.map((k) =>
            k.id === params.keyId ? { ...k, revoked_at: "2026-01-06T01:00:00Z" } : k,
          ),
        }));
        return new HttpResponse(null, { status: 204 });
      }),
      http.put(
        "http://localhost:3000/v1/admin/coaches/:id/supervisor",
        async ({ params, request }) => {
          const body = (await request.json()) as { supervisor_id: string };
          actors = actors.map((a) =>
            a.id === params.id ? { ...a, supervisor_id: body.supervisor_id } : a,
          );
          return HttpResponse.json({
            actor_id: params.id,
            bio: "",
            specialties: [],
            accepting_clients: true,
            max_clients: 30,
            supervisor_id: body.supervisor_id,
          });
        },
      ),
      http.post("http://localhost:3000/v1/admin/assistants", async ({ request }) => {
        const body = (await request.json()) as { assistant_id: string; coach_id: string };
        actors = actors.map((a) =>
          a.id === body.assistant_id
            ? { ...a, assistant_coach_ids: [...a.assistant_coach_ids, body.coach_id] }
            : a,
        );
        return HttpResponse.json(body, { status: 201 });
      }),
      http.delete(
        "http://localhost:3000/v1/admin/assistants/:assistantId/:coachId",
        ({ params }) => {
          actors = actors.map((a) =>
            a.id === params.assistantId
              ? {
                  ...a,
                  assistant_coach_ids: a.assistant_coach_ids.filter((id) => id !== params.coachId),
                }
              : a,
          );
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );

    renderAdmin();

    // Actors render.
    expect(await screen.findByText("New User")).toBeInTheDocument();
    expect(screen.getByText("spk_max12345")).toBeInTheDocument();

    // Promote New User -> coach.
    const roleSelect = screen.getByLabelText("Role for New User");
    await user.selectOptions(roleSelect, "coach");
    const newUserCard = screen.getByLabelText("Actor New User");
    await user.click(newUserCard.querySelector("button")!);
    await waitFor(() => {
      expect(screen.getByText(/Updated New User to coach/i)).toBeInTheDocument();
    });

    // Create a new AI coach agent -> shows key once with Copy button & warning.
    await user.type(screen.getByLabelText("Display name"), "Nova Coach");
    await user.click(screen.getByRole("button", { name: "Create agent" }));
    expect(await screen.findByTestId("revealed-api-key")).toHaveTextContent(
      "spk_newpref1_secretfullkey",
    );
    expect(screen.getByText(/shown only once/i)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy key" })).toBeInTheDocument();

    // Revoke existing key on Max AI.
    const maxCard = screen.getByLabelText("Actor Max AI");
    await user.click(within(maxCard).getByRole("button", { name: "Revoke" }));
    await waitFor(() => {
      expect(within(maxCard).getByText("Revoked")).toBeInTheDocument();
    });

    // Assign supervisor to Max AI.
    await user.selectOptions(screen.getByLabelText("Supervisor for Max AI"), COACH_ID);
    const saveSupBtn = within(maxCard).getByRole("button", { name: "Save supervisor" });
    await user.click(saveSupBtn);
    await waitFor(() => {
      expect(screen.getByText(/Updated supervisor for Max AI/i)).toBeInTheDocument();
    });

    // Link & unlink Helper Bot to Coach Sara.
    await user.selectOptions(screen.getByLabelText("Link Helper Bot to coach"), COACH_ID);
    await user.click(screen.getByRole("button", { name: "Link coach" }));
    const unlinkBtn = await screen.findByRole("button", { name: "Unlink Coach Sara" });
    await user.click(unlinkBtn);
    await waitFor(() => {
      expect(screen.getByText(/Unlinked Helper Bot from coach/i)).toBeInTheDocument();
    });
  });

  it("renders error state cleanly", async () => {
    server.use(
      http.get("http://localhost:3000/v1/me", () => HttpResponse.json(ADMIN_ME)),
      http.get("http://localhost:3000/v1/events/cursor", () => HttpResponse.json({ cursor: "" })),
      http.get("http://localhost:3000/v1/admin/actors", () =>
        HttpResponse.json({ error: { code: "internal", message: "boom" } }, { status: 500 }),
      ),
    );
    renderAdmin();
    expect(await screen.findByText(/Something went wrong on the server/i)).toBeInTheDocument();
  });
});
