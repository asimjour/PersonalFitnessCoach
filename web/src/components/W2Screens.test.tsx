import { QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { AppRoutes, createAppQueryClient } from "../App";
import type { components } from "../api/schema.d.ts";
import { AuthProvider } from "../auth/AuthProvider";
import { clearDevToken, setDevToken } from "../lib/storage";

const server = setupServer();
const BASE = "http://localhost:3000";

const LINK_ID = "44444444-4444-4444-8444-444444444444";
const EX_ID = "55555555-5555-4555-8555-555555555555";
const SESS_ID = "66666666-6666-4666-8666-666666666666";

const humanProv: components["schemas"]["Provenance"] = {
  author: { id: "11111111-1111-4111-8111-111111111111", display_name: "Sara", kind: "human" },
  ai_involved: false,
  approved_by: null,
  edited_before_approval: false,
  label: "Sara",
};

const sampleSession: components["schemas"]["Session"] = {
  id: SESS_ID,
  link_id: LINK_ID,
  position: 1,
  title: "Squat Day",
  notes: "Warm up well",
  status: "queued",
  visible_from: "2026-05-01T10:00:00Z",
  visibility: "visible",
  completed_at: null,
  exercises: [
    {
      id: "77777777-7777-4777-8777-777777777777",
      exercise: {
        id: EX_ID,
        name: "Back Squat",
        muscle_group: "quads",
        image_url: "/exercise-images/back-squat.jpg",
        image_author: "Workout Guru",
        image_license: "CC-BY-SA 4",
        image_license_url: "https://creativecommons.org/licenses/by-sa/4.0/deed.en",
        image_source_url: "https://wger.de/en/exercise/1801/view/",
      },
      position: 1,
      target_sets: 3,
      target_reps: "5",
      target_weight_kg: 100,
      rest_seconds: 120,
      notes: "",
    },
  ],
  provenance: humanProv,
};

const clientActor: components["schemas"]["Actor"] = {
  id: "33333333-3333-4333-8333-333333333333",
  kind: "human",
  role: "client",
  display_name: "Amir",
  email: "amir@example.com",
  photo_url: "",
  unit_pref: "lb",
  timezone: "UTC",
  last_active_at: null,
  created_at: "2026-05-01T00:00:00Z",
};

const coachActor: components["schemas"]["Actor"] = {
  ...clientActor,
  id: "11111111-1111-4111-8111-111111111111",
  role: "coach",
  display_name: "Sara",
  email: "sara@example.com",
  unit_pref: "kg",
};

const activeLink: components["schemas"]["Link"] = {
  id: LINK_ID,
  coach: coachActor,
  client: clientActor,
  status: "active",
  source: "picked",
  started_at: "2026-05-01T00:00:00Z",
  ended_at: null,
};

function renderAt(path: string) {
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

beforeAll(async () => {
  server.listen({ onUnhandledRequest: "error" });
  await Promise.all([
    import("../member/MemberShell"),
    import("../member/MemberTodayPage"),
    import("../member/CheckInPage"),
    import("../coach/CoachShell"),
    import("../coach/CoachClientDetailPage"),
  ]);
}, 30_000);
afterEach(() => {
  server.resetHandlers();
  clearDevToken();
  window.localStorage.clear();
});
afterAll(() => server.close());

describe("W2 Member & Coach screens", () => {
  it("MemberTodayPage renders sessions, next_reveal_at relative time, and error state", async () => {
    setDevToken("dev:amir:amir@example.com:Amir");
    server.use(
      http.get(`${BASE}/v1/me`, () =>
        HttpResponse.json({
          actor: clientActor,
          link: activeLink,
        } satisfies components["schemas"]["MeResponse"]),
      ),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/time`, () => HttpResponse.json({ now: "2026-05-01T12:00:00Z" })),
      http.get(`${BASE}/v1/me/sessions`, () =>
        HttpResponse.json({
          sessions: [sampleSession],
          next_reveal_at: "2026-05-02T12:00:00Z",
        } satisfies components["schemas"]["MySessionsResponse"]),
      ),
      http.get(`${BASE}/v1/links/${LINK_ID}/profile`, () =>
        HttpResponse.json({
          version: 1,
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
          provenance: humanProv,
          created_at: "2026-05-01T12:00:00Z",
        } satisfies components["schemas"]["ProfileVersion"]),
      ),
    );

    const r1 = renderAt("/app");
    expect(await screen.findByText("Squat Day")).toBeInTheDocument();
    expect(screen.getByText(/Next session appears in 1 day/)).toBeInTheDocument();
    r1.unmount();

    server.use(
      http.get(`${BASE}/v1/me/sessions`, () =>
        HttpResponse.json(
          { error: { code: "internal", message: "fail", request_id: "req-s" } },
          { status: 500 },
        ),
      ),
    );
    renderAt("/app");
    expect(await screen.findByRole("alert")).toHaveTextContent("Request ID: req-s");
  });

  it("CheckInPage keeps submit disabled when pain is true without an area, then submits with knee_left", async () => {
    const user = userEvent.setup();
    setDevToken("dev:amir:amir@example.com:Amir");
    let capturedBody: components["schemas"]["CheckInRequest"] | null = null;

    server.use(
      http.get(`${BASE}/v1/me`, () =>
        HttpResponse.json({
          actor: clientActor,
          link: activeLink,
        } satisfies components["schemas"]["MeResponse"]),
      ),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/time`, () => HttpResponse.json({ now: "2026-05-01T12:00:00Z" })),
      http.get(`${BASE}/v1/me/sessions`, () =>
        HttpResponse.json({ sessions: [], next_reveal_at: null }),
      ),
      http.post(`${BASE}/v1/session-logs/log-1/check-in`, async ({ request }) => {
        capturedBody = (await request.json()) as components["schemas"]["CheckInRequest"];
        return HttpResponse.json(
          {
            id: capturedBody.id,
            session_log_id: "log-1",
            effort: capturedBody.effort,
            feeling: capturedBody.feeling,
            pain: capturedBody.pain,
            pain_areas: capturedBody.pain_areas ?? [],
            note: capturedBody.note ?? "",
            created_at: "2026-05-01T12:00:00Z",
          } satisfies components["schemas"]["CheckIn"],
          { status: 201 },
        );
      }),
    );

    renderAt("/app/check-in/log-1");
    await user.click(await screen.findByLabelText("Yes, pain"));
    const submitBtn = screen.getByRole("button", { name: "Submit check-in" });
    expect(submitBtn).toBeDisabled();

    await user.click(screen.getByRole("button", { name: "knee_left" }));
    expect(submitBtn).toBeEnabled();
    await user.click(submitBtn);
    expect(await screen.findByText("Your coach is preparing your sessions")).toBeInTheDocument();
    expect(capturedBody).toMatchObject({ pain: true, pain_areas: ["knee_left"] });
  });

  it("CoachQueueTab shows visibility badges and warns when editing a visible session", async () => {
    const user = userEvent.setup();
    setDevToken("dev:sara:sara@example.com:Sara");
    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json({ actor: coachActor })),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/links/${LINK_ID}`, () => HttpResponse.json(activeLink)),
      http.get(`${BASE}/v1/clients`, () => HttpResponse.json({ items: [], next_cursor: null })),
      http.get(`${BASE}/v1/profile/options`, () =>
        HttpResponse.json({
          experience_levels: [{ value: "intermediate", label: "Intermediate" }],
          training_focuses: [{ value: "strength", label: "Strength" }],
          injury_areas: [{ value: "knee_left", label: "Left knee" }],
        } satisfies components["schemas"]["ProfileOptionsResponse"]),
      ),
      http.get(`${BASE}/v1/links/${LINK_ID}/profile`, () =>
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
          provenance: humanProv,
          created_at: "2026-05-01T12:00:00Z",
        } satisfies components["schemas"]["ProfileVersion"]),
      ),
      http.get(`${BASE}/v1/exercises`, () => HttpResponse.json({ items: [], next_cursor: null })),
      http.get(`${BASE}/v1/links/${LINK_ID}/ai-instructions`, () =>
        HttpResponse.json({
          text: "",
          updated_at: null,
          updated_by: null,
          updated_by_name: "",
        } satisfies components["schemas"]["LinkAIInstructions"]),
      ),
      http.get(`${BASE}/v1/links/${LINK_ID}/sessions`, ({ request }) => {
        const status = new URL(request.url).searchParams.get("status");
        return HttpResponse.json({
          items: status === "proposed" ? [] : [sampleSession],
        } satisfies components["schemas"]["SessionList"]);
      }),
    );

    renderAt(`/coach/clients/${LINK_ID}`);
    expect(await screen.findByText("#1 Squat Day", {}, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.getByText("visible")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Edit Squat Day" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Your client can see this session");
  });

  it("ProfileEditor handles 409 conflict by showing latest version and letting coach reapply", async () => {
    const user = userEvent.setup();
    setDevToken("dev:sara:sara@example.com:Sara");

    let currentVersion = 1;
    let currentGoals = "Initial goals";

    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json({ actor: coachActor })),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/links/${LINK_ID}`, () => HttpResponse.json(activeLink)),
      http.get(`${BASE}/v1/profile/options`, () =>
        HttpResponse.json({
          experience_levels: [{ value: "intermediate", label: "Intermediate" }],
          training_focuses: [{ value: "strength", label: "Strength" }],
          injury_areas: [{ value: "knee_left", label: "Left knee" }],
        } satisfies components["schemas"]["ProfileOptionsResponse"]),
      ),
      http.get(`${BASE}/v1/links/${LINK_ID}/profile`, () =>
        HttpResponse.json({
          version: currentVersion,
          about: "",
          experience_level: "",
          training_focus: [],
          injury_areas: [],
          days_per_week: null,
          session_minutes: null,
          current_routine: "",
          goals: currentGoals,
          injuries: "",
          equipment: "",
          schedule: "",
          preferences: "",
          summary: "",
          missing_fields: [],
          provenance: humanProv,
          created_at: "2026-05-01T12:00:00Z",
        } satisfies components["schemas"]["ProfileVersion"]),
      ),
      http.get(`${BASE}/v1/links/${LINK_ID}/profile/versions`, () =>
        HttpResponse.json({ items: [], next_cursor: null }),
      ),
      http.patch(`${BASE}/v1/links/${LINK_ID}/profile`, async ({ request }) => {
        const body = (await request.json()) as components["schemas"]["PatchProfileRequest"];
        if (body.base_version !== currentVersion) {
          return HttpResponse.json(
            { error: { code: "conflict", message: "stale base_version", request_id: "r-409" } },
            { status: 409 },
          );
        }
        currentVersion += 1;
        currentGoals = body.goals ?? currentGoals;
        return HttpResponse.json({
          version: currentVersion,
          about: body.about ?? "",
          experience_level: body.experience_level ?? "",
          training_focus: body.training_focus ?? [],
          injury_areas: body.injury_areas ?? [],
          days_per_week: body.days_per_week ?? null,
          session_minutes: body.session_minutes ?? null,
          current_routine: body.current_routine ?? "",
          goals: currentGoals,
          injuries: body.injuries ?? "",
          equipment: body.equipment ?? "",
          schedule: body.schedule ?? "",
          preferences: body.preferences ?? "",
          summary: body.summary ?? "",
          missing_fields: [],
          provenance: humanProv,
          created_at: "2026-05-01T12:05:00Z",
        } satisfies components["schemas"]["ProfileVersion"]);
      }),
    );

    renderAt(`/coach/clients/${LINK_ID}?tab=profile`);
    const summaryInput = await screen.findByLabelText("Coach summary");
    // Simulate concurrent member update advancing version to 2
    currentVersion = 2;
    currentGoals = "Run a 5k and squat 140kg";

    await user.type(summaryInput, "Focus on knee stability");
    await user.click(screen.getByRole("button", { name: "Save profile" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("now version 2");
    await user.click(screen.getByRole("button", { name: "Reapply my edits onto v2" }));
    await user.click(screen.getByRole("button", { name: "Save profile" }));

    expect(await screen.findByRole("status")).toHaveTextContent("version 3");
  });
});
