import { QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { delay, http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { AppRoutes, createAppQueryClient } from "../App";
import type { UpdateMeRequest } from "../api/queries/me";
import type { components } from "../api/schema.d.ts";
import { AuthProvider } from "../auth/AuthProvider";
import { clearDevToken, setDevToken } from "../lib/storage";

const server = setupServer();

const BASE = "http://localhost:3000";

const saraCard: components["schemas"]["CoachCard"] = {
  id: "11111111-1111-4111-8111-111111111111",
  kind: "human",
  display_name: "Sara",
  photo_url: "",
  bio: "Strength coach",
  specialties: ["strength", "powerlifting"],
  active_clients: 2,
  max_clients: 10,
};

const maxCard: components["schemas"]["CoachCard"] = {
  id: "22222222-2222-4222-8222-222222222222",
  kind: "agent",
  display_name: "Max",
  photo_url: "",
  bio: "24/7 AI strength coach",
  specialties: ["strength"],
  active_clients: 1,
  max_clients: 50,
};

function makeClientMe(withLink = false): components["schemas"]["MeResponse"] {
  const client: components["schemas"]["Actor"] = {
    id: "33333333-3333-4333-8333-333333333333",
    kind: "human",
    role: "client",
    display_name: "Amir",
    email: "amir@example.com",
    photo_url: "",
    unit_pref: "kg",
    timezone: "UTC",
    last_active_at: null,
    created_at: "2026-05-01T00:00:00Z",
  };
  if (!withLink) {
    return { actor: client };
  }
  return {
    actor: client,
    link: {
      id: "44444444-4444-4444-8444-444444444444",
      coach: {
        ...client,
        id: saraCard.id,
        role: "coach",
        display_name: "Sara",
        email: "sara@example.com",
      },
      client,
      status: "active",
      source: "picked",
      started_at: "2026-05-01T00:00:00Z",
      ended_at: null,
    },
  };
}

function renderApp(path: string) {
  const qc = createAppQueryClient();
  qc.setDefaultOptions({ queries: { retry: false } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <AuthProvider>
          <AppRoutes />
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeAll(() => server.listen({ onUnhandledRequest: "error" }));
afterEach(() => {
  server.resetHandlers();
  clearDevToken();
});
afterAll(() => server.close());

describe("W1 Member screens: ChooseCoachPage, InvitePage, MePage", () => {
  it("ChooseCoachPage renders loading, empty, error, and data states with AI coach label and switch confirm", async () => {
    const user = userEvent.setup();
    setDevToken("dev:amir:amir@example.com:Amir");

    // Loading then empty state
    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(makeClientMe(false))),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/coaches`, async () => {
        await delay(40);
        return HttpResponse.json({
          items: [],
          next_cursor: null,
        } satisfies components["schemas"]["CoachCardPage"]);
      }),
    );
    const { unmount } = renderApp("/app");
    expect(await screen.findByText("Loading coaches…")).toBeInTheDocument();
    expect(await screen.findByText("No coaches available right now")).toBeInTheDocument();
    unmount();

    // Error state
    server.use(
      http.get(`${BASE}/v1/coaches`, () =>
        HttpResponse.json(
          { error: { code: "internal", message: "boom", request_id: "r-c1" } },
          { status: 500 },
        ),
      ),
    );
    const errRender = renderApp("/app");
    expect(await screen.findByRole("alert")).toHaveTextContent("Request ID: r-c1");
    errRender.unmount();

    // Data state + R-M4 switch confirmation when already linked
    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(makeClientMe(true))),
      http.get(`${BASE}/v1/coaches`, () =>
        HttpResponse.json({
          items: [saraCard, maxCard],
          next_cursor: null,
        } satisfies components["schemas"]["CoachCardPage"]),
      ),
    );
    renderApp("/app/coaches");
    expect(await screen.findByText("Max")).toBeInTheDocument();
    expect(screen.getByText("AI coach")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Pick Max" }));
    expect(screen.getByText(/Switch away from Sara/)).toBeInTheDocument();
  });

  it("InvitePage prompts signed-out users, handles expired/used/error, and accepts valid invites", async () => {
    const user = userEvent.setup();

    // Signed out
    const outRender = renderApp("/invite/tok-123");
    expect(await screen.findByRole("button", { name: "Sign in to continue" })).toBeInTheDocument();
    outRender.unmount();

    setDevToken("dev:amir:amir@example.com:Amir");
    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(makeClientMe(false))),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/invitations/tok-expired`, () =>
        HttpResponse.json({
          coach: saraCard,
          expires_at: "2026-01-01T00:00:00Z",
          expired: true,
          used: false,
        } satisfies components["schemas"]["InvitationDetail"]),
      ),
      http.get(`${BASE}/v1/invitations/tok-used`, () =>
        HttpResponse.json({
          coach: saraCard,
          expires_at: "2026-12-01T00:00:00Z",
          expired: false,
          used: true,
        } satisfies components["schemas"]["InvitationDetail"]),
      ),
      http.get(`${BASE}/v1/invitations/tok-404`, () =>
        HttpResponse.json(
          { error: { code: "not_found", message: "not found", request_id: "r-inv" } },
          { status: 404 },
        ),
      ),
      http.get(`${BASE}/v1/invitations/tok-ok`, () =>
        HttpResponse.json({
          coach: saraCard,
          expires_at: "2026-12-01T00:00:00Z",
          expired: false,
          used: false,
        } satisfies components["schemas"]["InvitationDetail"]),
      ),
      http.post(`${BASE}/v1/invitations/tok-ok/accept`, () => {
        const linked = makeClientMe(true);
        server.use(
          http.get(`${BASE}/v1/me`, () => HttpResponse.json(linked)),
          http.get(`${BASE}/v1/me/sessions`, () =>
            HttpResponse.json({
              sessions: [],
              next_reveal_at: null,
            } satisfies components["schemas"]["MySessionsResponse"]),
          ),
          http.get(`${BASE}/v1/time`, () =>
            HttpResponse.json({
              now: "2026-05-01T12:00:00Z",
            } satisfies components["schemas"]["TimeResponse"]),
          ),
          http.get(`${BASE}/v1/profile/options`, () =>
            HttpResponse.json({
              experience_levels: [{ value: "beginner", label: "Beginner" }],
              training_focuses: [{ value: "strength", label: "Strength" }],
              injury_areas: [{ value: "knee_left", label: "Left knee" }],
            } satisfies components["schemas"]["ProfileOptionsResponse"]),
          ),
          http.get(`${BASE}/v1/links/44444444-4444-4444-8444-444444444444/profile`, () =>
            HttpResponse.json({
              version: 0,
              about: "",
              experience_level: "",
              training_focus: [],
              injury_areas: [],
              days_per_week: null,
              session_minutes: null,
              current_routine: "",
              goals: "",
              injuries: "",
              equipment: "",
              schedule: "",
              preferences: "",
              summary: "",
              missing_fields: ["about"],
              provenance: {
                author: null,
                ai_involved: false,
                approved_by: null,
                edited_before_approval: false,
                label: "Spotter",
              },
              created_at: "2026-05-01T00:00:00Z",
            } satisfies components["schemas"]["ProfileVersion"]),
          ),
        );
        return HttpResponse.json(linked.link!);
      }),
    );

    const expRender = renderApp("/invite/tok-expired");
    expect(await screen.findByRole("alert")).toHaveTextContent("This invitation has expired");
    expRender.unmount();

    const usedRender = renderApp("/invite/tok-used");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "This invitation has already been used",
    );
    usedRender.unmount();

    const nfRender = renderApp("/invite/tok-404");
    expect(await screen.findByRole("alert")).toHaveTextContent("Not available");
    nfRender.unmount();

    renderApp("/invite/tok-ok");
    expect(await screen.findByText("Sara")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Accept invitation" }));
    await user.click(await screen.findByRole("button", { name: "Later" }));
    expect(await screen.findByText("Your coach is preparing your sessions")).toBeInTheDocument();
  });

  it("MePage updates preferences via PATCH /v1/me and displays coach info", async () => {
    const user = userEvent.setup();
    setDevToken("dev:amir:amir@example.com:Amir");
    let capturedBody: UpdateMeRequest | null = null;

    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(makeClientMe(true))),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/links/44444444-4444-4444-8444-444444444444/profile`, () =>
        HttpResponse.json({
          version: 0,
          about: "",
          experience_level: "",
          training_focus: [],
          injury_areas: [],
          days_per_week: null,
          session_minutes: null,
          current_routine: "",
          goals: "",
          injuries: "",
          equipment: "",
          schedule: "",
          preferences: "",
          summary: "",
          missing_fields: [],
          provenance: {
            author: null,
            ai_involved: false,
            approved_by: null,
            edited_before_approval: false,
            label: "Spotter",
          },
          created_at: "2026-05-01T00:00:00Z",
        } satisfies components["schemas"]["ProfileVersion"]),
      ),
      http.patch(`${BASE}/v1/me`, async ({ request }) => {
        capturedBody = (await request.json()) as UpdateMeRequest;
        const updated = makeClientMe(true);
        updated.actor.unit_pref = capturedBody.unit_pref ?? "kg";
        return HttpResponse.json(updated);
      }),
    );

    renderApp("/app/me");
    expect(await screen.findByText("Sara")).toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("Weight unit"), "lb");
    await user.click(screen.getByRole("button", { name: "Save preferences" }));
    expect(await screen.findByRole("status")).toHaveTextContent("Preferences saved.");
    expect(capturedBody).toMatchObject({ unit_pref: "lb" });
  });
});
