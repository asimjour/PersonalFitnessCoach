import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { createAppQueryClient } from "../App";
import { AuthProvider } from "../auth/AuthProvider";
import type { components } from "../api/schema.d.ts";
import { clearDevToken, setDevToken } from "../lib/storage";
import { MePage } from "../member/MePage";
import { MemberTodayPage } from "../member/MemberTodayPage";
import { CoachProfilePage } from "./CoachProfilePage";
import { CoachProposalsSection } from "./CoachProposalsSection";
import { CoachQueueTab } from "./CoachQueueTab";

type Session = components["schemas"]["Session"];
type MeResponse = components["schemas"]["MeResponse"];
type ProfileVersion = components["schemas"]["ProfileVersion"];

const BASE = "http://localhost:3000";
const LINK_ID = "88888888-8888-4888-8888-888888888888";
const PROPOSAL_ID = "77777777-7777-4777-8777-777777777777";
const COACH_ID = "22222222-2222-4222-8222-222222222222";
const CLIENT_ID = "11111111-1111-4111-8111-111111111111";

const DEFAULT_TEMPLATE = "Prioritize compound movements and safe progression.";

const COACH_ME: MeResponse = {
  actor: {
    id: COACH_ID,
    kind: "human",
    role: "coach",
    display_name: "Sara",
    email: "sara@example.com",
    photo_url: "",
    unit_pref: "kg",
    timezone: "UTC",
    ai_planning_consent: null,
    last_active_at: null,
    created_at: "2026-05-01T00:00:00Z",
  },
  coach_profile: {
    actor_id: COACH_ID,
    bio: "Strength coach",
    specialties: ["strength"],
    accepting_clients: true,
    max_clients: 20,
    supervisor_id: null,
    ai_instructions: "",
    default_ai_instructions: DEFAULT_TEMPLATE,
  },
};

function makeMemberMe(consent: boolean | null): MeResponse {
  return {
    actor: {
      id: CLIENT_ID,
      kind: "human",
      role: "client",
      display_name: "Amir",
      email: "amir@example.com",
      photo_url: "",
      unit_pref: "kg",
      timezone: "UTC",
      ai_planning_consent: consent,
      last_active_at: null,
      created_at: "2026-05-01T00:00:00Z",
    },
    link: {
      id: LINK_ID,
      coach: COACH_ME.actor,
      client: {
        id: CLIENT_ID,
        kind: "human",
        role: "client",
        display_name: "Amir",
        email: "amir@example.com",
        photo_url: "",
        unit_pref: "kg",
        timezone: "UTC",
        ai_planning_consent: consent,
        last_active_at: null,
        created_at: "2026-05-01T00:00:00Z",
      },
      status: "active",
      source: "picked",
      started_at: "2026-05-01T00:00:00Z",
      ended_at: null,
    },
  };
}

function makeProposal(overrides: Partial<Session> = {}): Session {
  return {
    id: PROPOSAL_ID,
    link_id: LINK_ID,
    position: 0,
    title: "AI Upper Strength",
    notes: "Warm up shoulders before pressing.",
    status: "proposed",
    visible_from: null,
    completed_at: null,
    ai_rationale: "Avoids overhead strain while building upper-back volume.",
    ai_model: "fake-deterministic",
    ai_context: {
      profile: { goals: "Stronger upper body", injury_areas: ["shoulder_left"] },
      coach_instructions: DEFAULT_TEMPLATE,
      client_instructions: "Keep under 45 minutes.",
      recent_history: [],
      queued_sessions: [],
      exercise_library: [{ id: "e1", name: "Dumbbell Bench Press" }],
      note: "Upper body focus",
    },
    ai_requested_by: COACH_ID,
    exercises: [
      {
        id: "pe-1",
        position: 1,
        target_sets: 3,
        target_reps: "8",
        target_weight_kg: 40,
        rest_seconds: 90,
        notes: "Controlled tempo",
        exercise: {
          id: "ex-1",
          name: "Dumbbell Bench Press",
          muscle_group: "chest",
          image_url: "",
          image_author: "",
          image_license: "",
          image_license_url: "",
          image_source_url: "",
        },
      },
    ],
    provenance: {
      author: {
        id: "00000000-0000-4000-8000-00000000a101",
        display_name: "Spotter AI",
        kind: "agent",
      },
      ai_involved: true,
      approved_by: null,
      edited_before_approval: false,
      label: "Spotter AI (AI coach)",
    },
    ...overrides,
  };
}

const COMPLETE_PROFILE: ProfileVersion = {
  version: 2,
  about: "Desk worker",
  experience_level: "intermediate",
  training_focus: ["strength"],
  injury_areas: [],
  days_per_week: 3,
  session_minutes: 45,
  current_routine: "Full body 3x/wk",
  goals: "Strength",
  injuries: "None",
  equipment: "Gym",
  schedule: "Mon/Wed/Fri",
  preferences: "Compound lifts",
  summary: "",
  missing_fields: [],
  provenance: {
    author: { id: CLIENT_ID, display_name: "Amir", kind: "human" },
    ai_involved: false,
    approved_by: null,
    edited_before_approval: false,
    label: "Amir",
  },
  created_at: "2026-05-01T00:00:00Z",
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

describe("W12 AI session proposals screens", () => {
  it("CoachProposalsSection disables propose when client has no consent", async () => {
    server.use(
      http.get(`${BASE}/v1/links/${LINK_ID}/sessions`, () => HttpResponse.json({ items: [] })),
      http.get(`${BASE}/v1/links/${LINK_ID}/ai-instructions`, () =>
        HttpResponse.json({ text: "", updated_at: null, updated_by: null, updated_by_name: "" }),
      ),
    );

    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false } });
    render(
      <QueryClientProvider client={qc}>
        <CoachProposalsSection
          linkId={LINK_ID}
          unit="kg"
          timezone="UTC"
          clientConsent={false}
          onEditProposal={vi.fn()}
        />
      </QueryClientProvider>,
    );

    expect(
      await screen.findByText(/This client hasn't allowed AI-assisted planning/i),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Propose a session" })).toBeDisabled();
  });

  it("CoachProposalsSection saves client AI instructions, proposes with generating state, shows disclosure, regenerates, accepts, and discards", async () => {
    const user = userEvent.setup();
    let proposals: Session[] = [];
    let savedInstr = "";
    let resolvePropose!: () => void;
    let regenerateNoteSeen = "";
    let acceptedId = "";
    let discardedId = "";

    server.use(
      http.get(`${BASE}/v1/links/${LINK_ID}/sessions`, () =>
        HttpResponse.json({ items: proposals }),
      ),
      http.get(`${BASE}/v1/links/${LINK_ID}/ai-instructions`, () =>
        HttpResponse.json({
          text: savedInstr,
          updated_at: savedInstr ? "2026-05-02T10:00:00Z" : null,
          updated_by: savedInstr ? COACH_ID : null,
          updated_by_name: savedInstr ? "Sara" : "",
        }),
      ),
      http.put(`${BASE}/v1/links/${LINK_ID}/ai-instructions`, async ({ request }) => {
        const body = (await request.json()) as { text: string };
        savedInstr = body.text;
        return HttpResponse.json({
          text: savedInstr,
          updated_at: "2026-05-02T10:00:00Z",
          updated_by: COACH_ID,
          updated_by_name: "Sara",
        });
      }),
      http.post(`${BASE}/v1/links/${LINK_ID}/session-proposals`, async () => {
        await new Promise<void>((r) => {
          resolvePropose = r;
        });
        const created = makeProposal();
        proposals = [created];
        return HttpResponse.json(created, { status: 201 });
      }),
      http.post(`${BASE}/v1/sessions/${PROPOSAL_ID}/regenerate`, async ({ request }) => {
        const body = (await request.json()) as { note?: string };
        regenerateNoteSeen = body.note ?? "";
        const updated = makeProposal({ title: "AI Lower Strength" });
        proposals = [updated];
        return HttpResponse.json(updated);
      }),
      http.post(`${BASE}/v1/sessions/${PROPOSAL_ID}/accept`, () => {
        acceptedId = PROPOSAL_ID;
        proposals = [];
        return HttpResponse.json(makeProposal({ status: "queued", position: 1 }));
      }),
      http.delete(`${BASE}/v1/sessions/${PROPOSAL_ID}`, () => {
        discardedId = PROPOSAL_ID;
        proposals = [];
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const onEdit = vi.fn();
    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false } });
    render(
      <QueryClientProvider client={qc}>
        <CoachProposalsSection
          linkId={LINK_ID}
          unit="kg"
          timezone="UTC"
          clientConsent={true}
          onEditProposal={onEdit}
        />
      </QueryClientProvider>,
    );

    // Save client-specific AI instructions
    const instrBox = await screen.findByLabelText("Client AI instructions");
    await user.type(instrBox, "Keep under 45 minutes.");
    await user.click(screen.getByRole("button", { name: "Save instructions" }));
    expect(await screen.findByText("Client AI instructions saved.")).toBeInTheDocument();
    expect(await screen.findByText(/Last updated by Sara/i)).toBeInTheDocument();

    // Propose with note and verify generating progress state
    await user.click(screen.getByRole("button", { name: "Propose a session" }));
    await user.type(screen.getByLabelText("Optional note for this proposal"), "Upper body focus");
    await user.click(screen.getByRole("button", { name: "Generate proposal" }));
    expect(
      await screen.findByText(/Generating session proposal… this can take up to 40 seconds/i),
    ).toBeInTheDocument();

    resolvePropose();
    expect(await screen.findByText("AI Upper Strength")).toBeInTheDocument();
    expect(screen.getByText(/Avoids overhead strain/i)).toBeInTheDocument();

    // Open "View what was sent" disclosure
    await user.click(screen.getByText("View what was sent"));
    expect(screen.getByText(/Stronger upper body/i)).toBeInTheDocument();
    expect(screen.getByText(/Upper body focus/i)).toBeInTheDocument();

    // Edit callback
    await user.click(screen.getByRole("button", { name: "Edit proposal AI Upper Strength" }));
    expect(onEdit).toHaveBeenCalledWith(expect.objectContaining({ id: PROPOSAL_ID }));

    // Regenerate with note
    await user.click(screen.getByRole("button", { name: "Regenerate AI Upper Strength" }));
    await user.type(
      screen.getByLabelText("Note for regenerated proposal (optional)"),
      "Switch to lower body",
    );
    await user.click(screen.getByRole("button", { name: "Confirm regenerate" }));
    expect(await screen.findByText("AI Lower Strength")).toBeInTheDocument();
    expect(regenerateNoteSeen).toBe("Switch to lower body");

    // Add to queue
    await user.click(screen.getByRole("button", { name: "Add to queue: AI Lower Strength" }));
    await waitFor(() => expect(acceptedId).toBe(PROPOSAL_ID));

    // Re-seed one proposal to verify Discard
    proposals = [makeProposal({ title: "AI Discard Me" })];
    await qc.invalidateQueries({ queryKey: ["links", LINK_ID, "sessions"] });
    expect(await screen.findByText("AI Discard Me")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Discard AI Discard Me" }));
    await waitFor(() => expect(discardedId).toBe(PROPOSAL_ID));
  });

  it("CoachProfilePage prefills AI instructions with default template when empty and saves updates", async () => {
    const user = userEvent.setup();
    let savedAIInstructions = "";

    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(COACH_ME)),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.patch(`${BASE}/v1/me`, () => HttpResponse.json(COACH_ME)),
      http.patch(`${BASE}/v1/coach/profile`, async ({ request }) => {
        const body = (await request.json()) as { ai_instructions?: string };
        savedAIInstructions = body.ai_instructions ?? "";
        return HttpResponse.json({
          ...COACH_ME.coach_profile!,
          ai_instructions: savedAIInstructions,
        });
      }),
    );

    setDevToken("dev:sara:sara@example.com:Sara");
    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={["/coach/profile"]}>
          <AuthProvider>
            <CoachProfilePage />
          </AuthProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    const textarea = (await screen.findByLabelText("AI instructions")) as HTMLTextAreaElement;
    await waitFor(() => {
      expect(textarea.value).toBe(DEFAULT_TEMPLATE);
    });

    await user.clear(textarea);
    await user.type(textarea, "Always include core stability work.");
    await user.click(screen.getByRole("button", { name: "Save profile" }));

    expect(await screen.findByText("Profile saved.")).toBeInTheDocument();
    expect(savedAIInstructions).toBe("Always include core stability work.");

    await user.click(screen.getByRole("button", { name: "Reset to default template" }));
    expect(textarea.value).toBe(DEFAULT_TEMPLATE);
  });

  it("MemberTodayPage shows AI consent card when About you is done and consent is null", async () => {
    const user = userEvent.setup();
    let currentMe = makeMemberMe(null);

    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(currentMe)),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/me/sessions`, () =>
        HttpResponse.json({ sessions: [], next_reveal_at: null }),
      ),
      http.get(`${BASE}/v1/time`, () => HttpResponse.json({ now: "2026-05-02T10:00:00Z" })),
      http.get(`${BASE}/v1/links/${LINK_ID}/profile`, () => HttpResponse.json(COMPLETE_PROFILE)),
      http.patch(`${BASE}/v1/me`, async ({ request }) => {
        const body = (await request.json()) as { ai_planning_consent?: boolean };
        currentMe = makeMemberMe(body.ai_planning_consent ?? null);
        return HttpResponse.json(currentMe);
      }),
    );

    setDevToken("dev:amir:amir@example.com:Amir");
    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={["/app"]}>
          <AuthProvider>
            <Routes>
              <Route path="/app" element={<MemberTodayPage />} />
            </Routes>
          </AuthProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(
      await screen.findByText(
        /Let your coach use AI \(Google Gemini\) to help draft your sessions from these answers\?/i,
      ),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "No" }));
    await waitFor(() => {
      expect(
        screen.queryByText(/Let your coach use AI \(Google Gemini\)/i),
      ).not.toBeInTheDocument();
    });
  });

  it("MePage toggles AI-assisted planning consent", async () => {
    const user = userEvent.setup();
    let currentMe = makeMemberMe(false);

    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(currentMe)),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/links/${LINK_ID}/profile`, () => HttpResponse.json(COMPLETE_PROFILE)),
      http.get(`${BASE}/v1/profile/options`, () =>
        HttpResponse.json({ experience_levels: [], training_focuses: [], injury_areas: [] }),
      ),
      http.patch(`${BASE}/v1/me`, async ({ request }) => {
        const body = (await request.json()) as { ai_planning_consent?: boolean };
        currentMe = makeMemberMe(body.ai_planning_consent ?? false);
        return HttpResponse.json(currentMe);
      }),
    );

    setDevToken("dev:amir:amir@example.com:Amir");
    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={["/app/me"]}>
          <AuthProvider>
            <MePage />
          </AuthProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    const toggle = (await screen.findByLabelText(
      /Let my coach use AI \(Google Gemini\) to help draft my sessions/i,
    )) as HTMLInputElement;
    expect(toggle.checked).toBe(false);

    await user.click(toggle);
    expect(await screen.findByText("AI-assisted planning allowed.")).toBeInTheDocument();
    expect(toggle.checked).toBe(true);
  });

  it("hides 'View what was sent' on accepted sessions in CoachQueueTab (R-AI7)", async () => {
    const acceptedSession = makeProposal({
      status: "queued",
      position: 1,
      visibility: "visible",
      ai_context: undefined,
      provenance: {
        author: {
          id: "00000000-0000-4000-8000-00000000a101",
          display_name: "Spotter AI",
          kind: "agent",
        },
        ai_involved: true,
        approved_by: { id: COACH_ID, display_name: "Sara" },
        edited_before_approval: false,
        label: "Drafted by AI, approved by Sara",
      },
    });

    server.use(
      http.get(`${BASE}/v1/clients`, () => HttpResponse.json({ items: [], next_cursor: null })),
      http.get(`${BASE}/v1/links/${LINK_ID}/ai-instructions`, () =>
        HttpResponse.json({ text: "", updated_at: null, updated_by: null, updated_by_name: "" }),
      ),
      http.get(`${BASE}/v1/links/${LINK_ID}/sessions`, ({ request }) => {
        const status = new URL(request.url).searchParams.get("status");
        return HttpResponse.json({
          items: status === "proposed" ? [] : [acceptedSession],
        });
      }),
    );

    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false } });
    render(
      <QueryClientProvider client={qc}>
        <CoachQueueTab
          linkId={LINK_ID}
          unit="kg"
          timezone="UTC"
          canManageProposals={true}
          clientConsent={true}
        />
      </QueryClientProvider>,
    );

    expect(await screen.findByText("#1 AI Upper Strength")).toBeInTheDocument();
    expect(screen.getByText("Drafted by AI, approved by Sara")).toBeInTheDocument();
    expect(screen.queryByText("View what was sent")).not.toBeInTheDocument();
  });
});
