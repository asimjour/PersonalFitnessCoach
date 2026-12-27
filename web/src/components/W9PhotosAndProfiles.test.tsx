import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { createAppQueryClient } from "../App";
import { AuthProvider } from "../auth/AuthProvider";
import type { components } from "../api/schema";
import { clearDevToken, setDevToken } from "../lib/storage";
import { MemberCoachProfilePage } from "../member/MemberCoachProfilePage";
import { PhotoUploader } from "./PhotoUploader";

type MeResponse = components["schemas"]["MeResponse"];
type CoachProfileDetail = components["schemas"]["CoachProfileDetail"];

const CLIENT_ME: MeResponse = {
  actor: {
    id: "00000000-0000-0000-0000-000000000101",
    kind: "human",
    role: "client",
    display_name: "Maya Member",
    email: "maya@example.com",
    photo_url: "",
    unit_pref: "kg",
    timezone: "UTC",
    last_active_at: null,
    created_at: "2026-01-01T00:00:00Z",
  },
};

const AI_COACH_PROFILE: CoachProfileDetail = {
  id: "00000000-0000-0000-0000-000000000202",
  kind: "agent",
  display_name: "Max AI",
  photo_url: "https://example.com/max.jpg",
  bio: "Consistent strength and conditioning support.",
  specialties: ["strength", "hypertrophy"],
  active_clients: 3,
  max_clients: 30,
  supervisor_name: "Coach Sara",
};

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

describe("W9 MemberCoachProfilePage (W-PH1, R-M6)", () => {
  it("renders full coach profile with AI badge, supervisor name, bio, specialties, and Pick button", async () => {
    setDevToken("dev:maya:maya@example.com:Maya Member");
    server.use(
      http.get("http://localhost:3000/v1/me", () => HttpResponse.json(CLIENT_ME)),
      http.get("http://localhost:3000/v1/events/cursor", () => HttpResponse.json({ cursor: "" })),
      http.get("http://localhost:3000/v1/coaches/:id", () => HttpResponse.json(AI_COACH_PROFILE)),
    );

    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false, staleTime: 0 } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[`/app/coaches/${AI_COACH_PROFILE.id}`]}>
          <AuthProvider>
            <Routes>
              <Route path="/app/coaches/:coachId" element={<MemberCoachProfilePage />} />
            </Routes>
          </AuthProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByRole("heading", { name: "Max AI" })).toBeInTheDocument();
    expect(screen.getByText("AI coach")).toBeInTheDocument();
    expect(screen.getByText(/Supervised by/i)).toHaveTextContent("Supervised by Coach Sara");
    expect(screen.getByText(AI_COACH_PROFILE.bio)).toBeInTheDocument();
    expect(screen.getByText("strength")).toBeInTheDocument();
    expect(screen.getByText("hypertrophy")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Pick Max AI/i })).toBeInTheDocument();
  });

  it("shows not-found error when coach profile returns 404 (R-M6)", async () => {
    setDevToken("dev:maya:maya@example.com:Maya Member");
    server.use(
      http.get("http://localhost:3000/v1/me", () => HttpResponse.json(CLIENT_ME)),
      http.get("http://localhost:3000/v1/events/cursor", () => HttpResponse.json({ cursor: "" })),
      http.get("http://localhost:3000/v1/coaches/:id", () =>
        HttpResponse.json(
          { error: { code: "not_found", message: "coach not found" } },
          { status: 404 },
        ),
      ),
    );

    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false, staleTime: 0 } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={["/app/coaches/00000000-0000-0000-0000-000000000999"]}>
          <AuthProvider>
            <Routes>
              <Route path="/app/coaches/:coachId" element={<MemberCoachProfilePage />} />
            </Routes>
          </AuthProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(/not available/i);
  });
});

describe("W9 PhotoUploader (W-PH2, R-IM1)", () => {
  it("rejects SVG files and files larger than 10 MB before uploading", async () => {
    const onUploaded = vi.fn().mockResolvedValue(undefined);
    render(<PhotoUploader label="Profile photo" onUploaded={onUploaded} />);

    const input = screen.getByLabelText("Profile photo") as HTMLInputElement;

    const svgFile = new File(["<svg></svg>"], "bad.svg", { type: "image/svg+xml" });
    fireEvent.change(input, { target: { files: [svgFile] } });
    expect(await screen.findByRole("alert")).toHaveTextContent(/JPEG, PNG, or WebP/i);
    expect(onUploaded).not.toHaveBeenCalled();

    const bigFile = new File([new Uint8Array(1024)], "huge.jpg", { type: "image/jpeg" });
    Object.defineProperty(bigFile, "size", { value: 11 * 1024 * 1024 });
    fireEvent.change(input, { target: { files: [bigFile] } });
    expect(await screen.findByRole("alert")).toHaveTextContent(/10 MB/i);
    expect(onUploaded).not.toHaveBeenCalled();
  });

  it("uploads a valid JPEG through POST /v1/images -> PUT -> complete and supports Google photo reset", async () => {
    const user = userEvent.setup();
    const onUploaded = vi.fn().mockResolvedValue(undefined);
    const onResetGoogle = vi.fn().mockResolvedValue(undefined);
    let capturedId = "";

    server.use(
      http.post("http://localhost:3000/v1/images", async ({ request }) => {
        const body = (await request.json()) as { id: string };
        capturedId = body.id;
        return HttpResponse.json(
          {
            id: body.id,
            purpose: "actor_photo",
            status: "pending",
            upload: {
              method: "PUT",
              url: "http://localhost:3000/upload-slot",
              headers: { "Content-Type": "image/jpeg" },
              expires_at: "2026-01-01T01:00:00Z",
            },
          },
          { status: 201 },
        );
      }),
      http.put("http://localhost:3000/upload-slot", () => new HttpResponse(null, { status: 200 })),
      http.post("http://localhost:3000/v1/images/:id/complete", ({ params }) =>
        HttpResponse.json({
          id: String(params.id),
          purpose: "actor_photo",
          status: "ready",
          url: "http://localhost:3000/signed/photo.jpg",
          width: 256,
          height: 256,
          size_bytes: 1234,
          created_at: "2026-01-01T00:00:00Z",
        }),
      ),
    );

    render(
      <PhotoUploader label="Profile photo" onUploaded={onUploaded} onResetGoogle={onResetGoogle} />,
    );

    const input = screen.getByLabelText("Profile photo") as HTMLInputElement;
    const validFile = new File([new Uint8Array([0xff, 0xd8, 0xff, 0xd9])], "avatar.jpg", {
      type: "image/jpeg",
    });
    fireEvent.change(input, { target: { files: [validFile] } });

    await user.click(screen.getByRole("button", { name: "Upload photo" }));

    await waitFor(() => {
      expect(onUploaded).toHaveBeenCalledWith(capturedId, "http://localhost:3000/signed/photo.jpg");
    });

    await user.click(screen.getByRole("button", { name: "Use my Google photo" }));
    expect(onResetGoogle).toHaveBeenCalledTimes(1);
  });
});
