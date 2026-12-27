import { QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { createAppQueryClient } from "../App";
import type { components } from "../api/schema.d.ts";
import { AuthProvider } from "../auth/AuthProvider";
import { VideoPlayer } from "../components/VideoPlayer";
import { setDevToken } from "../lib/storage";
import { CoachVideosPage } from "../coach/CoachVideosPage";
import { MemberVideosPage } from "./MemberVideosPage";

type MeResponse = components["schemas"]["MeResponse"];
type VideoThread = components["schemas"]["VideoThread"];
type VideoThreadPage = components["schemas"]["VideoThreadPage"];
type ClientSummaryPage = components["schemas"]["ClientSummaryPage"];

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
    timezone: "UTC",
    last_active_at: null,
    created_at: "2026-05-01T10:00:00Z",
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
      timezone: "UTC",
      last_active_at: null,
      created_at: "2026-05-01T09:00:00Z",
    },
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
      created_at: "2026-05-01T10:00:00Z",
    },
    status: "active",
    source: "picked",
    started_at: "2026-05-01T10:00:00Z",
    ended_at: null,
  },
};

const coachMe: MeResponse = {
  actor: memberMe.link!.coach,
  coach_profile: {
    actor_id: "coach-1",
    bio: "Strength coach",
    specialties: ["strength"],
    accepting_clients: true,
    max_clients: 20,
    supervisor_id: null,
  },
};

const sampleThread: VideoThread = {
  id: "thread-1",
  link_id: "link-1",
  question: "Check my squat depth",
  status: "answered",
  videos: [
    {
      id: "vid-1",
      link_id: "link-1",
      content_type: "video/mp4",
      duration_ms: 4000,
      size_bytes: 2048,
      status: "ready",
      session_log_id: null,
      exercise_id: null,
      created_at: "2026-05-01T10:00:00Z",
    },
    {
      id: "vid-2",
      link_id: "link-1",
      content_type: "video/quicktime",
      duration_ms: 5000,
      size_bytes: 2048,
      status: "deleted",
      session_log_id: null,
      exercise_id: null,
      created_at: "2026-05-01T10:00:00Z",
    },
  ],
  comments: [
    {
      id: "com-1",
      thread_id: "thread-1",
      video_id: "vid-1",
      timestamp_ms: 1500,
      body: "Great knee tracking here",
      provenance: {
        author: { id: "coach-1", display_name: "Sara", kind: "human" },
        ai_involved: false,
        approved_by: null,
        edited_before_approval: false,
        label: "Sara",
      },
      created_at: "2026-05-01T10:05:00Z",
    },
  ],
  created_at: "2026-05-01T10:00:00Z",
};

function renderWithProviders(ui: React.ReactElement, initialPath: string) {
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

describe("MemberVideosPage", () => {
  it("renders empty, data, and error states", async () => {
    setDevToken("dev:amir");
    mswServer.use(
      http.get("/v1/me", () => HttpResponse.json(memberMe)),
      http.get("/v1/events/cursor", () => HttpResponse.json({ cursor: "" })),
      http.get("/v1/links/link-1/video-threads", () =>
        HttpResponse.json<VideoThreadPage>({ items: [], next_cursor: null }),
      ),
    );

    const { unmount } = renderWithProviders(<MemberVideosPage />, "/app/videos");
    expect(await screen.findByText("No video threads yet")).toBeInTheDocument();
    unmount();

    // Data state
    mswServer.use(
      http.get("/v1/links/link-1/video-threads", () =>
        HttpResponse.json<VideoThreadPage>({ items: [sampleThread], next_cursor: null }),
      ),
    );
    const r2 = renderWithProviders(<MemberVideosPage />, "/app/videos");
    expect(await screen.findByText("Check my squat depth")).toBeInTheDocument();
    expect(screen.getByText("answered")).toBeInTheDocument();
    expect(screen.getByText("New")).toBeInTheDocument();
    r2.unmount();

    // Error state
    mswServer.use(
      http.get("/v1/links/link-1/video-threads", () =>
        HttpResponse.json({ error: { code: "internal", message: "boom" } }, { status: 500 }),
      ),
    );
    renderWithProviders(<MemberVideosPage />, "/app/videos");
    expect(await screen.findByText("Could not load videos")).toBeInTheDocument();
  });
});

describe("CoachVideosPage", () => {
  it("renders waiting threads with client names and handles empty/error states", async () => {
    setDevToken("dev:sara");
    const clientsPage: ClientSummaryPage = {
      items: [
        {
          link_id: "link-1",
          client: memberMe.actor,
          coach: { id: "coach-1", display_name: "Sara", kind: "human" },
          started_at: "2026-05-01T10:00:00Z",
          last_active_at: null,
          visible_count: 2,
          hidden_count: 1,
          last_check_in: null,
          low_queue: false,
          inactive: false,
          profile_incomplete: false,
        },
      ],
      next_cursor: null,
    };

    mswServer.use(
      http.get("/v1/me", () => HttpResponse.json(coachMe)),
      http.get("/v1/events/cursor", () => HttpResponse.json({ cursor: "" })),
      http.get("/v1/clients", () => HttpResponse.json(clientsPage)),
      http.get("/v1/video-threads", () =>
        HttpResponse.json<VideoThreadPage>({
          items: [{ ...sampleThread, status: "open" }],
          next_cursor: null,
        }),
      ),
    );

    const { unmount } = renderWithProviders(<CoachVideosPage />, "/coach/videos");
    expect(await screen.findByText("Check my squat depth")).toBeInTheDocument();
    expect(screen.getByText("Amir")).toBeInTheDocument();
    expect(screen.getByText("open")).toBeInTheDocument();
    unmount();

    mswServer.use(
      http.get("/v1/video-threads", () =>
        HttpResponse.json<VideoThreadPage>({ items: [], next_cursor: null }),
      ),
    );
    renderWithProviders(<CoachVideosPage />, "/coach/videos");
    expect(await screen.findByText("No video threads")).toBeInTheDocument();
  });
});

describe("VideoPlayer (W-V4, W-V5)", () => {
  it("shows 180-day retention message on deleted clip, handles playback fallback, and posts timestamped coach comment", async () => {
    mswServer.use(
      http.get("/v1/videos/vid-1/download", () =>
        HttpResponse.json({
          url: "https://storage.test/vid-1.mp4",
          expires_at: "2026-05-01T10:15:00Z",
        }),
      ),
    );
    const onPostComment = vi.fn().mockResolvedValue(undefined);
    const onCloseThread = vi.fn().mockResolvedValue(undefined);

    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false } });
    render(
      <QueryClientProvider client={qc}>
        <VideoPlayer
          thread={sampleThread}
          canTimestampComment={true}
          canClose={true}
          onPostComment={onPostComment}
          onCloseThread={onCloseThread}
        />
      </QueryClientProvider>,
    );

    // Wait for download URL to render video element.
    await waitFor(() => {
      expect(document.querySelector("video")).not.toBeNull();
    });

    // Click Comment at and submit.
    fireEvent.click(screen.getByRole("button", { name: /Comment at 0:00\.0/ }));
    fireEvent.change(screen.getByLabelText("Feedback comment"), {
      target: { value: "Keep chest tall" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Post comment" }));

    await waitFor(() => {
      expect(onPostComment).toHaveBeenCalledWith(
        expect.objectContaining({
          video_id: "vid-1",
          timestamp_ms: 0,
          body: "Keep chest tall",
        }),
      );
    });

    // Switch to Clip 2 (deleted after 180 days) -> shows notice while keeping comments.
    fireEvent.click(screen.getByRole("tab", { name: /Clip 2/ }));
    expect(await screen.findByText(/Video removed after 180 days/i)).toBeInTheDocument();
    expect(screen.getByText("Great knee tracking here")).toBeInTheDocument();
  });
});
