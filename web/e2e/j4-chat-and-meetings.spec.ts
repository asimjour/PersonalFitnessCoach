import { randomUUID } from "node:crypto";
import { devices, expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { ADMIN_TOKEN, apiJson, devToken, expectAccessible } from "./helpers";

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
  await apiJson(request, "PATCH", "/v1/me", saraTok, { timezone: "America/New_York" });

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

test("J-4 Chat: bidirectional messaging within one poll, New dot, and video thread pointer opens thread", async ({
  browser,
  request,
  browserName,
}) => {
  const tag = `j4-${browserName}-${Date.now()}`;
  const { saraUid, saraEmail, saraName, amirUid, amirEmail, amirName, amirTok, linkId } =
    await setupLinkedPair(request, tag);

  // Seed a video thread so its video_thread pointer appears in chat (R-V3).
  const videoId = randomUUID();
  const threadId = randomUUID();
  await apiJson(request, "POST", "/v1/videos", amirTok, {
    id: videoId,
    content_type: "video/mp4",
    duration_ms: 3500,
    size_bytes: 128,
  });
  await apiJson(request, "POST", `/v1/links/${linkId}/video-threads`, amirTok, {
    id: threadId,
    video_ids: [videoId],
    question: "Bench press bar path check",
  });

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberPage = await memberCtx.newPage();
  const coachPage = await coachCtx.newPage();

  try {
    // Coach opens client's Chat tab first to establish baseline.
    await signInDevUI(coachPage, saraUid, saraEmail, saraName);
    await expect(coachPage).toHaveURL(/\/coach$/);
    await coachPage.goto(`/coach/clients/${linkId}?tab=chat`);
    await expect(coachPage.getByText("Bench press bar path check")).toBeVisible();
    await expectAccessible(coachPage, "J-4 coach chat initial");

    // Member opens Chat tab, sees video pointer, and writes to Sara.
    await signInDevUI(memberPage, amirUid, amirEmail, amirName);
    await expect(memberPage).toHaveURL(/\/app$/);
    await memberPage.getByRole("link", { name: "Chat" }).click();
    await expect(memberPage.getByRole("heading", { name: "Chat" })).toBeVisible();
    await expect(memberPage.getByText("Bench press bar path check")).toBeVisible();

    await memberPage.getByLabel("Message", { exact: true }).fill("Hey Sara, ready for week 2!");
    await memberPage.getByRole("button", { name: "Send" }).click();
    await expect(memberPage.getByText("Hey Sara, ready for week 2!")).toBeVisible();

    // Within one poll, Sara sees Amir's message with a "New" dot.
    await triggerPoll(coachPage);
    const incomingCard = coachPage.locator("article", {
      hasText: "Hey Sara, ready for week 2!",
    });
    await expect(incomingCard).toBeVisible();
    await expect(incomingCard.getByText("New", { exact: true })).toBeVisible();

    // Sara replies; within one poll Amir sees Sara's reply.
    await coachPage
      .getByLabel("Message", { exact: true })
      .fill("Awesome! Start with warm-up sets.");
    await coachPage.getByRole("button", { name: "Send" }).click();
    await expect(coachPage.getByText("Awesome! Start with warm-up sets.")).toBeVisible();

    await triggerPoll(memberPage);
    const coachReplyCard = memberPage.locator("article", {
      hasText: "Awesome! Start with warm-up sets.",
    });
    await expect(coachReplyCard).toBeVisible();
    await expect(coachReplyCard.getByText("New", { exact: true })).toBeVisible();
    await expectAccessible(memberPage, "J-4 member chat with reply");

    // Clicking the video thread pointer in chat opens the video thread.
    await memberPage.getByRole("link", { name: "Open video thread" }).click();
    await expect(memberPage).toHaveURL(new RegExp(`/app/videos/${threadId}$`));
    await expect(memberPage.getByText("Bench press bar path check")).toBeVisible();
  } finally {
    await Promise.all([memberCtx.close(), coachCtx.close()]);
  }
});

test("J-4b Meeting: member requests, coach rejects non-Meet URL, schedules Meet link, member sees meeting card and Join link", async ({
  browser,
  request,
  browserName,
}) => {
  const tag = `j4b-${browserName}-${Date.now()}`;
  const { saraUid, saraEmail, saraName, amirUid, amirEmail, amirName, linkId } =
    await setupLinkedPair(request, tag);

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberPage = await memberCtx.newPage();
  const coachPage = await coachCtx.newPage();

  try {
    // Member requests a meeting from Chat.
    await signInDevUI(memberPage, amirUid, amirEmail, amirName);
    await expect(memberPage).toHaveURL(/\/app$/);
    await memberPage.getByRole("link", { name: "Chat" }).click();
    await memberPage.getByRole("button", { name: "Request a meeting" }).click();
    await memberPage
      .getByLabel("What would you like to discuss?")
      .fill("Review my competition prep timeline");
    await memberPage.getByLabel("Preferred times").fill("Tomorrow 18:00");
    await memberPage.getByRole("button", { name: "Send meeting request" }).click();
    await expect(memberPage.getByText(/Meeting request sent/i)).toBeVisible();
    await expectAccessible(memberPage, "J-4b member chat after meeting request");

    // Coach opens Meetings tab, tries non-Meet URL (refused), then schedules with Google Meet link.
    await signInDevUI(coachPage, saraUid, saraEmail, saraName);
    await expect(coachPage).toHaveURL(/\/coach$/);
    await coachPage.goto(`/coach/clients/${linkId}?tab=meetings`);
    await expect(coachPage.getByText("Review my competition prep timeline")).toBeVisible();
    await expectAccessible(coachPage, "J-4b coach meetings requested");

    await coachPage.getByLabel("Google Meet link").fill("https://zoom.us/j/99999");
    await coachPage.getByRole("button", { name: "Schedule meeting" }).click();
    await expect(coachPage.getByRole("alert")).toContainText(
      "Meet link must start with https://meet.google.com/",
    );

    await coachPage.getByLabel("Time (America/New_York)").fill("18:00");
    await coachPage.getByLabel("Google Meet link").fill("https://meet.google.com/spot-ter-w4");
    await coachPage.getByRole("button", { name: "Schedule meeting" }).click();
    await expect(coachPage.getByText("scheduled", { exact: true })).toBeVisible();
    await expectAccessible(coachPage, "J-4b coach meetings scheduled");

    // Member polls and sees the meeting card with the Google Meet Join link.
    await triggerPoll(memberPage);
    const joinLink = memberPage.getByRole("link", { name: "Join" }).first();
    await expect(joinLink).toBeVisible();
    await expect(joinLink).toHaveAttribute("href", "https://meet.google.com/spot-ter-w4");
    await expectAccessible(memberPage, "J-4b member chat scheduled meeting");
  } finally {
    await Promise.all([memberCtx.close(), coachCtx.close()]);
  }
});
