import { randomUUID } from "node:crypto";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { devices, expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { ADMIN_TOKEN, E2E_API_URL, apiJson, devToken, expectAccessible } from "./helpers";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const FIXTURES_DIR = path.join(__dirname, "fixtures");
const SHORT_MP4 = path.join(FIXTURES_DIR, "clip-short.mp4");
const SHORT_MOV = path.join(FIXTURES_DIR, "clip-short.mov");
const TOO_LONG_MP4 = path.join(FIXTURES_DIR, "clip-too-long.mp4");

const TICK_SECRET = process.env.TICK_SECRET ?? "local-tick-secret";

function phoneOptionsFor(browserName: string) {
  const phoneDevice = browserName === "webkit" ? devices["iPhone 14"] : devices["Pixel 7"];
  const { defaultBrowserType: _unused, ...opts } = phoneDevice;
  return opts;
}

async function signInDevUI(page: Page, uid: string, email: string, name: string) {
  await page.goto("/signin");
  await page.getByLabel("Dev UID").fill(uid);
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Display name (optional)").fill(name);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
}

async function triggerPoll(page: Page) {
  await page.evaluate(async () => {
    await window.__spotterPollNow?.();
  });
}

async function setupLinkedPair(request: APIRequestContext, tag: string) {
  const saraUid = `${tag}-sara`;
  const saraEmail = `${tag}-sara@example.com`;
  const saraName = `Sara ${tag}`;
  const amirUid = `${tag}-amir`;
  const amirEmail = `${tag}-amir@example.com`;
  const amirName = `Amir ${tag}`;

  const saraTok = devToken(saraUid, saraEmail, saraName);
  const amirTok = devToken(amirUid, amirEmail, amirName);

  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);
  const saraMe = await apiJson<{ actor: { id: string } }>(request, "GET", "/v1/me", saraTok);
  await apiJson(request, "POST", `/v1/admin/actors/${saraMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });
  await apiJson(request, "GET", "/v1/me", amirTok);
  const link = await apiJson<{ id: string }>(request, "POST", "/v1/me/coach", amirTok, {
    coach_id: saraMe.actor.id,
  });

  return {
    saraUid,
    saraEmail,
    saraName,
    saraTok,
    amirUid,
    amirEmail,
    amirName,
    amirTok,
    linkId: link.id,
  };
}

test("J-3 Video feedback: upload mp4 and mov, coach timestamped comments, member seeks and replies, invalid clips refused", async ({
  browser,
  request,
  browserName,
}) => {
  const tag = `j3-${browserName}-${Date.now()}`;
  const { saraUid, saraEmail, saraName, amirUid, amirEmail, amirName } = await setupLinkedPair(
    request,
    tag,
  );

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberPage = await memberCtx.newPage();
  const coachPage = await coachCtx.newPage();

  try {
    // Member signs in on phone viewport and navigates to Videos -> New video.
    await signInDevUI(memberPage, amirUid, amirEmail, amirName);
    await expect(memberPage).toHaveURL(/\/app$/);
    await memberPage.getByRole("link", { name: "Videos" }).click();
    await expect(memberPage.getByRole("heading", { name: "Videos" })).toBeVisible();
    await expectAccessible(memberPage, "J-3 member videos empty");

    await memberPage.getByRole("link", { name: "New video" }).first().click();
    await expect(memberPage.getByRole("heading", { name: "New video" })).toBeVisible();

    // Refusal 1: a 4-minute clip is refused before upload (W-V1).
    const fileInput = memberPage.locator("#video-clips-input");
    await fileInput.setInputFiles(TOO_LONG_MP4);
    await expect(memberPage.getByRole("alert")).toContainText("3 minutes or shorter");

    // Refusal 2: selecting 6 clips at once is refused before upload (W-V1).
    await fileInput.setInputFiles([
      SHORT_MP4,
      SHORT_MOV,
      SHORT_MP4,
      SHORT_MOV,
      SHORT_MP4,
      SHORT_MOV,
    ]);
    await expect(memberPage.getByRole("alert")).toContainText("up to 5 clips");

    // Valid upload: 1 .mp4 + 1 .mov + question -> Send.
    await fileInput.setInputFiles([SHORT_MP4, SHORT_MOV]);
    await expect(memberPage.getByText(/Clip 1: clip-short\.mp4/)).toBeVisible();
    await expect(memberPage.getByText(/Clip 2: clip-short\.mov/)).toBeVisible();
    await memberPage
      .getByLabel("Question for your coach (optional)")
      .fill("How is my squat depth?");
    await expectAccessible(memberPage, "J-3 member new video ready");

    await memberPage.getByRole("button", { name: "Send" }).click();
    await expect(memberPage).toHaveURL(/\/app\/videos\/[0-9a-f-]+$/);
    await expect(memberPage.getByText("How is my squat depth?")).toBeVisible();
    await expect(memberPage.getByText("open", { exact: true })).toBeVisible();

    // Coach signs in at 1280x800, opens Videos list, opens the thread.
    await signInDevUI(coachPage, saraUid, saraEmail, saraName);
    await expect(coachPage).toHaveURL(/\/coach$/);
    await coachPage.getByRole("link", { name: "Videos" }).click();
    await expect(coachPage.getByRole("heading", { name: "Videos" })).toBeVisible();
    const row = coachPage.locator("tr", { hasText: "How is my squat depth?" });
    await expect(row).toBeVisible();
    await expect(row.getByText("open", { exact: true })).toBeVisible();
    await expectAccessible(coachPage, "J-3 coach videos list");

    await row.getByRole("link", { name: "Review" }).click();
    await expect(coachPage).toHaveURL(/\/coach\/videos\/[0-9a-f-]+$/);

    // Switch to Clip 2 (.mov), scrub to 0:01.5 and 0:02.0, and post timestamped comments.
    // Note: WebKit plays video/quicktime natively; Chromium shows the W-V4 fallback banner
    // while comments and the clip position scrubber still work against the clip's duration.
    await coachPage.getByRole("tab", { name: /Clip 2/ }).click();
    const coachScrubber = coachPage.getByLabel("Clip position");
    await expect(coachScrubber).toBeVisible();
    await coachScrubber.fill("1500");

    await coachPage.getByRole("button", { name: /Comment at 0:01\.5/ }).click();
    await coachPage.getByLabel("Feedback comment").fill("Brace your core at 1.5s");
    await coachPage.getByRole("button", { name: "Post comment" }).click();
    await expect(coachPage.getByText("Brace your core at 1.5s")).toBeVisible();
    await expect(coachPage.getByText("answered", { exact: true })).toBeVisible();

    await coachScrubber.fill("2000");
    await coachPage.getByRole("button", { name: /Comment at 0:02\.0/ }).click();
    await coachPage.getByLabel("Feedback comment").fill("Drive knees out at 2.0s");
    await coachPage.getByRole("button", { name: "Post comment" }).click();
    await expect(coachPage.getByText("Drive knees out at 2.0s")).toBeVisible();
    await expectAccessible(coachPage, "J-3 coach video review");

    // Member polls -> thread is answered -> taps 0:02.0 comment -> player switches to Clip 2 and seeks to 2.0s.
    await triggerPoll(memberPage);
    await expect(memberPage.getByText("answered", { exact: true })).toBeVisible();
    await expect(memberPage.getByText("Brace your core at 1.5s")).toBeVisible();
    await expect(memberPage.getByText("Drive knees out at 2.0s")).toBeVisible();

    await memberPage.getByRole("button", { name: /Clip 2 · 0:02\.0/ }).click();
    await expect(memberPage.getByRole("tab", { name: /Clip 2/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    await expect(memberPage.getByLabel("Clip position")).toHaveValue("2000");
    await expect
      .poll(async () => {
        const fallbackVisible = await memberPage
          .getByText(/This browser can't play this clip/i)
          .isVisible();
        if (fallbackVisible) {
          return "fallback";
        }
        const vid = memberPage.locator("video");
        if ((await vid.count()) > 0) {
          const time = await vid.evaluate((v: HTMLVideoElement) =>
            v.readyState >= 1 ? v.currentTime : -1,
          );
          if (time >= 1.5 && time <= 2.5) {
            return "seeked";
          }
        }
        return "loading";
      })
      .toMatch(/^(fallback|seeked)$/);

    // Member replies without timestamp.
    await memberPage.getByLabel("Reply to your coach").fill("Got it, thanks Sara!");
    await memberPage.getByRole("button", { name: "Send reply" }).click();
    await expect(memberPage.getByText("Got it, thanks Sara!")).toBeVisible();
    await expectAccessible(memberPage, "J-3 member video thread answered");
  } finally {
    await Promise.all([memberCtx.close(), coachCtx.close()]);
  }
});

test("J-3b Retention display: advancing 181 days and ticking removes video and keeps comments", async ({
  browser,
  request,
  browserName,
}) => {
  const tag = `j3b-${browserName}-${Date.now()}`;
  const { saraTok, amirUid, amirEmail, amirName, amirTok, linkId } = await setupLinkedPair(
    request,
    tag,
  );

  // Set up a ready video, thread, and coach comment via API.
  const videoId = randomUUID();
  const threadId = randomUUID();
  const payload = Buffer.from("0123456789abcdef");
  const created = await apiJson<{
    upload: { url: string; method: string; headers: Record<string, string> };
  }>(request, "POST", "/v1/videos", amirTok, {
    id: videoId,
    content_type: "video/mp4",
    duration_ms: 3500,
    size_bytes: payload.length,
  });
  const uploadRes = await request.fetch(created.upload.url, {
    method: created.upload.method,
    headers: created.upload.headers,
    data: payload,
  });
  expect(uploadRes.ok()).toBe(true);
  await apiJson(request, "POST", `/v1/videos/${videoId}/complete`, amirTok);

  await apiJson(request, "POST", `/v1/links/${linkId}/video-threads`, amirTok, {
    id: threadId,
    video_ids: [videoId],
    question: "Old squat clip",
  });
  await apiJson(request, "POST", `/v1/video-threads/${threadId}/comments`, saraTok, {
    id: randomUUID(),
    video_id: videoId,
    timestamp_ms: 1500,
    body: "Preserved coaching cue",
  });

  // Advance clock 181 days and run internal tick (R-V7).
  await apiJson(request, "POST", "/v1/admin/clock/advance", ADMIN_TOKEN, {
    seconds: 181 * 86400,
  });
  const tickRes = await request.fetch(`${E2E_API_URL}/internal/tick`, {
    method: "POST",
    headers: { "X-Tick-Secret": TICK_SECRET },
  });
  expect(tickRes.ok(), `POST /internal/tick failed: ${tickRes.status()}`).toBe(true);

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const memberPage = await memberCtx.newPage();
  try {
    await signInDevUI(memberPage, amirUid, amirEmail, amirName);
    await expect(memberPage).toHaveURL(/\/app$/);
    await memberPage.goto(`/app/videos/${threadId}`);
    await expect(memberPage.getByText(/Video removed after 180 days/i)).toBeVisible();
    await expect(memberPage.getByText("Preserved coaching cue")).toBeVisible();
    await expectAccessible(memberPage, "J-3b retention deleted clip");
  } finally {
    await memberCtx.close();
  }
});
