import { QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { AppRoutes, createAppQueryClient } from "./App";
import type { components } from "./api/schema.d.ts";
import { AuthProvider } from "./auth/AuthProvider";
import { clearDevToken, setDevToken } from "./lib/storage";

const server = setupServer();

function makeMe(
  role: components["schemas"]["Actor"]["role"],
  displayName: string,
): components["schemas"]["MeResponse"] {
  return {
    actor: {
      id: "11111111-1111-4111-8111-111111111111",
      kind: "human",
      role,
      display_name: displayName,
      email: `${displayName.toLowerCase()}@example.com`,
      photo_url: "",
      unit_pref: "kg",
      timezone: "UTC",
      last_active_at: null,
      created_at: "2026-05-01T00:00:00Z",
    },
  };
}

function renderAt(initialPath: string) {
  const queryClient = createAppQueryClient();
  queryClient.setDefaultOptions({
    queries: {
      staleTime: 15_000,
      refetchOnWindowFocus: false,
      retryDelay: 0,
    },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialPath]}>
        <AuthProvider>
          <AppRoutes />
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeAll(() => {
  window.history.replaceState({}, "", "http://localhost:3000/");
  server.listen({ onUnhandledRequest: "error" });
});

afterEach(() => {
  server.resetHandlers();
  clearDevToken();
});

afterAll(() => {
  server.close();
});

describe("App routing and shells (W-A2, W-A3, W-A4)", () => {
  it("redirects signed-out visit to /app to /signin", async () => {
    renderAt("/app");
    expect(
      await screen.findByRole("heading", { name: "Sign in to Spotter 24/7" }),
    ).toBeInTheDocument();
  });

  it("renders loading state then member shell with 5 bottom tabs for a client", async () => {
    setDevToken("dev:demo-maya:maya@example.com:Maya");
    server.use(
      http.get("http://localhost:3000/v1/me", () => HttpResponse.json(makeMe("client", "Maya"))),
      http.get("http://localhost:3000/v1/coaches", () =>
        HttpResponse.json({
          items: [],
          next_cursor: null,
        } satisfies components["schemas"]["CoachCardPage"]),
      ),
      http.get("http://localhost:3000/v1/events/cursor", () =>
        HttpResponse.json({ cursor: "" } satisfies components["schemas"]["EventCursorResponse"]),
      ),
    );

    renderAt("/app");
    expect(
      await screen.findByRole("navigation", { name: "Member navigation" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Today" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "History" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Videos" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Chat" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Me" })).toBeInTheDocument();
  });

  it("renders coach sidebar shell for a coach and redirects /app to /coach", async () => {
    setDevToken("dev:coach-sara:sara@example.com:Sara");
    server.use(
      http.get("http://localhost:3000/v1/me", () => HttpResponse.json(makeMe("coach", "Sara"))),
      http.get("http://localhost:3000/v1/events/cursor", () =>
        HttpResponse.json({ cursor: "" } satisfies components["schemas"]["EventCursorResponse"]),
      ),
    );

    renderAt("/app");
    expect(await screen.findByRole("navigation", { name: "Coach navigation" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Clients" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Drafts" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Invitations" })).toBeInTheDocument();
  });

  it("renders admin view for an admin and clears app localStorage on sign out (W-A6, W-AD1)", async () => {
    const user = userEvent.setup();
    setDevToken("dev:admin-amir:admin@example.com:Amir");
    window.localStorage.setItem("spotter:last-seen:chat:l1", "2026-05-01T00:00:00Z");
    window.localStorage.setItem("spotter:workout-draft:s1", "{}");
    window.localStorage.setItem("unrelated:key", "keep");
    server.use(
      http.get("http://localhost:3000/v1/me", () => HttpResponse.json(makeMe("admin", "Amir"))),
      http.get("http://localhost:3000/v1/events/cursor", () =>
        HttpResponse.json({ cursor: "" } satisfies components["schemas"]["EventCursorResponse"]),
      ),
      http.get("http://localhost:3000/v1/admin/actors", () =>
        HttpResponse.json({
          items: [],
          next_cursor: null,
        } satisfies components["schemas"]["ActorListPage"]),
      ),
    );

    renderAt("/admin");
    expect(await screen.findByRole("heading", { name: "Admin" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Create AI agent" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Sign out" }));
    expect(
      await screen.findByRole("heading", { name: "Sign in to Spotter 24/7" }),
    ).toBeInTheDocument();
    expect(window.localStorage.getItem("spotter:last-seen:chat:l1")).toBeNull();
    expect(window.localStorage.getItem("spotter:workout-draft:s1")).toBeNull();
    expect(window.localStorage.getItem("unrelated:key")).toBe("keep");
    window.localStorage.removeItem("unrelated:key");
  });

  it("shows error view when /v1/me returns 500 and lets user retry", async () => {
    const user = userEvent.setup();
    setDevToken("dev:demo-maya:maya@example.com:Maya");
    let shouldFail = true;
    server.use(
      http.get("http://localhost:3000/v1/me", () => {
        if (shouldFail) {
          return HttpResponse.json(
            { error: { code: "internal", message: "db error", request_id: "req-99" } },
            { status: 500 },
          );
        }
        return HttpResponse.json(makeMe("client", "Maya"));
      }),
      http.get("http://localhost:3000/v1/events/cursor", () =>
        HttpResponse.json({ cursor: "" } satisfies components["schemas"]["EventCursorResponse"]),
      ),
      http.get("http://localhost:3000/v1/coaches", () =>
        HttpResponse.json({
          items: [],
          next_cursor: null,
        } satisfies components["schemas"]["CoachCardPage"]),
      ),
    );

    renderAt("/app");
    expect(await screen.findByRole("alert")).toHaveTextContent("Request ID: req-99");
    shouldFail = false;
    await user.click(screen.getByRole("button", { name: "Try again" }));
    expect(
      await screen.findByRole("navigation", { name: "Member navigation" }),
    ).toBeInTheDocument();
  });
});
