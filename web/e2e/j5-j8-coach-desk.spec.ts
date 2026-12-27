import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { devices, expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { ADMIN_TOKEN, E2E_API_URL, apiJson, devToken, expectAccessible } from "./helpers";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const STUBAGENT_BIN = path.resolve(__dirname, "../../server/bin/stubagent");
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

function runStubAgentOnce(apiKey: string) {
  execFileSync(STUBAGENT_BIN, ["--api", E2E_API_URL, "--key", apiKey, "--once"], {
    stdio: "pipe",
    timeout: 30_000,
  });
}

async function setupCoachAndClient(request: APIRequestContext, tag: string) {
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

  const exPage = await apiJson<{ items: Array<{ id: string }> }>(
    request,
    "GET",
    "/v1/exercises?limit=5",
    saraTok,
  );
  const exerciseId = exPage.items[0]!.id;

  return {
    saraId: saraMe.actor.id,
    saraUid,
    saraEmail,
    saraName,
    saraTok,
    amirUid,
    amirEmail,
    amirName,
    amirTok,
    linkId: link.id,
    exerciseId,
  };
}

test("J-5 Pain escalation: pain in knee_left appears first in coach Today, system message in member chat, coach acknowledges and resolves", async ({
  browser,
  request,
  browserName,
}) => {
  const tag = `j5-${browserName}-${Date.now()}`;
  const {
    saraUid,
    saraEmail,
    saraName,
    saraTok,
    amirUid,
    amirEmail,
    amirName,
    amirTok,
    linkId,
    exerciseId,
  } = await setupCoachAndClient(request, tag);

  // Create 1 session and log it via API so Amir has a log ready for the pain check-in.
  const sess = await apiJson<{ id: string }>(
    request,
    "POST",
    `/v1/links/${linkId}/sessions`,
    saraTok,
    {
      title: "Leg Day",
      exercises: [{ exercise_id: exerciseId, target_sets: 3, target_reps: "8" }],
    },
  );
  const nowRes = await apiJson<{ now: string }>(request, "GET", "/v1/time", amirTok);
  const logId = randomUUID();
  await apiJson(request, "POST", `/v1/sessions/${sess.id}/log`, amirTok, {
    id: logId,
    completed_at: nowRes.now,
    sets: [{ id: randomUUID(), exercise_id: exerciseId, set_number: 1, reps: 8, weight_kg: 60 }],
  });

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberPage = await memberCtx.newPage();
  const coachPage = await coachCtx.newPage();

  try {
    // Amir submits a check-in with pain in knee_left.
    await signInDevUI(memberPage, amirUid, amirEmail, amirName);
    await expect(memberPage).toHaveURL(/\/app$/);
    await memberPage.goto(`/app/check-in/${logId}`);
    await memberPage.getByRole("radio", { name: "Yes, pain" }).check();
    await memberPage.getByRole("button", { name: "knee_left", exact: true }).click();
    await memberPage.getByLabel("Note (optional)").fill("Twinge on deep squats");
    await memberPage.getByRole("button", { name: "Submit check-in" }).click();
    await expect(memberPage).toHaveURL(/\/app$/);

    // Member chat shows "Flagged for your coach" (R-E3).
    await memberPage.getByRole("link", { name: "Chat" }).click();
    await expect(memberPage.getByText("Flagged for your coach")).toBeVisible();
    await expectAccessible(memberPage, "J-5 member chat flagged");

    // Sara's Today lists the escalation FIRST (R-B2).
    await signInDevUI(coachPage, saraUid, saraEmail, saraName);
    await expect(coachPage).toHaveURL(/\/coach$/);
    const firstCard = coachPage.locator("[data-briefing-kind]").first();
    await expect(firstCard).toHaveAttribute("data-briefing-kind", "escalation");
    await expect(firstCard).toContainText(amirName);
    await expectAccessible(coachPage, "J-5 coach today briefing");

    // Sara opens Escalations, acknowledges, and resolves with a required note.
    await firstCard.getByRole("link", { name: "Open escalations" }).click();
    await expect(coachPage).toHaveURL(/\/coach\/escalations$/);
    const escCard = coachPage.locator("article", { hasText: amirName }).first();
    await expect(escCard).toBeVisible();
    await escCard.getByRole("button", { name: "Acknowledge" }).click();
    await expect(escCard.getByText("acknowledged", { exact: true })).toBeVisible();

    await escCard
      .getByLabel("Resolution note (required)")
      .fill("Switched to tempo box squats for 2 weeks");
    await escCard.getByRole("button", { name: "Resolve" }).click();
    await expect(escCard).not.toBeVisible();
    await expectAccessible(coachPage, "J-5 coach escalations resolved");
  } finally {
    await Promise.all([memberCtx.close(), coachCtx.close()]);
  }
});

test("J-6 Assistant drafts: stub agent drafts video comment, hidden from member, coach edits and approves, rejected draft publishes nothing", async ({
  browser,
  request,
  browserName,
}) => {
  const tag = `j6-${browserName}-${Date.now()}`;
  const { saraId, saraUid, saraEmail, saraName, amirUid, amirEmail, amirName, amirTok, linkId } =
    await setupCoachAndClient(request, tag);

  // Create an assistant agent linked to Sara and capture its API key.
  const asst = await apiJson<{ actor: { id: string }; api_key: { key: string } }>(
    request,
    "POST",
    "/v1/admin/agents",
    ADMIN_TOKEN,
    { role: "none", display_name: `Asst ${tag}` },
  );
  await apiJson(request, "POST", "/v1/admin/assistants", ADMIN_TOKEN, {
    assistant_id: asst.actor.id,
    coach_id: saraId,
  });

  // Amir opens a video thread with a ready clip.
  const videoId = randomUUID();
  const threadId = randomUUID();
  const payload = Buffer.from("0123456789abcdef");
  const up = await apiJson<{
    upload: { url: string; method: string; headers: Record<string, string> };
  }>(request, "POST", "/v1/videos", amirTok, {
    id: videoId,
    content_type: "video/mp4",
    duration_ms: 4000,
    size_bytes: payload.length,
  });
  const putRes = await request.fetch(up.upload.url, {
    method: up.upload.method,
    headers: up.upload.headers,
    data: payload,
  });
  expect(putRes.ok()).toBe(true);
  await apiJson(request, "POST", `/v1/videos/${videoId}/complete`, amirTok);
  await apiJson(request, "POST", `/v1/links/${linkId}/video-threads`, amirTok, {
    id: threadId,
    video_ids: [videoId],
    question: "Assistant review squat",
  });

  // Run stub agent once -> drafts both a welcome message (link.started) and a video_comment (video_thread.opened).
  runStubAgentOnce(asst.api_key.key);

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberPage = await memberCtx.newPage();
  const coachPage = await coachCtx.newPage();

  try {
    // Amir opens the thread and sees NO comments yet (drafts are hidden from clients, R-D5).
    await signInDevUI(memberPage, amirUid, amirEmail, amirName);
    await expect(memberPage).toHaveURL(/\/app$/);
    await memberPage.goto(`/app/videos/${threadId}`);
    await expect(memberPage.getByText("No comments yet")).toBeVisible();

    // Sara opens Drafts -> sees assistant's video comment draft and welcome message draft.
    await signInDevUI(coachPage, saraUid, saraEmail, saraName);
    await expect(coachPage).toHaveURL(/\/coach$/);
    await coachPage.getByRole("link", { name: "Drafts" }).click();
    await expect(coachPage).toHaveURL(/\/coach\/drafts$/);
    const commentDraftCard = coachPage.locator("article", { hasText: "Video comment" }).first();
    await expect(commentDraftCard).toBeVisible();
    await expectAccessible(coachPage, "J-6 coach drafts list");

    // Sara edits and approves the video comment draft.
    await commentDraftCard.getByRole("button", { name: "Edit and approve" }).click();
    await commentDraftCard
      .getByLabel("Edit comment")
      .fill("Keep knees aligned with toes at the bottom");
    await commentDraftCard.getByRole("button", { name: "Save and approve" }).click();
    await expect(commentDraftCard).not.toBeVisible();

    // Sara rejects the assistant's welcome message draft -> nothing published to chat!
    const msgDraftCard = coachPage.locator("article", { hasText: "Chat message" }).first();
    await expect(msgDraftCard).toBeVisible();
    await msgDraftCard.getByLabel("Reject reason (optional)").fill("Will write personally");
    await msgDraftCard.getByRole("button", { name: "Reject" }).click();
    await expect(msgDraftCard).not.toBeVisible();

    // Amir polls on video thread -> sees edited comment labeled "Drafted by AI, edited and approved by Sara ...".
    await triggerPoll(memberPage);
    await expect(memberPage.getByText("Keep knees aligned with toes at the bottom")).toBeVisible();
    await expect(
      memberPage.getByText(`Drafted by AI, edited and approved by ${saraName}`),
    ).toBeVisible();
    await expectAccessible(memberPage, "J-6 member thread with edited AI draft provenance");

    // Amir opens Chat -> rejected welcome message was NOT published.
    await memberPage.getByRole("link", { name: "Chat" }).click();
    await expect(memberPage.getByText("Welcome aboard!")).toHaveCount(0);
  } finally {
    await Promise.all([memberCtx.close(), coachCtx.close()]);
  }
});

test("J-7 AI coach with supervisor: member picks AI coach Max, sees Max (AI coach) provenance, supervisor schedules meeting", async ({
  browser,
  request,
  browserName,
}) => {
  const tag = `j7-${browserName}-${Date.now()}`;
  const saraUid = `${tag}-sara`;
  const saraEmail = `${tag}-sara@example.com`;
  const saraName = `Sara ${tag}`;
  const maxName = `Max ${tag}`;
  const memberUid = `${tag}-nadia`;
  const memberEmail = `${tag}-nadia@example.com`;
  const memberName = `Nadia ${tag}`;

  const saraTok = devToken(saraUid, saraEmail, saraName);
  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);
  const saraMe = await apiJson<{ actor: { id: string } }>(request, "GET", "/v1/me", saraTok);
  await apiJson(request, "POST", `/v1/admin/actors/${saraMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });

  // Create AI coach Max supervised by Sara.
  const max = await apiJson<{ actor: { id: string }; api_key: { key: string } }>(
    request,
    "POST",
    "/v1/admin/agents",
    ADMIN_TOKEN,
    { role: "coach", display_name: maxName },
  );
  await apiJson(request, "PUT", `/v1/admin/coaches/${max.actor.id}/supervisor`, ADMIN_TOKEN, {
    supervisor_id: saraMe.actor.id,
  });

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberPage = await memberCtx.newPage();
  const coachPage = await coachCtx.newPage();

  try {
    // Member signs in and picks AI coach Max.
    await signInDevUI(memberPage, memberUid, memberEmail, memberName);
    await expect(memberPage).toHaveURL(/\/app$/);
    const maxCard = memberPage.locator("article", { hasText: maxName });
    await expect(maxCard).toBeVisible();
    await expect(maxCard.getByText("AI coach")).toBeVisible();
    await maxCard.getByRole("button", { name: `Pick ${maxName}` }).click();
    await expect(memberPage).toHaveURL(/\/app\/about-me/);
    await memberPage.getByRole("button", { name: "Later" }).click();
    await expect(memberPage.getByRole("heading", { name: "Today" })).toBeVisible();

    // Stub agent acts as Max -> creates 5 template sessions & welcome message.
    runStubAgentOnce(max.api_key.key);

    // Member polls -> sees sessions & opens Session 1 -> provenance says "Max ... (AI coach)".
    await triggerPoll(memberPage);
    await expect(memberPage.getByText("Stub Plan — Day 1")).toBeVisible();
    await memberPage.getByRole("link", { name: /Stub Plan — Day 1/ }).click();
    await expect(memberPage).toHaveURL(/\/app\/sessions\/[0-9a-f-]+$/);
    await expect(memberPage.getByRole("heading", { name: "Stub Plan — Day 1" })).toBeVisible();
    await expect(memberPage.getByText(`${maxName} (AI coach)`, { exact: true })).toBeVisible();
    await expectAccessible(memberPage, "J-7 member AI coach session provenance");

    // Member opens Chat -> sees welcome message labeled "Max ... (AI coach)" and requests a meeting.
    await memberPage.getByRole("link", { name: "Chat" }).click();
    await expect(
      memberPage.getByText("Welcome! I've set up your first 5 training sessions."),
    ).toBeVisible();
    await expect(memberPage.getByText(`${maxName} (AI coach)`).first()).toBeVisible();

    await memberPage.getByRole("button", { name: "Request a meeting" }).click();
    await memberPage.getByLabel("What would you like to discuss?").fill("Human check-in on form");
    await memberPage.getByLabel("Preferred times").fill("Tomorrow evening");
    await memberPage.getByRole("button", { name: "Send meeting request" }).click();
    await expect(memberPage.getByText(/Meeting request sent/i)).toBeVisible();

    // Supervisor Sara sees the meeting escalation, opens the supervised client (W-C2 banner), and schedules it.
    await signInDevUI(coachPage, saraUid, saraEmail, saraName);
    await expect(coachPage).toHaveURL(/\/coach$/);
    const supBriefingCard = coachPage.locator("article", { hasText: memberName }).first();
    await expect(supBriefingCard).toBeVisible();

    await coachPage.getByRole("link", { name: "Escalations", exact: true }).click();
    const escCard = coachPage.locator("article", { hasText: memberName }).first();
    await expect(escCard).toBeVisible();
    await expect(escCard.getByText("meeting", { exact: true })).toBeVisible();
    await escCard.getByRole("link", { name: "Open meetings" }).click();

    await expect(
      coachPage.getByText(`Coached by ${maxName} (AI coach), you supervise`),
    ).toBeVisible();
    await coachPage.getByLabel("Google Meet link").fill("https://meet.google.com/sup-j7-call");
    await coachPage.getByRole("button", { name: "Schedule meeting" }).click();
    await expect(coachPage.getByText("scheduled", { exact: true })).toBeVisible();
    await expectAccessible(coachPage, "J-7 supervisor scheduled meeting");
  } finally {
    await Promise.all([memberCtx.close(), coachCtx.close()]);
  }
});

test("J-8 Inactivity in the briefing: advancing 8 days and ticking lists low queue then inactive client in R-B2 order", async ({
  browser,
  request,
  browserName,
}) => {
  const tag = `j8-${browserName}-${Date.now()}`;
  const { saraUid, saraEmail, saraName, saraTok, amirName, amirTok, linkId, exerciseId } =
    await setupCoachAndClient(request, tag);

  // Create 5 sessions (4 visible, 1 hidden) and complete session 1 so low_queue triggers (0 hidden remaining).
  let firstSessionId = "";
  for (let i = 0; i < 5; i += 1) {
    const s = await apiJson<{ id: string }>(
      request,
      "POST",
      `/v1/links/${linkId}/sessions`,
      saraTok,
      {
        title: `Session ${i + 1}`,
        exercises: [{ exercise_id: exerciseId, target_sets: 3, target_reps: "8" }],
      },
    );
    if (i === 0) {
      firstSessionId = s.id;
    }
  }
  const nowRes = await apiJson<{ now: string }>(request, "GET", "/v1/time", amirTok);
  await apiJson(request, "POST", `/v1/sessions/${firstSessionId}/log`, amirTok, {
    id: randomUUID(),
    completed_at: nowRes.now,
    sets: [{ id: randomUUID(), exercise_id: exerciseId, set_number: 1, reps: 8, weight_kg: 50 }],
  });

  // Advance clock 8 days and run internal tick (R-T1).
  await apiJson(request, "POST", "/v1/admin/clock/advance", ADMIN_TOKEN, {
    seconds: 8 * 86400,
  });
  const tickRes = await request.fetch(`${E2E_API_URL}/internal/tick`, {
    method: "POST",
    headers: { "X-Tick-Secret": TICK_SECRET },
  });
  expect(tickRes.ok(), `POST /internal/tick failed: ${tickRes.status()}`).toBe(true);

  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const coachPage = await coachCtx.newPage();
  try {
    await signInDevUI(coachPage, saraUid, saraEmail, saraName);
    await expect(coachPage).toHaveURL(/\/coach$/);
    const amirCards = coachPage.locator("[data-briefing-kind]", { hasText: amirName });
    await expect(amirCards).toHaveCount(2);
    const kinds = await amirCards.evaluateAll((els) =>
      els.map((el) => el.getAttribute("data-briefing-kind")),
    );
    expect(kinds).toEqual(["low_queue", "inactive_client"]);
    await expectAccessible(coachPage, "J-8 coach today inactivity and low queue");
  } finally {
    await coachCtx.close();
  }
});
