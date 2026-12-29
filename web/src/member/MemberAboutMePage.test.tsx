import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { createAppQueryClient } from "../App";
import { AuthProvider } from "../auth/AuthProvider";
import type { components } from "../api/schema.d.ts";
import { ClientBriefCard, ClientBriefSidePanel } from "../components/ClientBriefCard";
import { clearDevToken, setDevToken } from "../lib/storage";
import { MemberAboutMePage } from "./MemberAboutMePage";

type ProfileVersion = components["schemas"]["ProfileVersion"];
type ProfileOptionsResponse = components["schemas"]["ProfileOptionsResponse"];
type PatchProfileRequest = components["schemas"]["PatchProfileRequest"];

const BASE = "http://localhost:3000";
const LINK_ID = "88888888-8888-4888-8888-888888888888";

const PROFILE_OPTIONS: ProfileOptionsResponse = {
  experience_levels: [
    { value: "beginner", label: "Beginner" },
    { value: "intermediate", label: "Intermediate" },
    { value: "advanced", label: "Advanced" },
  ],
  training_focuses: [
    { value: "strength", label: "Strength" },
    { value: "muscle_gain", label: "Muscle gain" },
    { value: "mobility", label: "Mobility" },
  ],
  injury_areas: [
    { value: "knee_left", label: "Left knee" },
    { value: "lower_back", label: "Lower back" },
  ],
};

const MEMBER_ME: components["schemas"]["MeResponse"] = {
  actor: {
    id: "11111111-1111-4111-8111-111111111111",
    kind: "human",
    role: "client",
    display_name: "Amir",
    email: "amir@example.com",
    photo_url: "",
    unit_pref: "kg",
    timezone: "UTC",
    last_active_at: null,
    created_at: "2026-05-01T00:00:00Z",
  },
  link: {
    id: LINK_ID,
    coach: {
      id: "22222222-2222-4222-8222-222222222222",
      kind: "human",
      role: "coach",
      display_name: "Sara",
      email: "sara@example.com",
      photo_url: "",
      unit_pref: "kg",
      timezone: "UTC",
      last_active_at: null,
      created_at: "2026-05-01T00:00:00Z",
    },
    client: {
      id: "11111111-1111-4111-8111-111111111111",
      kind: "human",
      role: "client",
      display_name: "Amir",
      email: "amir@example.com",
      photo_url: "",
      unit_pref: "kg",
      timezone: "UTC",
      last_active_at: null,
      created_at: "2026-05-01T00:00:00Z",
    },
    status: "active",
    source: "picked",
    started_at: "2026-05-01T00:00:00Z",
    ended_at: null,
  },
};

const server = setupServer();

beforeAll(() => {
  window.history.replaceState({}, "", `${BASE}/`);
  server.listen({ onUnhandledRequest: "error" });
});
afterEach(() => {
  server.resetHandlers();
  clearDevToken();
});
afterAll(() => server.close());

function makeEmptyProfile(): ProfileVersion {
  return {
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
    missing_fields: [
      "about",
      "experience_level",
      "training_focus",
      "goals",
      "injuries",
      "current_routine",
      "equipment",
      "schedule",
    ],
    provenance: {
      author: null,
      ai_involved: false,
      approved_by: null,
      edited_before_approval: false,
      label: "Spotter",
    },
    created_at: "2026-05-01T00:00:00Z",
  };
}

describe("W8 MemberAboutMePage (all 8 steps) and Coach ClientBrief components", () => {
  it("walks through all 8 guided steps saving partial PATCH requests with incrementing base_version", async () => {
    const user = userEvent.setup();
    let current = makeEmptyProfile();
    const patches: PatchProfileRequest[] = [];

    let consentSaved: boolean | undefined;
    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(MEMBER_ME)),
      http.patch(`${BASE}/v1/me`, async ({ request }) => {
        const body = (await request.json()) as { ai_planning_consent?: boolean };
        consentSaved = body.ai_planning_consent;
        return HttpResponse.json({
          ...MEMBER_ME,
          actor: { ...MEMBER_ME.actor, ai_planning_consent: body.ai_planning_consent ?? null },
        });
      }),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/profile/options`, () => HttpResponse.json(PROFILE_OPTIONS)),
      http.get(`${BASE}/v1/links/${LINK_ID}/profile`, () => HttpResponse.json(current)),
      http.patch(`${BASE}/v1/links/${LINK_ID}/profile`, async ({ request }) => {
        const body = (await request.json()) as PatchProfileRequest;
        patches.push(body);
        current = {
          ...current,
          version: current.version + 1,
          about: body.about ?? current.about,
          experience_level: body.experience_level ?? current.experience_level,
          training_focus: body.training_focus ?? current.training_focus,
          goals: body.goals ?? current.goals,
          injury_areas: body.injury_areas ?? current.injury_areas,
          injuries: body.injuries ?? current.injuries,
          days_per_week:
            body.days_per_week !== undefined ? body.days_per_week : current.days_per_week,
          session_minutes:
            body.session_minutes !== undefined ? body.session_minutes : current.session_minutes,
          current_routine: body.current_routine ?? current.current_routine,
          equipment: body.equipment ?? current.equipment,
          schedule: body.schedule ?? current.schedule,
          preferences: body.preferences ?? current.preferences,
        };
        return HttpResponse.json(current);
      }),
    );

    setDevToken("dev:amir:amir@example.com:Amir");
    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false } });

    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={["/app/about-me"]}>
          <AuthProvider>
            <Routes>
              <Route path="/app/about-me" element={<MemberAboutMePage />} />
              <Route path="/app" element={<h1>Today Home</h1>} />
            </Routes>
          </AuthProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    // Step 1: About you (shows one-line coach visibility notice)
    expect(await screen.findByText(/Your coach will see these answers/i)).toBeInTheDocument();
    await user.type(
      screen.getByLabelText("Tell us about yourself"),
      "Software engineer returning to lifting",
    );
    await user.click(screen.getByRole("button", { name: "Next" }));

    // Step 2: Experience level
    expect(await screen.findByRole("heading", { name: "Experience level" })).toBeInTheDocument();
    await user.click(screen.getByRole("radio", { name: "Intermediate" }));
    await user.click(screen.getByRole("button", { name: "Next" }));

    // Step 3: Training focus
    expect(await screen.findByRole("heading", { name: "Training focus" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Strength" }));
    await user.click(screen.getByRole("button", { name: "Mobility" }));
    await user.click(screen.getByRole("button", { name: "Next" }));

    // Step 4: Goals
    expect(await screen.findByRole("heading", { name: "Goals" })).toBeInTheDocument();
    await user.type(screen.getByLabelText("What are your main goals?"), "Squat 120 kg pain-free");
    await user.click(screen.getByRole("button", { name: "Next" }));

    // Step 5: Injuries
    expect(
      await screen.findByRole("heading", { name: "Injuries & limitations" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Left knee" }));
    await user.type(screen.getByLabelText("Injury details (optional)"), "Mild patellar soreness");
    await user.click(screen.getByRole("button", { name: "Next" }));

    // Step 6: Current routine
    expect(await screen.findByRole("heading", { name: "Current routine" })).toBeInTheDocument();
    await user.type(screen.getByLabelText("Days per week (0–7)"), "3");
    await user.type(screen.getByLabelText("Session length in minutes (10–240)"), "45");
    await user.type(screen.getByLabelText("What do you do right now?"), "Jog twice a week");
    await user.click(screen.getByRole("button", { name: "Next" }));

    // Step 7: Equipment
    expect(await screen.findByRole("heading", { name: "Equipment" })).toBeInTheDocument();
    await user.type(
      screen.getByLabelText("What equipment do you have access to?"),
      "Commercial gym",
    );
    await user.click(screen.getByRole("button", { name: "Next" }));

    // Step 8: Schedule & preferences
    expect(
      await screen.findByRole("heading", { name: "Schedule & preferences" }),
    ).toBeInTheDocument();
    await user.type(screen.getByLabelText("Preferred training schedule"), "Mon/Wed/Fri 7am");
    await user.type(screen.getByLabelText("Training preferences"), "Short warm-ups");
    await user.click(screen.getByRole("button", { name: "Finish" }));

    // Final AI-assisted planning consent step (W-AI4)
    expect(
      await screen.findByText(
        /Let your coach use AI \(Google Gemini\) to help draft your sessions from these answers\?/i,
      ),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Yes" }));

    await waitFor(() => {
      expect(screen.getByRole("heading", { name: "Today Home" })).toBeInTheDocument();
    });

    expect(consentSaved).toBe(true);
    expect(patches).toHaveLength(8);
    expect(patches.map((p) => p.base_version)).toEqual([0, 1, 2, 3, 4, 5, 6, 7]);
    expect(patches[1]?.experience_level).toBe("intermediate");
    expect(patches[2]?.training_focus).toEqual(["strength", "mobility"]);
    expect(patches[4]?.injury_areas).toEqual(["knee_left"]);
    expect(patches[5]?.days_per_week).toBe(3);
    expect(patches[5]?.session_minutes).toBe(45);
  });

  it("ClientBriefCard and collapsible ClientBriefSidePanel pin injury areas at top", async () => {
    const user = userEvent.setup();
    const filled: ProfileVersion = {
      ...makeEmptyProfile(),
      version: 3,
      about: "Runner adding strength",
      experience_level: "intermediate",
      training_focus: ["strength"],
      injury_areas: ["knee_left"],
      injuries: "Watch deep knee flexion",
      days_per_week: 4,
      session_minutes: 60,
      current_routine: "30km/wk running",
      goals: "Half marathon + stronger legs",
      equipment: "Barbell & dumbbells",
      schedule: "Tue/Thu/Sat",
      missing_fields: [],
    };
    server.use(
      http.get(`${BASE}/v1/profile/options`, () => HttpResponse.json(PROFILE_OPTIONS)),
      http.get(`${BASE}/v1/links/${LINK_ID}/profile`, () => HttpResponse.json(filled)),
    );

    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false } });
    render(
      <QueryClientProvider client={qc}>
        <ClientBriefCard linkId={LINK_ID} />
        <ClientBriefSidePanel linkId={LINK_ID} />
      </QueryClientProvider>,
    );

    expect(await screen.findAllByText("Left knee")).toHaveLength(2);
    expect(screen.getAllByText("Runner adding strength")).toHaveLength(2);

    // Collapsing side panel hides body details while keeping injury areas visible at top.
    await user.click(screen.getByRole("button", { name: "Hide brief" }));
    expect(screen.getByTestId("session-editor-injuries")).toHaveTextContent("Left knee");
    expect(screen.getByRole("button", { name: "Show brief" })).toBeInTheDocument();
  });
});
