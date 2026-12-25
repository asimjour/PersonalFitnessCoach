import { afterEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { apiClient, configureApiAuth, mapApiError, unwrapApiResponse } from "./client";
import type { components } from "./schema.d.ts";

const server = setupServer();

describe("mapApiError (W-ER1)", () => {
  it("maps 400 to server validation message", () => {
    const body: components["schemas"]["ErrorResponse"] = {
      error: { code: "bad_request", message: "title is required", request_id: "req-1" },
    };
    const err = mapApiError(400, body);
    expect(err.status).toBe(400);
    expect(err.code).toBe("bad_request");
    expect(err.userMessage).toBe("title is required");
    expect(err.canRetry).toBe(false);
    expect(err.canReload).toBe(false);
  });

  it("maps 403 and 404 to Not available", () => {
    expect(mapApiError(403).userMessage).toBe("Not available");
    expect(mapApiError(404).userMessage).toBe("Not available");
  });

  it("maps 409 to server message with reload flag", () => {
    const body: components["schemas"]["ErrorResponse"] = {
      error: { code: "conflict", message: "profile version mismatch", request_id: "req-2" },
    };
    const err = mapApiError(409, body);
    expect(err.userMessage).toBe("profile version mismatch");
    expect(err.canReload).toBe(true);
  });

  it("maps 410 to expired invitation message", () => {
    expect(mapApiError(410).userMessage).toBe("This link has expired");
  });

  it("maps 5xx and network errors to retryable with request id", () => {
    const body: components["schemas"]["ErrorResponse"] = {
      error: { code: "internal", message: "db down", request_id: "req-500" },
    };
    const err = mapApiError(500, body);
    expect(err.canRetry).toBe(true);
    expect(err.requestId).toBe("req-500");

    const netErr = mapApiError(0);
    expect(netErr.canRetry).toBe(true);
  });
});

describe("apiClient auth refresh (W-A1)", () => {
  afterEach(() => {
    server.resetHandlers();
    server.close();
    configureApiAuth(null);
  });

  it("refreshes token once on 401 and retries successfully", async () => {
    server.listen({ onUnhandledRequest: "error" });
    const seenAuth: string[] = [];
    const cursorBody: components["schemas"]["EventCursorResponse"] = { cursor: "abc" };

    server.use(
      http.get("http://localhost:3000/v1/events/cursor", ({ request }) => {
        const header = request.headers.get("authorization") ?? "";
        seenAuth.push(header);
        if (header === "Bearer stale-token") {
          return HttpResponse.json(
            { error: { code: "unauthenticated", message: "expired", request_id: "r1" } },
            { status: 401 },
          );
        }
        return HttpResponse.json(cursorBody);
      }),
    );

    const onUnauthorized = vi.fn();
    configureApiAuth({
      getToken: async (forceRefresh) => (forceRefresh ? "fresh-token" : "stale-token"),
      onUnauthorized,
    });

    // Use absolute URL base via window location in jsdom (origin = http://localhost:3000)
    window.history.replaceState({}, "", "http://localhost:3000/");
    const data = unwrapApiResponse(await apiClient.GET("/v1/events/cursor"));
    expect(data.cursor).toBe("abc");
    expect(seenAuth).toEqual(["Bearer stale-token", "Bearer fresh-token"]);
    expect(onUnauthorized).not.toHaveBeenCalled();
  });

  it("signs out when retry after refresh still returns 401", async () => {
    server.listen({ onUnhandledRequest: "error" });
    server.use(
      http.get("http://localhost:3000/v1/events/cursor", () =>
        HttpResponse.json(
          { error: { code: "unauthenticated", message: "invalid", request_id: "r2" } },
          { status: 401 },
        ),
      ),
    );

    const onUnauthorized = vi.fn();
    configureApiAuth({
      getToken: async (forceRefresh) => (forceRefresh ? "still-bad" : "bad"),
      onUnauthorized,
    });

    window.history.replaceState({}, "", "http://localhost:3000/");
    const res = await apiClient.GET("/v1/events/cursor");
    expect(res.response.status).toBe(401);
    expect(onUnauthorized).toHaveBeenCalledTimes(1);
  });
});
