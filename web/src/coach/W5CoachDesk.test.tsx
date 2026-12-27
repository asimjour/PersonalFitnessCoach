import { QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { createAppQueryClient } from "../App";
import type { components } from "../api/schema.d.ts";
import { AuthProvider } from "../auth/AuthProvider";
import { setDevToken } from "../lib/storage";
import { CoachDraftsPage } from "./CoachDraftsPage";
import { CoachEscalationsPage } from "./CoachEscalationsPage";
import { CoachTodayPage } from "./CoachTodayPage";

type MeResponse = components["schemas"]["MeResponse"];
type Briefing = components["schemas"]["Briefing"];
type DraftPage = components["schemas"]["DraftPage"];
type EscalationPage = components["schemas"]["EscalationPage"];
type ClientSummaryPage = components["schemas"]["ClientSummaryPage"];

const mswServer = setupServer();

beforeAll(() => mswServer.listen({ onUnhandledRequest: "error" }));
afterEach(() => {
  mswServer.resetHandlers();
  window.sessionStorage.clear();
  window.localStorage.clear();
});
afterAll(() => mswServer.close());

const coachMe: MeResponse = {
  actor: {
    id: "coach-1",
    kind: "human",
    role: "coach",
    display_name: "Sara",
    email: "sara@example.com",
    photo_url: "",
    unit_pref: "kg",
    timezone: "UTC",
    last_active_at: null,
    created_at: "2026-07-01T08:00:00Z",
  },
  coach_profile: {
    actor_id: "coach-1",
    bio: "Strength coach",
    specialties: ["strength"],
    accepting_clients: true,
    max_clients: 20,
    supervisor_id: null,
  },
};

const clientsPage: ClientSummaryPage = {
  items: [
    {
      link_id: "link-1",
      client: {
        id: "client-1",
        kind: "human",
        role: "client",
        display_name: "Amir",
        email: "amir@example.com",
        photo_url: "",
        unit_pref: "kg",
        timezone: "UTC",
        last_active_at: null,
        created_at: "2026-07-01T08:00:00Z",
      },
      coach: { id: "coach-1", display_name: "Sara", kind: "human" },
      started_at: "2026-07-01T08:00:00Z",
      last_active_at: null,
      visible_count: 2,
      hidden_count: 0,
      last_check_in: null,
      low_queue: true,
      inactive: true,
      profile_incomplete: false,
    },
  ],
  next_cursor: null,
};

function renderPage(ui: React.ReactElement, path: string) {
  const qc = createAppQueryClient();
  qc.setDefaultOptions({ queries: { retry: false } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <AuthProvider>
          <Routes>
            <Route path="*" element={ui} />
          </Routes>
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("W5 CoachTodayPage", () => {
  it("renders briefing items in exact server R-B2 order and handles empty & error states", async () => {
    setDevToken("dev:sara");
    mswServer.use(
      http.get("/v1/me", () => HttpResponse.json(coachMe)),
      http.get("/v1/events/cursor", () => HttpResponse.json({ cursor: "" })),
      http.get("/v1/coach/briefing", () =>
        HttpResponse.json<Briefing>({
          generated_at: "2026-07-09T08:00:00Z",
          since: "2026-07-08T08:00:00Z",
          items: [
            {
              kind: "escalation",
              link_id: "link-1",
              client_name: "Amir",
              subject_id: "esc-1",
              summary: "[pain] knee_left",
              occurred_at: "2026-07-09T07:00:00Z",
            },
            {
              kind: "low_queue",
              link_id: "link-1",
              client_name: "Amir",
              subject_id: "link-1",
              summary: "No hidden sessions remaining in queue",
              occurred_at: "2026-07-09T07:30:00Z",
            },
            {
              kind: "inactive_client",
              link_id: "link-1",
              client_name: "Amir",
              subject_id: "link-1",
              summary: "No client activity since 2026-07-01T08:00:00Z",
              occurred_at: "2026-07-01T08:00:00Z",
            },
          ],
          event_counts: { "escalation.opened": 1 },
        }),
      ),
    );

    const r1 = renderPage(<CoachTodayPage />, "/coach");
    expect(await screen.findByText("[pain] knee_left")).toBeInTheDocument();
    const cards = Array.from(document.querySelectorAll("[data-briefing-kind]")).map((el) =>
      el.getAttribute("data-briefing-kind"),
    );
    expect(cards).toEqual(["escalation", "low_queue", "inactive_client"]);
    r1.unmount();

    mswServer.use(
      http.get("/v1/coach/briefing", () =>
        HttpResponse.json<Briefing>({
          generated_at: "2026-07-09T08:00:00Z",
          since: "2026-07-08T08:00:00Z",
          items: [],
          event_counts: {},
        }),
      ),
    );
    const r2 = renderPage(<CoachTodayPage />, "/coach");
    expect(await screen.findByText("All caught up")).toBeInTheDocument();
    r2.unmount();

    mswServer.use(
      http.get("/v1/coach/briefing", () =>
        HttpResponse.json({ error: { code: "internal", message: "oops" } }, { status: 500 }),
      ),
    );
    renderPage(<CoachTodayPage />, "/coach");
    expect(await screen.findByText("Could not load daily briefing")).toBeInTheDocument();
  });
});

describe("W5 CoachDraftsPage", () => {
  it("supports Edit and approve, Reject, and shows R-D4 conflict message on 409", async () => {
    setDevToken("dev:sara");
    let approvedBody: Record<string, unknown> | null = null;
    let rejectedReason: string | null = null;

    mswServer.use(
      http.get("/v1/me", () => HttpResponse.json(coachMe)),
      http.get("/v1/events/cursor", () => HttpResponse.json({ cursor: "" })),
      http.get("/v1/clients", () => HttpResponse.json(clientsPage)),
      http.get("/v1/drafts", () =>
        HttpResponse.json<DraftPage>({
          items: [
            {
              id: "draft-1",
              link_id: "link-1",
              created_by: "asst-1",
              kind: "video_comment",
              target_id: "thread-1",
              payload: {
                video_id: "vid-1",
                timestamp_ms: 1500,
                body: "Initial AI draft",
              } as unknown as Record<string, never>,
              rationale: "Form check comment",
              status: "pending",
              created_at: "2026-07-09T07:00:00Z",
              decided_by: null,
              decided_at: null,
              published_id: null,
            },
            {
              id: "draft-conflict",
              link_id: "link-1",
              created_by: "asst-1",
              kind: "message",
              target_id: null,
              payload: { body: "Stale draft" } as unknown as Record<string, never>,
              rationale: "Auto message",
              status: "pending",
              created_at: "2026-07-09T07:01:00Z",
              decided_by: null,
              decided_at: null,
              published_id: null,
            },
          ],
          next_cursor: null,
        }),
      ),
      http.post("/v1/drafts/draft-1/approve", async ({ request }) => {
        approvedBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({
          draft: { id: "draft-1", status: "approved" },
          published: {},
        });
      }),
      http.post("/v1/drafts/draft-conflict/approve", () =>
        HttpResponse.json(
          { error: { code: "conflict", message: "target closed" } },
          { status: 409 },
        ),
      ),
      http.post("/v1/drafts/draft-conflict/reject", async ({ request }) => {
        const body = (await request.json()) as { reason?: string };
        rejectedReason = body.reason ?? "";
        return HttpResponse.json({ id: "draft-conflict", status: "rejected" });
      }),
    );

    renderPage(<CoachDraftsPage />, "/coach/drafts");
    expect(await screen.findByText("Initial AI draft")).toBeInTheDocument();
    expect(screen.getByText("Amir")).toBeInTheDocument();

    // Edit and approve draft-1
    fireEvent.click(screen.getAllByRole("button", { name: "Edit and approve" })[0]!);
    fireEvent.change(screen.getByLabelText("Edit comment"), {
      target: { value: "Edited by Sara" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save and approve" }));
    await waitFor(() => {
      expect(approvedBody).toEqual({
        payload: {
          body: "Edited by Sara",
          video_id: "vid-1",
          timestamp_ms: 1500,
        },
      });
    });

    // Trigger 409 on draft-conflict -> R-D4 message shown -> then reject with reason.
    fireEvent.click(screen.getAllByRole("button", { name: "Approve" })[1]!);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "This can no longer be applied; reject it.",
    );
    fireEvent.change(screen.getAllByLabelText("Reject reason (optional)")[1]!, {
      target: { value: "No longer needed" },
    });
    fireEvent.click(screen.getAllByRole("button", { name: "Reject" })[1]!);
    await waitFor(() => {
      expect(rejectedReason).toBe("No longer needed");
    });
  });
});

describe("W5 CoachEscalationsPage", () => {
  it("acknowledges and resolves an escalation with required resolution note", async () => {
    setDevToken("dev:sara");
    const patches: Array<Record<string, unknown>> = [];

    mswServer.use(
      http.get("/v1/me", () => HttpResponse.json(coachMe)),
      http.get("/v1/events/cursor", () => HttpResponse.json({ cursor: "" })),
      http.get("/v1/clients", () => HttpResponse.json(clientsPage)),
      http.get("/v1/escalations", () =>
        HttpResponse.json<EscalationPage>({
          items: [
            {
              id: "esc-1",
              link_id: "link-1",
              reason: "pain",
              assignee_id: "coach-1",
              source_type: "check_in",
              source_id: "ci-1",
              note: "Pain reported: knee_left",
              status: "open",
              resolved_by: null,
              resolution_note: "",
              created_at: "2026-07-09T07:00:00Z",
              updated_at: "2026-07-09T07:00:00Z",
            },
          ],
          next_cursor: null,
        }),
      ),
      http.patch("/v1/escalations/esc-1", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        patches.push(body);
        return HttpResponse.json({ id: "esc-1", status: body.status });
      }),
    );

    renderPage(<CoachEscalationsPage />, "/coach/escalations");
    expect(await screen.findByText("Pain reported: knee_left")).toBeInTheDocument();

    // Resolve button stays disabled while note is empty.
    const resolveBtn = screen.getByRole("button", { name: "Resolve" });
    expect(resolveBtn).toBeDisabled();

    // Acknowledge
    fireEvent.click(screen.getByRole("button", { name: "Acknowledge" }));
    await waitFor(() => {
      expect(patches[0]).toEqual({ status: "acknowledged" });
    });

    // Fill note & Resolve
    fireEvent.change(screen.getByLabelText("Resolution note (required)"), {
      target: { value: "Swapped squats for box squats" },
    });
    expect(resolveBtn).not.toBeDisabled();
    fireEvent.click(resolveBtn);
    await waitFor(() => {
      expect(patches[1]).toEqual({
        status: "resolved",
        resolution_note: "Swapped squats for box squats",
      });
    });
  });
});
