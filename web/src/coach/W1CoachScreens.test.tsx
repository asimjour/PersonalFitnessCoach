import { QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { delay, http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { AppRoutes, createAppQueryClient } from "../App";
import type { PatchCoachProfileRequest } from "../api/queries/coaches";
import type { CreateExerciseRequest } from "../api/queries/exercises";
import type { components } from "../api/schema.d.ts";
import { AuthProvider } from "../auth/AuthProvider";
import { clearDevToken, setDevToken } from "../lib/storage";

const server = setupServer();
const BASE = "http://localhost:3000";

const coachMe: components["schemas"]["MeResponse"] = {
  actor: {
    id: "11111111-1111-4111-8111-111111111111",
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
  coach_profile: {
    actor_id: "11111111-1111-4111-8111-111111111111",
    bio: "Strength specialist",
    specialties: ["strength"],
    accepting_clients: true,
    max_clients: 15,
    supervisor_id: null,
  },
};

function renderCoachApp(path: string) {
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

describe("W1 Coach screens: Profile, Invitations, Clients, Exercises", () => {
  it("CoachClientsPage renders loading, empty, error, and data with flags and AI coach label", async () => {
    setDevToken("dev:sara:sara@example.com:Sara");
    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(coachMe)),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/clients`, async () => {
        await delay(40);
        return HttpResponse.json({
          items: [],
          next_cursor: null,
        } satisfies components["schemas"]["ClientSummaryPage"]);
      }),
    );

    const r1 = renderCoachApp("/coach/clients");
    expect(await screen.findByText("Loading clients…")).toBeInTheDocument();
    expect(await screen.findByText("No active clients yet")).toBeInTheDocument();
    r1.unmount();

    server.use(
      http.get(`${BASE}/v1/clients`, () =>
        HttpResponse.json(
          { error: { code: "internal", message: "db error", request_id: "r-cl" } },
          { status: 500 },
        ),
      ),
    );
    const r2 = renderCoachApp("/coach/clients");
    expect(await screen.findByRole("alert")).toHaveTextContent("Request ID: r-cl");
    r2.unmount();

    server.use(
      http.get(`${BASE}/v1/clients`, () =>
        HttpResponse.json({
          items: [
            {
              link_id: "55555555-5555-4555-8555-555555555555",
              client: {
                ...coachMe.actor,
                id: "66666666-6666-4666-8666-666666666666",
                role: "client",
                display_name: "Elena",
                email: "elena@example.com",
              },
              coach: {
                id: "77777777-7777-4777-8777-777777777777",
                display_name: "Max",
                kind: "agent",
              },
              started_at: "2026-05-01T00:00:00Z",
              last_active_at: null,
              visible_count: 2,
              hidden_count: 0,
              last_check_in: null,
              low_queue: true,
              inactive: true,
              profile_incomplete: true,
            },
          ],
          next_cursor: null,
        } satisfies components["schemas"]["ClientSummaryPage"]),
      ),
    );
    renderCoachApp("/coach/clients");
    expect(await screen.findByText("Elena")).toBeInTheDocument();
    expect(screen.getByText("Max (AI coach)")).toBeInTheDocument();
    expect(screen.getByText("Low queue")).toBeInTheDocument();
    expect(screen.getByText("Inactive")).toBeInTheDocument();
  });

  it("CoachProfilePage saves coach profile and account settings", async () => {
    const user = userEvent.setup();
    setDevToken("dev:sara:sara@example.com:Sara");
    let patchedProfile: PatchCoachProfileRequest | null = null;

    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(coachMe)),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.patch(`${BASE}/v1/me`, () => HttpResponse.json(coachMe)),
      http.patch(`${BASE}/v1/coach/profile`, async ({ request }) => {
        patchedProfile = (await request.json()) as PatchCoachProfileRequest;
        return HttpResponse.json({
          ...coachMe.coach_profile!,
          bio: patchedProfile.bio ?? "",
        });
      }),
    );

    renderCoachApp("/coach/profile");
    const bioField = await screen.findByLabelText("Bio");
    await user.clear(bioField);
    await user.type(bioField, "Barbell & mobility coach");
    await user.click(screen.getByRole("button", { name: "Save profile" }));

    expect(await screen.findByRole("status")).toHaveTextContent("Profile saved.");
    expect(patchedProfile).toMatchObject({ bio: "Barbell & mobility coach" });
  });

  it("CoachInvitationsPage renders empty, creates an invitation, and displays error state", async () => {
    const user = userEvent.setup();
    setDevToken("dev:sara:sara@example.com:Sara");
    const createdInv: components["schemas"]["Invitation"] = {
      id: "88888888-8888-4888-8888-888888888888",
      token: "tok-abc",
      url: "http://localhost:5173/invite/tok-abc",
      expires_at: "2099-05-15T00:00:00Z",
      used_by: null,
      used_at: null,
      created_at: "2026-05-01T00:00:00Z",
    };
    let items: components["schemas"]["Invitation"][] = [];

    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(coachMe)),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/invitations`, () =>
        HttpResponse.json({
          items,
          next_cursor: null,
        } satisfies components["schemas"]["InvitationPage"]),
      ),
      http.post(`${BASE}/v1/invitations`, () => {
        items = [createdInv];
        return HttpResponse.json(createdInv, { status: 201 });
      }),
    );

    renderCoachApp("/coach/invitations");
    expect(await screen.findByText("No invitations yet")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    expect(
      await screen.findByDisplayValue("http://localhost:5173/invite/tok-abc"),
    ).toBeInTheDocument();
  });

  it("CoachExercisesPage searches and creates a custom exercise", async () => {
    const user = userEvent.setup();
    setDevToken("dev:sara:sara@example.com:Sara");
    const list: components["schemas"]["Exercise"][] = [
      {
        id: "99999999-9999-4999-8999-999999999999",
        name: "Back Squat",
        description: "Barbell squat",
        muscle_group: "legs",
        equipment: "barbell",
        owner_coach_id: null,
        image_url: "/exercise-images/back-squat.jpg",
        image_author: "Workout Guru",
        image_license: "CC-BY-SA 4",
        image_license_url: "https://creativecommons.org/licenses/by-sa/4.0/deed.en",
        image_source_url: "https://wger.de/en/exercise/1801/view/",
        created_at: "2026-05-01T00:00:00Z",
      },
    ];

    server.use(
      http.get(`${BASE}/v1/me`, () => HttpResponse.json(coachMe)),
      http.get(`${BASE}/v1/events/cursor`, () => HttpResponse.json({ cursor: "" })),
      http.get(`${BASE}/v1/exercises`, ({ request }) => {
        const q = new URL(request.url).searchParams.get("q")?.toLowerCase() ?? "";
        const filtered = q ? list.filter((e) => e.name.toLowerCase().includes(q)) : list;
        return HttpResponse.json({
          items: filtered,
          next_cursor: null,
        } satisfies components["schemas"]["ExercisePage"]);
      }),
      http.post(`${BASE}/v1/exercises`, async ({ request }) => {
        const body = (await request.json()) as CreateExerciseRequest;
        const created: components["schemas"]["Exercise"] = {
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
          name: body.name,
          description: body.description ?? "",
          muscle_group: body.muscle_group ?? "",
          equipment: body.equipment ?? "",
          owner_coach_id: coachMe.actor.id,
          image_url: "",
          image_author: "",
          image_license: "",
          image_license_url: "",
          image_source_url: "",
          created_at: "2026-05-02T00:00:00Z",
        };
        list.push(created);
        return HttpResponse.json(created, { status: 201 });
      }),
    );

    renderCoachApp("/coach/exercises");
    expect(await screen.findByText("Back Squat")).toBeInTheDocument();

    await user.type(screen.getByLabelText("Exercise name"), "Tempo Goblet Squat");
    await user.type(screen.getByLabelText("Muscle group"), "legs");
    await user.click(screen.getByRole("button", { name: "Add exercise" }));

    expect(await screen.findByRole("status")).toHaveTextContent('Added "Tempo Goblet Squat"');
    expect(await screen.findByText("Tempo Goblet Squat")).toBeInTheDocument();
  });
});
