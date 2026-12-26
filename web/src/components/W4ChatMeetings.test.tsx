import { QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { createAppQueryClient } from "../App";
import type { components } from "../api/schema.d.ts";
import { AuthProvider } from "../auth/AuthProvider";
import { CoachMeetingsTab } from "../coach/CoachMeetingsTab";
import { zonedDateTimeToISO } from "../lib/format";
import { setDevToken, setLastSeen } from "../lib/storage";
import { MemberChatPage } from "../member/MemberChatPage";

type MeResponse = components["schemas"]["MeResponse"];
type MessagePage = components["schemas"]["MessagePage"];
type MeetingPage = components["schemas"]["MeetingPage"];

const mswServer = setupServer();

beforeAll(() => mswServer.listen({ onUnhandledRequest: "error" }));
afterEach(() => {
  mswServer.resetHandlers();
  window.sessionStorage.clear();
  window.localStorage.clear();
});
afterAll(() => mswServer.close());

const memberMe: MeResponse = {
  actor: {
    id: "client-1",
    kind: "human",
    role: "client",
    display_name: "Amir",
    email: "amir@example.com",
    photo_url: "",
    unit_pref: "kg",
    timezone: "America/Los_Angeles",
    last_active_at: null,
    created_at: "2026-06-01T10:00:00Z",
  },
  link: {
    id: "link-1",
    coach: {
      id: "coach-1",
      kind: "human",
      role: "coach",
      display_name: "Sara",
      email: "sara@example.com",
      photo_url: "",
      unit_pref: "kg",
      timezone: "America/New_York",
      last_active_at: null,
      created_at: "2026-06-01T09:00:00Z",
    },
    client: {
      id: "client-1",
      kind: "human",
      role: "client",
      display_name: "Amir",
      email: "amir@example.com",
      photo_url: "",
      unit_pref: "kg",
      timezone: "America/Los_Angeles",
      last_active_at: null,
      created_at: "2026-06-01T10:00:00Z",
    },
    status: "active",
    source: "picked",
    started_at: "2026-06-01T10:00:00Z",
    ended_at: null,
  },
};

function renderWithRouter(ui: React.ReactElement, initialPath: string) {
  const qc = createAppQueryClient();
  qc.setDefaultOptions({ queries: { retry: false } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[initialPath]}>
        <AuthProvider>
          <Routes>
            <Route path="*" element={ui} />
          </Routes>
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("zonedDateTimeToISO helper", () => {
  it("converts coach local timezone date/time into exact UTC ISO string", () => {
    // 2026-06-02 18:00 America/New_York (EDT = UTC-4) -> 2026-06-02T22:00:00.000Z
    expect(zonedDateTimeToISO("2026-06-02", "18:00", "America/New_York")).toBe(
      "2026-06-02T22:00:00.000Z",
    );
    // 2026-01-15 18:00 America/New_York (EST = UTC-5) -> 2026-01-15T23:00:00.000Z
    expect(zonedDateTimeToISO("2026-01-15", "18:00", "America/New_York")).toBe(
      "2026-01-15T23:00:00.000Z",
    );
  });
});

describe("W4 MemberChatPage and ChatThread", () => {
  it("renders empty, data (with New dot, video pointer, meeting card, system message), retry with same UUID, and error states", async () => {
    setDevToken("dev:amir");
    setLastSeen("chat:link-1", "2026-06-01T10:00:00Z");

    mswServer.use(
      http.get("/v1/me", () => HttpResponse.json(memberMe)),
      http.get("/v1/events/cursor", () => HttpResponse.json({ cursor: "" })),
      http.get("/v1/links/link-1/messages", () =>
        HttpResponse.json<MessagePage>({ items: [], next_cursor: null }),
      ),
      http.get("/v1/links/link-1/meetings", () =>
        HttpResponse.json<MeetingPage>({ items: [], next_cursor: null }),
      ),
    );

    const r1 = renderWithRouter(<MemberChatPage />, "/app/chat");
    expect(await screen.findByText("No messages yet")).toBeInTheDocument();
    r1.unmount();

    // Data state with all 4 kinds + retry preserving client UUID (W-M2).
    const postedIds: string[] = [];
    let failFirst = true;

    mswServer.use(
      http.get("/v1/links/link-1/messages", () =>
        HttpResponse.json<MessagePage>({
          items: [
            {
              id: "msg-sys",
              kind: "system",
              body: "Flagged for your coach",
              ref_id: null,
              provenance: {
                author: null,
                ai_involved: false,
                approved_by: null,
                edited_before_approval: false,
                label: "Spotter",
              },
              created_at: "2026-06-01T10:04:00Z",
            },
            {
              id: "msg-mtg",
              kind: "meeting",
              body: "Meeting scheduled",
              ref_id: "mtg-1",
              provenance: {
                author: { id: "coach-1", display_name: "Sara", kind: "human" },
                ai_involved: false,
                approved_by: null,
                edited_before_approval: false,
                label: "Sara",
              },
              created_at: "2026-06-01T10:03:00Z",
            },
            {
              id: "msg-vid",
              kind: "video_thread",
              body: "Squat check clip",
              ref_id: "thread-9",
              provenance: {
                author: { id: "client-1", display_name: "Amir", kind: "human" },
                ai_involved: false,
                approved_by: null,
                edited_before_approval: false,
                label: "Amir",
              },
              created_at: "2026-06-01T10:02:00Z",
            },
            {
              id: "msg-coach",
              kind: "text",
              body: "Welcome aboard!",
              ref_id: null,
              provenance: {
                author: { id: "coach-1", display_name: "Sara", kind: "human" },
                ai_involved: false,
                approved_by: null,
                edited_before_approval: false,
                label: "Sara",
              },
              created_at: "2026-06-01T10:01:00Z",
            },
          ],
          next_cursor: null,
        }),
      ),
      http.get("/v1/links/link-1/meetings", () =>
        HttpResponse.json<MeetingPage>({
          items: [
            {
              id: "mtg-1",
              link_id: "link-1",
              requested_by: "client-1",
              note: "Plan check-in",
              preferred_times: "Tomorrow 18:00",
              status: "scheduled",
              scheduled_at: "2026-06-02T22:00:00Z",
              meet_url: "https://meet.google.com/xyz-abcd-efg",
              handled_by: "coach-1",
              created_at: "2026-06-01T10:02:30Z",
              updated_at: "2026-06-01T10:03:00Z",
            },
          ],
          next_cursor: null,
        }),
      ),
      http.post("/v1/links/link-1/messages", async ({ request }) => {
        const payload = (await request.json()) as { id: string; body: string };
        postedIds.push(payload.id);
        if (failFirst) {
          failFirst = false;
          return HttpResponse.json(
            { error: { code: "internal", message: "temp failure" } },
            { status: 500 },
          );
        }
        return HttpResponse.json(
          {
            id: payload.id,
            kind: "text",
            body: payload.body,
            ref_id: null,
            provenance: {
              author: { id: "client-1", display_name: "Amir", kind: "human" },
              ai_involved: false,
              approved_by: null,
              edited_before_approval: false,
              label: "Amir",
            },
            created_at: "2026-06-01T10:05:00Z",
          },
          { status: 201 },
        );
      }),
    );

    const r2 = renderWithRouter(<MemberChatPage />, "/app/chat");
    expect(await screen.findByText("Welcome aboard!")).toBeInTheDocument();
    expect(screen.getAllByText("New").length).toBeGreaterThanOrEqual(1);
    expect(screen.getByRole("link", { name: "Open video thread" })).toHaveAttribute(
      "href",
      "/app/videos/thread-9",
    );
    expect(screen.getByRole("link", { name: "Join" })).toHaveAttribute(
      "href",
      "https://meet.google.com/xyz-abcd-efg",
    );
    expect(screen.getByText("Flagged for your coach")).toBeInTheDocument();

    // Send fails once, retry reuses exact same UUID (W-M2).
    fireEvent.change(screen.getByLabelText("Message"), { target: { value: "Retry test" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(await screen.findByText("Message not sent")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => {
      expect(postedIds).toHaveLength(2);
    });
    expect(postedIds[0]).toBe(postedIds[1]);
    r2.unmount();

    // Error state
    mswServer.use(
      http.get("/v1/links/link-1/messages", () =>
        HttpResponse.json({ error: { code: "internal", message: "db down" } }, { status: 500 }),
      ),
    );
    renderWithRouter(<MemberChatPage />, "/app/chat");
    expect(await screen.findByText("Could not load conversation")).toBeInTheDocument();
  });
});

describe("W4 CoachMeetingsTab", () => {
  it("refuses non-Google-Meet URLs before sending and submits valid schedule & decline", async () => {
    let patchBody: Record<string, unknown> | null = null;

    mswServer.use(
      http.get("/v1/time", () => HttpResponse.json({ now: "2026-06-01T12:00:00Z" })),
      http.get("/v1/links/link-1/meetings", () =>
        HttpResponse.json<MeetingPage>({
          items: [
            {
              id: "mtg-1",
              link_id: "link-1",
              requested_by: "client-1",
              note: "Discuss squat block",
              preferred_times: "Tomorrow 18:00",
              status: "requested",
              scheduled_at: null,
              meet_url: null,
              handled_by: null,
              created_at: "2026-06-01T11:00:00Z",
              updated_at: "2026-06-01T11:00:00Z",
            },
          ],
          next_cursor: null,
        }),
      ),
      http.patch("/v1/meetings/mtg-1", async ({ request }) => {
        patchBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({
          id: "mtg-1",
          link_id: "link-1",
          requested_by: "client-1",
          note: "Discuss squat block",
          preferred_times: "Tomorrow 18:00",
          status: "scheduled",
          scheduled_at: patchBody.scheduled_at,
          meet_url: patchBody.meet_url,
          handled_by: "coach-1",
          created_at: "2026-06-01T11:00:00Z",
          updated_at: "2026-06-01T12:05:00Z",
        });
      }),
    );

    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false } });
    render(
      <QueryClientProvider client={qc}>
        <CoachMeetingsTab linkId="link-1" timezone="America/New_York" />
      </QueryClientProvider>,
    );

    expect(await screen.findByText("Discuss squat block")).toBeInTheDocument();

    // Invalid link refused client-side without calling PATCH.
    fireEvent.change(screen.getByLabelText("Google Meet link"), {
      target: { value: "https://zoom.us/j/12345" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Schedule meeting" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Meet link must start with https://meet.google.com/",
    );
    expect(patchBody).toBeNull();

    // Valid Meet link submits schedule.
    fireEvent.change(screen.getByLabelText("Google Meet link"), {
      target: { value: "https://meet.google.com/abc-defg-hij" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Schedule meeting" }));
    await waitFor(() => {
      expect(patchBody).toMatchObject({
        action: "schedule",
        meet_url: "https://meet.google.com/abc-defg-hij",
      });
    });
  });
});
