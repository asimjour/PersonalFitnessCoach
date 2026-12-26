// @vitest-environment node
import { http, HttpResponse } from "msw";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { setupServer } from "msw/node";
import {
  MAX_VIDEO_DURATION_MS,
  MAX_VIDEO_SIZE_BYTES,
  resolveVideoContentType,
  uploadVideoBlob,
  validateClipCandidate,
} from "./upload";

const mswServer = setupServer();

beforeAll(() => mswServer.listen({ onUnhandledRequest: "error" }));
afterEach(() => mswServer.resetHandlers());
afterAll(() => mswServer.close());

describe("video format and clip validation (W-V1, W-V1a)", () => {
  it("resolves explicit and extension-based MP4/MOV types and refuses others", () => {
    expect(resolveVideoContentType({ name: "a.mp4", type: "video/mp4" })).toBe("video/mp4");
    expect(resolveVideoContentType({ name: "b.mov", type: "video/quicktime" })).toBe(
      "video/quicktime",
    );
    expect(resolveVideoContentType({ name: "iphone.MOV", type: "" })).toBe("video/quicktime");
    expect(resolveVideoContentType({ name: "clip.mp4", type: "" })).toBe("video/mp4");
    expect(resolveVideoContentType({ name: "clip.webm", type: "video/webm" })).toBeNull();
    expect(resolveVideoContentType({ name: "clip.avi", type: "" })).toBeNull();
  });

  it("refuses clips over 3 minutes or 500 MB", () => {
    expect(
      validateClipCandidate({
        name: "ok.mp4",
        type: "video/mp4",
        size: 1024,
        durationMs: MAX_VIDEO_DURATION_MS,
      }),
    ).toBeNull();

    expect(
      validateClipCandidate({
        name: "long.mp4",
        type: "video/mp4",
        size: 1024,
        durationMs: MAX_VIDEO_DURATION_MS + 1,
      }),
    ).toContain("3 minutes or shorter");

    expect(
      validateClipCandidate({
        name: "huge.mp4",
        type: "video/mp4",
        size: MAX_VIDEO_SIZE_BYTES + 1,
        durationMs: 10_000,
      }),
    ).toContain("500 MB or smaller");
  });
});

describe("uploadVideoBlob state machine (W-V2)", () => {
  it("uploads via single PUT for local storage and reports progress", async () => {
    let receivedBody = "";
    let receivedContentType = "";

    mswServer.use(
      http.put("https://local.test/dev-storage/videos/clip.mp4", async ({ request }) => {
        receivedContentType = request.headers.get("content-type") ?? "";
        receivedBody = await request.text();
        return new HttpResponse(null, { status: 200 });
      }),
    );

    const blob = new Blob(["hello-video-bytes"], { type: "video/mp4" });
    const progressEvents: number[] = [];

    await uploadVideoBlob({
      file: blob,
      upload: {
        url: "https://local.test/dev-storage/videos/clip.mp4",
        method: "PUT",
        headers: { "Content-Type": "video/mp4" },
        expires_at: "2026-05-01T12:00:00Z",
      },
      onProgress: (p) => progressEvents.push(p.percent),
    });

    expect(receivedContentType).toBe("video/mp4");
    expect(receivedBody).toBe("hello-video-bytes");
    expect(progressEvents[0]).toBe(0);
    expect(progressEvents[progressEvents.length - 1]).toBe(100);
  });

  it("uploads via GCS resumable protocol in chunks and recovers after a failed chunk", async () => {
    const payload = "0123456789abcdefghij"; // 20 bytes
    const blob = new Blob([payload], { type: "video/quicktime" });
    const sessionUrl = "https://storage.googleapis.com/upload/session-123";

    const receivedChunks = new Uint8Array(payload.length);
    let committedEnd = -1;
    let chunk2FailedOnce = false;
    let statusQueries = 0;

    mswServer.use(
      http.post("https://storage.googleapis.com/spotter-bucket/videos/c.mov", ({ request }) => {
        expect(request.headers.get("x-goog-resumable")).toBe("start");
        expect(request.headers.get("content-type")).toBe("video/quicktime");
        return new HttpResponse(null, {
          status: 201,
          headers: { Location: sessionUrl },
        });
      }),
      http.put(sessionUrl, async ({ request }) => {
        const range = request.headers.get("content-range") ?? "";

        // Offset query after failed chunk.
        if (range === `bytes */${payload.length}`) {
          statusQueries += 1;
          return new HttpResponse(null, {
            status: 308,
            headers: committedEnd >= 0 ? { Range: `bytes=0-${committedEnd}` } : {},
          });
        }

        const match = /^bytes (\d+)-(\d+)\/(\d+)$/.exec(range);
        expect(match).not.toBeNull();
        const start = Number(match![1]);
        const end = Number(match![2]);

        // Inject transient 503 failure on the first attempt of chunk 2 (bytes 8-15).
        if (start === 8 && !chunk2FailedOnce) {
          chunk2FailedOnce = true;
          return new HttpResponse("backend error", { status: 503 });
        }

        const bytes = new Uint8Array(await request.arrayBuffer());
        receivedChunks.set(bytes, start);
        committedEnd = Math.max(committedEnd, end);

        if (committedEnd === payload.length - 1) {
          return new HttpResponse(null, { status: 200 });
        }
        return new HttpResponse(null, {
          status: 308,
          headers: { Range: `bytes=0-${committedEnd}` },
        });
      }),
    );

    const progressValues: number[] = [];
    let capturedSessionUri = "";

    await uploadVideoBlob({
      file: blob,
      upload: {
        url: "https://storage.googleapis.com/spotter-bucket/videos/c.mov",
        method: "POST",
        headers: {
          "Content-Type": "video/quicktime",
          "x-goog-resumable": "start",
        },
        expires_at: "2026-05-01T12:00:00Z",
      },
      chunkSizeBytes: 8,
      onSessionUri: (uri) => {
        capturedSessionUri = uri;
      },
      onProgress: (p) => progressValues.push(p.percent),
    });

    expect(capturedSessionUri).toBe(sessionUrl);
    expect(chunk2FailedOnce).toBe(true);
    expect(statusQueries).toBe(1);
    expect(new TextDecoder().decode(receivedChunks)).toBe(payload);
    expect(progressValues).toContain(40);
    expect(progressValues).toContain(80);
    expect(progressValues[progressValues.length - 1]).toBe(100);
  });

  it("resumes an interrupted resumable session from the server-confirmed offset", async () => {
    const payload = "AAAABBBBCCCC"; // 12 bytes, first 4 already uploaded
    const blob = new Blob([payload], { type: "video/mp4" });
    const sessionUrl = "https://storage.googleapis.com/upload/session-resume";
    const uploadedRanges: string[] = [];

    mswServer.use(
      http.put(sessionUrl, async ({ request }) => {
        const range = request.headers.get("content-range") ?? "";
        uploadedRanges.push(range);
        if (range === "bytes */12") {
          return new HttpResponse(null, {
            status: 308,
            headers: { Range: "bytes=0-3" },
          });
        }
        if (range === "bytes 4-11/12") {
          expect(await request.text()).toBe("BBBBCCCC");
          return new HttpResponse(null, { status: 200 });
        }
        return new HttpResponse("unexpected range", { status: 400 });
      }),
    );

    await uploadVideoBlob({
      file: blob,
      upload: {
        url: "https://storage.googleapis.com/spotter-bucket/videos/r.mp4",
        method: "POST",
        headers: {
          "Content-Type": "video/mp4",
          "x-goog-resumable": "start",
        },
        expires_at: "2026-05-01T12:00:00Z",
      },
      chunkSizeBytes: 8,
      resumeSessionUri: sessionUrl,
    });

    expect(uploadedRanges).toEqual(["bytes */12", "bytes 4-11/12"]);
  });
});
